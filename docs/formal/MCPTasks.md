# MCP Tasks lifecycle model

`MCPTasks.tla` checks the task lifecycle that loom-mcp implements for the MCP
Tasks extension (`io.modelcontextprotocol/tasks`, SEP-2663, schema
2026-07-28). It is a bounded safety model of the design contract. It does not
verify the runtime code.

Run it with Java and TLA+ tools 1.7.4:

```sh
make mcp-tasks-model-test TLA2TOOLS_JAR=/absolute/path/to/tla2tools-1.7.4.jar
```

The runner copies the inputs to a temporary directory, runs exhaustive TLC
checks with four workers, and deletes logs and state files on exit. The safe
configuration must pass and explore at least 3,200 distinct states. Each
unsafe configuration and witness must exit 12 and name its expected invariant.
The model is a design aid. It is not part of CI or any default target.

## Scope

The model has one `tools/call`, one task, two workers, an owner and one other
principal, three input keys and three attempt generations. The durable task
record is shared by all replicas. Each store write is one atomic transition.

- A worker leases the current generation. A lease takeover can run a duplicate
  attempt of the same generation, so execution is at least once.
- Workers crash at any time and lose their attempt.
- The store may discard the task at any time after creation (TTL expiry).
- An attempt ends `completed`, `failed`, `cancelled` or `input_required`.
- `tasks/update` answers outstanding keys. A partial set keeps the task
  `input_required`. The last answer starts the next generation.
- `tasks/cancel` cancels a waiting task at once. For a running task it records
  a cancel intent that the attempt observes. A terminal task only acknowledges.

## Invariants and design decisions

| Invariant | Design rule it forces | Negative control |
| --- | --- | --- |
| `OptInRequired` | Create a task only when the request declares the extension in `_meta` | `UnsafeTaskWithoutOptIn` |
| `DurableBeforeResponse` | Send `CreateTaskResult` only after the record is committed | `UnsafeRespondBeforeCreate` |
| `CommitOncePerGen` | Every attempt commit is a compare-and-set on (exists, `working`, generation) | `UnsafeUnfencedCommit` |
| `TerminalStable` | Cancel of a terminal task is an acknowledgement only | `UnsafeCancelOverwritesTerminal` |
| `AnsweredWereIssued` | `tasks/update` ignores keys that are not outstanding | `UnsafeAcceptUnissuedKey` |
| `KeysFresh` | Input keys are never reused during the task's lifetime | `UnsafeReissueKey` |
| `NoResurrection` | A commit after TTL expiry is rejected, not upserted | `UnsafeCommitAfterExpiry` |
| `OwnerOnly` | Every `tasks/*` request is checked against the creating principal | `UnsafeSkipOwnerCheck` |
| `CancelledOnlyIfRequested` | Only an accepted cancel produces `cancelled` | `UnsafeCancelWithoutRequest` |
| `CancelNotParked` | An attempt that asks for input after a cancel intent stores `cancelled` | `UnsafeCancelLostOnInput` |
| `RequestsMatchStatus` | Only `input_required` carries input requests | safe configuration |

The witnesses show that the safe design keeps these paths reachable:

| Witness | Path |
| --- | --- |
| `WitnessInputRounds` | Two input rounds, then completion |
| `WitnessCompletionWinsCancel` | A cancel intent, then the attempt completes anyway |
| `WitnessDuplicateAttempt` | Two workers run the same generation |
| `WitnessExpiryWhileRunning` | TTL expiry while an attempt still runs |
| `WitnessPartialAnswer` | A partial `tasks/update` keeps the task `input_required` |

## Assumptions and limits

- The store has an atomic compare-and-set per task record.
- Authentication happens before the request reaches the task layer. The model
  only checks that the task layer compares the caller with the owner.
- Duplicate attempts may repeat tool side effects. The fence prevents a second
  commit, not a second execution. Tools with external side effects must be
  idempotent, exactly as they must be for MRTR retries.
- `notifications/tasks` is not modelled. It is a projection of committed state.
- Liveness is not checked.

## Implementation seams

Selvedge history is the durable task record. The workflow instance ID is
the task ID, an attempt is an activity, `tasks/update` is a signal and
`tasks/cancel` is a workflow cancellation.

| Model rule | Implementation | Regression test |
| --- | --- | --- |
| `OptInRequired` | `tasksServer.middleware` in `runtime/mcp/sdkbridge/tasks.go` checks the per-request client capabilities | `TestToolsCallWithoutOptInRunsSynchronously`, `TestRequiredTaskToolRejectsClientWithoutOptIn` |
| `DurableBeforeResponse` | `Engine.Create` returns after `selvedge.StartWorkflow` commits the instance | `TestTaskLifecycleCompletes`, `TestTaskSurvivesReplicaHandoff` |
| `CommitOncePerGen` | Selvedge records one outcome per activity; a lost claim cannot replace it | Selvedge lease tests |
| `TerminalStable` | `Engine.Cancel` and `Engine.Update` treat a closed instance as an acknowledgement | `TestTaskCancel`, `TestEngineCancel` |
| `AnsweredWereIssued`, `KeysFresh` | `Engine.Update` forwards only outstanding keys; `awaitResponses` drops signals for other rounds; MRTR request IDs are execution positions | `TestEngineInputRoundIsFenced`, `TestTaskInputRequiredRoundTrip` |
| `NoResurrection` | Expiry is computed from the stored creation time, so it is monotonic | `TestTaskExpires`, `TestEngineExpiry` |
| `OwnerOnly` | `Engine.describe` compares the stored owner with the caller | `TestTaskOwnershipAndUnknownIDs`, `TestEngineLookupsAreOwnerScoped` |
| `CancelledOnlyIfRequested` | Only `CancelWorkflow` closes an instance as cancelled | `TestTaskCancel` |
| `CancelNotParked` | `Receive` prefers cancellation; `Engine.Get` reports a parked task with a cancel request as cancelled | `TestEngineCancel`, `TestTaskCancelWhileWaitingForInput` |

`runAttempt` parks on `Await(future.IsReady)` instead of calling `Execute`.
`Execute` can run the attempt inline on the workflow coroutine, where the
cancel request is not observed until the tool returns. This was found when
`TestTaskCancel` first failed.

The query view leaves `input_required` as soon as the last answer of a round
is consumed, before the next recorded command. A query therefore shows
`input_required` only while the workflow is parked at its wait, where a
cancel request must win. Without that, a query between the consumed answer
and the next attempt could project `cancelled` for a task that then
completes, which breaks `TerminalStable`; the independent review found this
window.

Loom's elicitation issues one input request per round, so a partial
`tasks/update` set does not occur with generated tools. The engine still
keeps the task `input_required` until every outstanding key is answered.
