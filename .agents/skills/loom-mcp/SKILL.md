---
name: loom-mcp
description: Build and maintain the loom-mcp repository and framework code in Go. Use this skill when the task involves the agent DSL, generated `gen/` code, runtime/planner behavior, agent-as-tool, MCP integration, codegen internals, or refactoring a repo with a `design` package.
---
# loom-mcp

Use this skill for `loom-mcp` work in this repo. Keep `AGENTS.md` short and keep framework-specific guidance here and in the files under `references/`.

## Non-Negotiables

- Treat `design/*.go` as the source of truth.
- Regenerate after every design change with `loom gen <module-import-path>/design`.
- Never hand-edit generated `gen/` files.
- Implement business logic in non-generated files.
- Use Go import paths for generation commands, not filesystem paths.
- Commit generated code; do not rely on CI to regenerate it.
- Keep this skill current with the product. Update `SKILL.md` and the reference files directly instead of writing sidecar delta docs.

## Default Workflow

1. Detect the `loom-mcp` surface: `go.mod`, `design/`, DSL imports, `codegen/`, `runtime/`, or generated `gen/`.
2. Decide whether the task is DSL/codegen/runtime/application code.
3. Edit the DSL first when the contract changed.
4. Regenerate with `loom gen <module>/design`.
5. Run `loom example <module>/design` only when scaffold output is intentionally required.
6. Implement or refactor non-generated logic.
7. Verify with formatting, lint, and relevant tests.

Before adding general-purpose behavior or upgrading Loom, follow the
[Loom reuse review](../../../docs/loom_compatibility_release.md#review-loom-reuse).
Check the published API against existing helpers and their original tests.
Identify code that can delegate today, capabilities worth generalizing
upstream, and the protocol or agent policy that must remain local.

## Planning Quality Rules

- Multi-file or multi-layer plans must start with a current-contract inventory
  that names the existing structs, files, generated surfaces, and invariants the
  work will change.
- Plans must use concrete Loom DSL shapes, runtime type names, generated-code
  owners, test files, and proof commands. Avoid placeholder feature names once
  code inspection has revealed the owner.
- Contract tests may intentionally compile-fail before implementation, but the
  plan must mark them as contract tests and must not run package proof commands
  until the symbols those tests import have been added.
- Before accepting a plan, check for impossible or wrongly placed tests: planner
  behavior belongs in `runtime/agent/planner`, runtime context and model-client
  decoration belong in `runtime/agent/runtime`, MCP skill resources belong in
  `runtime/mcp/skills`, and model-facing skill tools belong in
  `runtime/agent/runtime`.
- Framework-scale DSL, codegen, runtime, or MCP feature work must include the
  routine repo gates expected by AGENTS.md: `make lint`, `make test`, and
  `make ci-integration`, with targeted package commands only as earlier red-green
  checks. `make ci` adds generated-output, build, publisher and Docker checks.
  Exhaustive longrun/statistical and 1,000-step acceptance belongs to
  `make qualification` for changes to those contracts; hosted qualification runs
  weekly or manually and is separate from ordinary release eligibility.
  `make itest` and `make verify-mcp-local` retain their exhaustive behavior.
- Generator branch coverage must include executable compile or behavior tests.
  Golden output alone is not sufficient proof for a generated contract.
- `make test` runs the complete short suite separately under race detection and
  atomic coverage, avoiding combined instrumentation overhead. Hosted CI requires
  both passes. `make ci` also requires at least 90.1% whole-framework fast-suite
  coverage. Union root, Docker and instrumented fast fixture profiles by source
  block. All gates use `scripts/coverage_scope.awk` to exclude generated code,
  mocks and internal test support while retaining `agenttest`, `expect` and the
  generators. Run
  `make coverage-fast-check` to check the collected profiles. It preserves unit
  global and critical package-group coverage floors plus
  exact owner floors for `runtime/agent/runtime`, Bedrock, and Gemini. Docker
  coverage likewise matches the Mongo infrastructure, Pulse client, and root
  registry packages exactly. Use `make test-stress` for concurrency and
  lifecycle changes.
- `TestRecallScript1000Steps` skips under `-short` (`make test`). `make itest`
  and `make qualification` run exactly this test with race detection, `-count=1`,
  and a 30-minute timeout; routine `make ci-integration` excludes this workload.
  Keep its 1,000-step workload and recall call-count golden unchanged.
- Temporal dispatch latency and active-time budget measurements run through
  `make test-timing-qualification`, also included in scheduled qualification.
  Run them without competing build workloads. Functional fixture acceptance
  waits for recorded hook state with bounded, diagnostic waits.
- Ordinary `go test` runs the seed corpora at dynamic JSON boundaries. Use
  `make test-fuzz` for bounded mutation of those corpora; change `FUZZ_TIME`
  only when a longer scheduled or focused run is intentional.
- Docker-backed coverage must fail closed in CI through
  `LOOM_MCP_REQUIRE_DOCKER_TESTS=1`.
- When a model-facing agent feature crosses DSL, codegen, generated
  registration, and runtime behavior, extend
  `integration_tests/fixtures/agent_features` as the generated acceptance
  fixture in addition to focused package tests.

## Embedding clients

`runtime/embeddings` is separate from chat model contracts. `Client.Embed` and
`BatchClient.EmbedBatch` return validated vectors; `NewOllama` constructs the
Ollama adapter. Applications own chunking, credentials, indexing and storage.
Keep errors free of provider bodies and request data; preserve cancellation,
including during response reads. See `docs/embeddings.md`.

## Current Product Rules

- Gemini and Vertex keep SDK automatic continuation disabled. The adapter owns each generation hop, request budgets, partial-output rejection, and usage accounting.

- When continuation strips reasoning, omit message containers left without parts. Preserve canonical entry provenance and source evidence; never invent placeholder content.
- Compacted runtime views validate canonical roles, checkpoint boundaries and tool handshakes with `GrammarCanonical`. Do not apply Bedrock role alternation to every provider; retain adjacent provider message boundaries.
- Transcript projection must never fabricate signed or encrypted reasoning. Unsigned thinking is presentation-only; replay genuine provider bytes unchanged.

- Bump `api.WorkflowProtocolVersion` for changes to serialized contracts,
  workflow behavior or replay. Record both engines and cover the changed path.
  A refactor can keep the version only with focused evidence of unchanged
  behavior and successful replay of both engines' unchanged histories. Document
  the proof in review. If uncertain, bump. Follow the [replay guide](references/user-guides/testing.md#recorded-workflow-histories).

- Protocol 15 records per-run context overrides, settings fingerprints and pinned
  summary prompts, and validates effective budgets from recorded facts. FR1 advances the workflow to protocol 16; drain v15
  runs before deployment. Preserve protocol 14 overflow source classification,
  retry definition accounting and the fixed-rate progress check.

- Current workflow protocol is 22. Drain v21 and older runs before deploying
  v22 workers. Ordinary and confirmed calls share the tool deadline calculation.
  Recompute it after confirmation waits so the active budget excludes the wait.
  Oversized `run_started` inputs are stored
  before hook publication; `RunStartedEvent.InputRef` resolves the complete
  effective input under `RunContext.RootRunID`, with nil inline Input. Small
  inputs stay inline. Decode stored inputs with JSON duration nanosecond
  compatibility. Interceptors and planners retain full input access; hook
  observers resolve InputRef.
  Every agent observes adopted call facts,
  sends sorted Models and runs the advisory guard, bounded overflow recovery and
  recall advertising. Threshold compaction is explicit or qualified-default; the shipped qualification table is empty. The existing
  run.ContextRecovery adds GuardMargin (zero=10%) beside DisableRecall; RunInput
  stamps ContextSettings for every agent. Marked attempts discard all streamed
  presentations and return ContextOverflow independently of the planner result.
  context_overflow adopts the full attempt in place of planner_step; RunRecord
  verifies each recovery from facts. Recover never reads live adapter limits or
  raises B-derived checkpoint capacity. An unrenderable checkpoint budget wraps
  the observed provider overflow with its typed byte shortfall, emits
  context_budget_too_small and spends no retry. Views carry monotone
  PreviewThrough/ForceClearThrough and shared preview limits, including forced
  Keep placeholders. Recovery records newly added recall definition bytes in
  RequestFacts.RecoveryToolBytes, includes them in retry sizing and the fixed-rate
  progress check. Previews render within two bytes per token; estimates retain
  the sixfold worst-case JSON-escape bound plus result framing. A no_progress
  source takes precedence over checkpoint shortfalls.
  Recall find includes retained-tail results under preview/forced-clear watermarks.
  Agents without threshold compaction gain recall_context after the first
  shortened recovery view unless recall/tools are disabled; finalization omits it.
  Unrelated requests fail not_view_bearing; Compress alone does not imply failure.
  The main replay history covers recovery, a confirmation-gated tool turn
  with a recorded clarification question/answer pair, one resume, lookup and
  finalization. The budget case covers terminal adoption across the active
  budget without a finalizer call. The summary case proves clarification-only
  text retention and adoption before resume. The confirmed-pause case checks
  approval, AwaitClarification, ProvideClarification, recording and one resume.
  K15 adds explicit ContextModel configuration and synchronous summary folding at
  threshold eviction. Stale outputs adopt keys without changing the view; three
  non-stale rejections disable summaries. Summary adoption is a canonical record
  before the next planner command. Structural templates stay version 5.

- Per-run `WithContextOverrides` / `PolicyOverrides.Context` merge pointer-valued
  settings before workflow submission. Strict mid-run budget validation requires
  explicit per-run overrides or a pretend window; registered/default-only runs
  retain their existing diagnostics and continue. D12 still rejects threshold
  compaction with unknown limits and no pretend window. Override presence is
  recorded separately from the canonical settings fingerprint. Children resolve independent registration
  settings and prompts through RecordContent before child submission. Canonical
  v1 settings retain budget rules and reduced ratios; their stored hash is the
  fingerprint on calls, checkpoints and compaction records. Pretend windows
  constrain triggers and render budgets; guard and recovery use real facts, and
  recovery cannot widen the current effective ceilings. Summary prompts are pinned
  before start. Canonical compaction events emit deduplicated `context.compact`
  internal spans with recorded timestamps, latency and settings identity.
  Current parent/child histories prove context_start completes before
  the child workflow command and that child settings remain independent.

- Workflow protocol 6 uses immutable `runtime/agent/transcript/index` entries
  and linked segments. Workflows retain entries and IndexHead; planner activity
  inputs carry ViewRef (head plus one step's Pending), never accumulated messages,
  ToolOutputs, TypedInputs or the old ledger. Seeded caller history is committed
  through run-start RecordContent before planning, split under the 15 MiB cap.
  The loader stores Pending before returning its head, validates hashes/chains,
  and caches decoded segments and output/answer projections per worker. These
  caches use least-recently-used eviction, bounded to 256 runs per runtime by
  default. WithViewCacheRuns(n) requires n > 0; evicted runs rebuild identical
  views cold from IndexHead, while active loads retain safe cache pointers. Warm
  derivation appends new entries only; owned message snapshots still copy the
  visible history. Missing content needed by the view fails before planning.
  Store canonical calls in planner activities before dispatch, preserving the
  deterministic ID formula. Hide bookkeeping with a later structural entry,
  never by rewriting earlier entries. Structural text over 16 KiB is content.
  Each workflow result step batches content, metadata, large structural text and
  reminders into at most one RecordContent call. Reuse stored calls for original
  payloads; do not store payload bytes again when there is no adapted payload.
  Planners receive ToolOutputs as refs plus bounded previews/metadata, with empty
  Result/ServerData/Payload; TypedInputs has PayloadRef and empty Payload.
  PlanResumeInput.Content is the root-scoped ContentLoader. Finalize still has no
  typed answers. Canonical JSON message equality is the planner contract, also
  on the in-memory engine. Resume-only ValidateBedrock, planner transformations and
  recovery correction run after loading.
  PreChildValidator has AgentToolValidationInput.View (ViewLoader), not Messages,
  and runs in the typed child-dispatch activity before child admission/start.
  A view load with Pending returns IndexHead on success or structured rejection;
  the workflow adopts it before following dispatches/planner steps, preserving
  the warm cache and held call references. Unloaded/empty Pending returns no head.
  Custom engines register/execute ChildDispatchActivity as well as RecordContent
  and FinishRun. Parent messages never return to workflow state.
  Content signal clients query root_run_id and store content before signalling
  refs only; client processes must share workers' run store. FinishRun stores
  FinalRef and ToolEventsRef/ToolEventCount; LoadRunToolEvents loads terminal
  events outside workflows. The ledger_messages query is removed.
  Over-1-MB PlanActivityInput returns exported PlanActivityInputBudgetError,
  errors.As-able. Run `make test-payload-growth` for full P2 and cold/warm growth acceptance.
  `make itest` invokes that target; `make test` covers typed P2 and 1,000-step
  growth. Omitted result bodies are read only on explicit ContentLoader requests.
  Large per-run ToolArgs, Labels and tool catalogs can exceed P2's 4 KiB fixed
  allowance; this K7 exception is documented and regression-tested.
  K8 records planner calls and planner_step adoption, and seals trailing index
  entries through the agent SealRecord activity before run completion. Custom
  engines implement RegisterSealRecordActivity and ExecuteSealRecordActivity.
  K8 uses protocol 6; drain older workflows before upgrading. Structural templates
  remain version 5. Resume/recovery adoption adds one activity round trip per step
  (~97 ms median on the Temporal dev server); the approved real-Temporal budget is 2s.
  planner_step and run_sealed carry ProtocolVersion from the validated workflow
  input. RunRecord reads those stamps, rejects disagreement and reports 0 if no
  record event exists; it never infers a version from calls or event kinds.
  K8 RunRecord reads store/log evidence and exports self-contained version-1
  JSON, including server-only bytes. Tool-result hooks always carry refs; bodies
  above the 1,000,000-byte hook limit are omitted without a truncation marker,
  preserving configured previews or the bounded omission fallback. RunRecord
  resolves full content from canonical index/output refs, never observer event refs.
  Child links are record events and skip BeforeEvent. Complete requests are
  verification digests only, never addressed content; growth counts every recorder
  Put and PutCall write. Pure loop preparation precedes the initial adoption/phase
  batch. Completed partial-batch results are indexed before terminal sealing.
  FinishRunInput
  retains bounded per-call metadata and grows with the result count.

- Codex `ReasoningEffort` is a native provider/runtime factory option. Empty
  preserves provider defaults. Applications validate model-specific supported
  efforts from Codex `model/list`; the SDK only validates identifier syntax.


- Runtime planners have two streaming modes only:
  - use `PlannerContext.ModelClient(id)` and pass its decorated stream to
    `planner.ConsumeStream` or `planner.ConsumeStreamWithObserver`, or
  - use either helper with another validated client and the runtime
    planner-event sink.
- Use `planner.ConsumeStreamWithObserver` for fallible processing of all
  accepted chunk variants. The helper owns literal EOF, canonical `Response`
  retrieval, and exactly-once `Finalize`. `StreamConsumptionError` keeps the
  exact primary error separate from the finalization result.
- `model.TokenUsage` is normalized across providers: `InputTokens` excludes
  cache reads and writes, cache fields are disjoint, and a non-zero
  `TotalTokens` equals input plus output plus both cache counts. Normalize
  provider-native usage at the adapter boundary before aggregation.
- Runtime registration is immutable after `Runtime.Seal` or the first submitted
  run. `RegisterModel`, `RegisterAgent`, and `RegisterToolset` all return
  `ErrRegistrationClosed`; model-client hot-swapping requires a replacement
  runtime.
- Runtime registry plain and semantic search paths share concurrent fan-out and
  partial-failure semantics. Rich search results are ordered by descending
  relevance, then origin and ID, before applying the result limit. The Pulse
  replicated map is the catalog authority; the removed registry memory/Mongo
  `Store` model must not be documented or restored.
- Generated registry clients emit each security scheme once across alternative
  requirements. Different scheme names must not produce the same Go identifier.
- Registry-routed providers must use `provider.Serve` with a required admission
  revision and complete Register/Drain/Release/Claim/Complete/delta/overload
  callbacks. `Serve` owns incarnation, lease renewal, drain, settlement, and
  release ordering.
- One deterministic registration token fences provider membership, calls,
  claims, deltas, overload control, and results. Never execute stale queued work
  under a replacement generation or turn post-admission uncertainty into a
  retryable planner failure. Retry replay requires the original token even on
  the final read after a routing failure. Restore a terminal event only after
  checking the token and request digest atomically.
- Registry call admission is durable per run/tool-call identity. Exact replay
  observes the same decision and independently readable retained result stream;
  publication backlog checks are atomic and trimming is garbage collection.
- Mongo prompt override resolution uses canonical indexed label-scope
  fingerprints, at most one session plus one global lookup, and a 15-label
  bound. Client startup backfills missing fingerprints before index creation
  and fails closed on migration errors.
- Sequential workflow step names must be unique because generated planners use
  them as tool-call IDs for output correlation. Reject duplicates during design
  validation, before code generation.
- Planner await clarification questions and missing-fields retry hints must
  contain non-whitespace question text. Reject blank planner questions inside
  the planner activity before committing model presentations or storing result
  content; discard staged presentations. Use non-retryable
  `engine.ApplicationError` failures with type `runtime.PlannerContractErrorType`
  (`planner_contract`) for planner awaits and nil results returned without an
  error by either planner method. All tool-result shape, bounds, retry
  hint and pause violations use `runtime.ToolResultContractErrorType`
  (`tool_result_contract`) at the root so engine adapters preserve classification
  across activity, provided/external, child, inline, timeout and synthesized
  paths. Pause questions also require non-whitespace text. Preserve valid text.
  Missing-fields hints without a question now fail under every OnMissingFields
  policy, including finalize, resume, await_clarification and the default.
  This validation/classification correction leaves valid runs unchanged and
  does not require a workflow protocol bump.
- `ProvideToolResults` accepts only the first remaining tool-channel await.
  The read-only `tool_awaits` query exposes this head, including call payloads.
  Other IDs return a root non-retryable `tool_result_contract` error with a
  `ToolAwaitNotReadyError` cause, detectable with `errors.As`. Unknown and consumed
  IDs return the same error unless the query advertises the ID for a new await.
  Accepted awaits also return this error. Retry only after the query advertises the ID.
  Rejections leave the run paused without content writes or signals.
  Tool uses and results remain paired at consumption in queue order (RB3).
  Preflight validates call identities and decodes results, then runs the same
  materializer-before-contract pipeline as the activity. Client runtimes must
  register the worker's specs, codecs, and materializers. For provided results,
  materializers must be deterministic and free of I/O and side effects.
  Preflight discards enrichment. Activities repeat it and own artifact writes.
  Custom engines must implement `engine.ToolAwaitQuerier`. These query and
  preflight changes add no workflow commands and require no protocol change.
  The query hides the head while a tool-results signal is pending. The workflow
  clears the head when it takes the answer, before result recording. Query and
  signal are not atomic. Racing callers can both pass preflight. The workflow
  ignores a duplicate of a consumed await ID only if it differs from the current
  await ID, before validation, events, transcript entries, or result activities.
  Reusing an ID for a new await is allowed. Preflight and workflow consumption
  accept answers for the current head and its calls. Unknown IDs still fail.
  RB8 preserves valid recorded workflow commands and needs no protocol change.
  Query payloads count toward Temporal query-response limits; the head is not
  paged or truncated. Keep its combined payload and metadata size within the
  deployment limit. A query failure stops submission preflight.
  Provided metadata crosses a JSON round trip on both engines: any-valued
  structs/slices/numbers become JSON objects/arrays/float64. Use strings for
  exact large identifiers; declared result codecs still own result-body types.
  The query/signal TOCTOU window can admit two concurrent submissions and writes.
  Serialize submissions and use distinct await IDs when stale answers could
  otherwise match a later await's reused ID and call identities.
  Unanswered awaited calls have no trajectory tool step until consumption records
  the tool-use/result pair; await and scheduled-tool hooks expose pending work.
  Missing stored call refs fail before prompts. Clarification-only turns preserve
  their streamed transcript with the question in one assistant turn; confirmed
  tool pauses publish and await their
  clarification before the single planner resume.
  Provided-result materializer errors are root non-retryable tool_result_contract
  failures with their original cause. Execution materializer errors stay plain
  wrapped errors and follow the execution retry policy.
  Provided-result RecordContent retries use workflow time
  and transcript-position event identities, with canonical JSON hook payloads.
  Canonical storage deduplicates; hook/stream delivery remains at least once.
- Planner turns are workflow activities, not exactly-once method calls. Generated
  registrations retry failed plan/resume activities up to three attempts by
  default, so model calls and direct side effects can repeat after a late attempt
  failure. Planner implementations must be retry-safe and protect non-idempotent
  effects with stable idempotency keys.
- Workflow graph node IDs cannot contain `#`, which separates generated loop
  iteration IDs. Loop failures permit retries through `MaxIterations`. If every
  iteration fails, return the last iteration's `ToolError`.
- `policy.CapsState` owns tool and recovery counters. Its deprecated `ExpiresAt` field
  is ignored; active-time enforcement belongs to deterministic runtime deadlines
  configured through `TimeBudget`, with external waits pausing that budget.
- An expired active-time budget permits only the time-budget finalizer, once,
  at every resume boundary, including after an await barrier. A terminal result
  already in hand (final response or final tool result, with no tool calls or
  await) completes even if adoption crosses the budget; do not discard it or call the finalizer again.
  Reject planner scheduling when its deadline has expired; finalization uses
  the separate hard deadline that includes its grace period. A finalizer that
  would start at or after that deadline (Budget + FinalizerGrace) is not scheduled;
  the run fails with context deadline exceeded.
- `MaxModelCalls` caps logical model invocation reservations per run. Unset is
  unlimited; explicit DSL/per-run values must be positive. Per-run nil inherits
  the worker default. Initial content recording snapshots the worker-owned cap
  once for all entry paths; replay never rereads it. Existing `RunStore.NextSeq`
  is the admission authority, including concurrent calls and fresh invocations
  on activity retry. Never add an activity-local or completed-call counter.
- Model reservations include preflight/provider failures, summaries, retries and
  finalizers. Adapter-internal HTTP hops share one outer invocation. Children
  have independent RunID caps. Never refund uncertain reservations. Refusal is
  sticky, records `model_call_cap` without a fabricated Started call, and fails
  with `loom_mcp.model_call_cap` after canonical adoption; no recovery or extra
  finalizer follows it. Direct `Runtime.ModelClient` remains outside this policy.
- Retry-and-reflect failure tracking is process-local and limited to 4096
  run/tool keys. Each failure refreshes its key. When full, the interceptor
  discards the least-recently-failed keys, which restart at attempt one.
- Agent workflow starts omit fixed engine timeouts because planner awaits and
  confirmation gates can wait regardless of `InterruptsAllowed`.
- `Bookkeeping()` marks durable side-effect tools that do not consume the
  domain-call budget and do not enter planner-visible history. `TerminalRun()`
  implies bookkeeping and must end the run without another planner call or a
  pause.
- Configure a required completion tool and deterministic time, tool-call, and
  recovery-cap terminal plans through run policy. Terminal execution must
  preserve planner notes, reject partial or paused completion, and fail if any
  terminal call fails.
- `loom-mcp.finalization_reason` is runtime-owned. Remove caller and planner
  values before policy evaluation. Add the authoritative value only to
  finalization tool calls, without sharing label maps between calls.
- Agent-as-tool runs as a real child workflow. Parent and child are linked by `ChildRunLinked`, and parent tool results carry `RunLink`.
- Stream visibility is profile-driven. Child runs are linked, not flattened, by default.
- Runtime schemas come from generated `tool_specs.Specs` and codecs, not `docs.json`.
- Use Loom's `expr.ValueContext` to select, resolve, synthesize and project
  payload examples. Keep integer tokens exact in both `ExampleJSON` and
  `ExampleInput`. Test generated codecs, hidden injected fields and union errors.
- Temporary MCP roots use `expr.PrepareValidateFinalize`. Use
  `codegen.GatherAttributeImports` for all types, including `Any`. Loom accounts
  for map keys and custom Go types when deciding whether to import its runtime.
- Use `ResolveErrorResponse`'s `ServiceError` for MCP flags, including generated
  owners. Never include instance IDs.
- Generation-time JSON embedded in MCP Go source must use
  `json.Deterministic(true)`. Do not change runtime wire serialization merely
  to stabilize generated source.
- Hook activity payloads use JSON v2 with
  `encoding/json.FormatDurationAsNano(true)`. This keeps per-run policy
  durations compatible as integer nanoseconds while preserving field tags and
  duration map-key handling; do not replace it with a global type marshaler.
- Workflow state is the live execution authority, while `runlog.Store` is the
  canonical append-only introspection record and fails closed. Streams, the
  hook bus, and `memory.Store` projections have distinct delivery guarantees;
  never describe them as interchangeable durable transcripts.
- In-process memory components must use `memory.CloneEvent` at ownership
  boundaries. It copies event `Labels` and the canonical mutable values in
  `Data`, so callers cannot mutate retained history.
- Mongo transcript memory writes immutable append buckets to the companion
  events collection and reads legacy single-run documents before those buckets.
  Bucket queries use `created_at`, `_id` order and combined snapshots are
  stable-sorted by event timestamp; equal timestamps retain legacy-before-new
  and deterministic bucket order.
  Do not restore `$push` growth on one run document, and retain both collections
  through the legacy-read compatibility window.
- Pulse `Subscriber.Subscribe` is an auto-ack UI convenience. Durable consumers
  must use `SubscribeManual`, commit idempotently using `EventKey`, and call
  `Delivery.Ack` only after the commit. Malformed manual deliveries expose the
  raw payload and decode error, remain pending by default, and may be acked only
  after an application-owned dead-letter commit.
- The generic activity contracts and handler binding are owned by Loom
  `execution`; engine aliases refer to that one contract. Agent registration
  defaults, JSON encoding and error conversion remain in Loom-MCP. Bind
  `execution/selvedge.New(app)` once per worker, register raw JSON activities
  and dispatch through `Activities.Scope`. Leave MaxInterval unset so Selvedge
  derives it after applying per-call overrides.
- Add activities through `engine.Activity[I, O]` and the generic
  `ActivityRegistrar`/`ActivityExecutor` boundary. Do not add per-feature adapter
  registration/execution methods. Existing agent helpers live in shared
  `AgentActivityRegistrations`/`AgentWorkflowActivities`; each workflow scope must
  bind its own executor. Preserve concrete Temporal signatures and Selvedge JSON
  payloads, names, and scheduling options so saved histories continue to replay.
- Available engine adapters are `inmem`, `temporal`, and `selvedge`.
  Selvedge v0.9.0 applies migration `20261214000000` at startup by default.
  Apply it before startup if managing SQLite or PostgreSQL migrations externally.
  Development schemas predating v0.7.0 have no automatic migration. Complete old runs
  before switching databases. Lifecycle tracing emits completed callback spans, correlated by
  workflow/command IDs. Old histories lack verifiable cancellation targets when
  that metadata was not recorded.
  Selvedge workers own an unstarted App and activate during runtime sealing;
  an optional started client App stays caller-owned across worker replacement.
  Root-run/tool-await queries and `ProvideToolResults` require worker mode.
  Activity defaults and nonzero per-call overrides are recorded, including queues,
  retries and all three timeout kinds. Retry defaults are unlimited/1s/coefficient2,
  maximum100×initial with no jitter; StartToClose defaults to2m. Class defaults
  fill omitted queue-wait/heartbeat limits. Heartbeat recorders retain no details.
  Attempts identify durable claims and may exceed the failure budget after release.
  ExportHistory captures genuine portable histories; ReplayHistory requires only
  registration and runs without workers, activities or hook effects. Selvedge
  histories start at protocol 18 under `testdata/selvedge/`. Live
  typed-input checks and passive offline context observations are distinct proofs.
  SQLite conformance runs under `-short`; PostgreSQL conformance is opt-in via
  `make test-engine-conformance-postgres`. Commit only remote dependency mode,
  verified by `make selvedge-status`.
- Temporal persists workflow history, not the runtime's store defaults.
  Production worker and client runtimes must explicitly share persistent
  `runlog.Store`, `runstore.Store`, and `session.Store` implementations when run introspection and
  session metadata must survive process replacement; configure memory and
  stream projections independently. Tool activity workers must share the run
  store: they write result and server-only content before returning references.
- If you register a Temporal workflow outside `Engine.RegisterWorkflow`, call
  `NewWorkflowContext`. Immediately defer the returned release function. The
  release function removes the completed workflow from the process-local context
  registry.
- Sessionful starts use owned `session.Store.ReserveRun` admission, not UpsertRun.
  Only an error matching `engine.ErrWorkflowStartRejected` may trigger
  `RejectRun`, which conditionally fails the owning still-pending reservation.
  Unknown start outcomes and existing engine execution conflicts stay pending.
  Child reservations atomically link their parent before submission and reuse a
  workflow-replay-stable attempt identity. Replaying a committed link remains a
  no-op after session end; new links still require an active session.
- Run status is monotonic once terminal. The first committed `completed`,
  `failed`, or `canceled` status remains authoritative; later session-store
  updates may enrich metadata but must not reopen or replace that outcome.
- An error graph is a cancellation only when every leaf is `context.Canceled`
  or the engine cancellation marker. The classifier bounds depth, visits, and
  fan-out. It rejects cycles, typed nil errors, panics, and oversized graphs.
- A mixed cancellation and failure graph fails the run and preserves every
  error leaf. `context.DeadlineExceeded` is a failure unless the engine reports
  a canceled run.
- Engine errors are `engine.ApplicationError`, `engine.TimeoutError`, and
  `engine.ErrCanceled`. NonRetryable application failures must never retry.
  Temporal SDK conversions belong in the adapter; `runtime/temporaltrace` remains
  explicitly Temporal-specific and opt-in. The leaf `engine/errtypes` package
  avoids hooks/telemetry import cycles; application code uses the engine aliases.
- The Temporal adapter stores mixed cancellation as a non-retryable application
  failure. One bounded inspection finds its stable type without `errors.As`.
  Activity, child, top-level wait, and restart query paths restore cancellation
  evidence after Temporal failure conversion.
- The Temporal adapter replaces an invalid error graph with a static,
  non-retryable failure. Temporal must not traverse the rejected graph.
- Workflow, one-shot, observed, and restart completion paths sanitize invalid
  graphs before interceptors, hook classification, logging, or serialization.
- A canceled tool activity or agent child stops the owning run. The runtime
  does not convert that cancellation into a failed tool result.
- `TimeBudget` measures active runtime work. Clarification, confirmation,
  typed-input, and external-tool waits pause the budget, so elapsed wall time
  may exceed the configured duration.
- `Idempotent()` is generated metadata for planners/orchestrators. It does not
  provide runtime replay suppression or exactly-once execution by itself.
- Model providers must satisfy the shared conformance matrix for complete and
  streaming calls, tools, structured output, typed thinking, token counting,
  cancellation, normalized errors, and canonical/provider tool-name round
  trips. Rate limits that surface during stream receive must still wrap
  `model.ErrRateLimited`.
- Provider error kinds include `context_overflow` for documented context-window
  failures. Adapters must prove Complete and supported Stream mappings on
  recorded bodies in the shared conformance suite. This error is not retryable
  with the same request. Bedrock context-window stops no longer set
  `OutputLimited`; only `max_tokens` does. Until K14, overflow fails the planner
  activity without shorter-answer/tools-disabled recovery. Ollama truncates to
  `num_ctx` and has no mapping; the gateway has no wire contract to classify.

- Provider adapters implement raw `model.Provider`, not consumer-facing
  `model.Client`. Construct clients with `model.NewClient`; never pass a raw
  provider to a planner or runtime.
- OpenAI Responses accepts only user-message `DocumentPart` with case-sensitive
  `pdf` format and nonempty Bytes, without Text, Chunks, URI, Context, or Cite.
  It preserves the nonempty UTF-8 Name as filename without normalization.
  Each PDF must be below 50,000,000 raw bytes; combined PDFs may total at most
  50,000,000 bytes. The validated client's existing 16 MiB request budget stays
  stricter. Context estimates retain name text and ceil(bytes/2), not base64
  wire size. This does not enable `ToolResultPartsInfo` or multimodal recall.
- Drain `model.ValidatedStreamer` to the literal `io.EOF`, then call
  `Finalize(nil)`. Pass terminal receive or processing errors to `Finalize`.
  `Close` is cleanup-only. Do not expose finalized tool calls or completions
  before terminal validation accepts the stream.
- Raw provider streams own a canonical `Response`, return it only after literal
  EOF, and do not expose a separate metadata side channel. Validated streams
  reconcile that response with every observed chunk before accepting it.
- `ValidatedStreamer.Response()` remains unavailable until the consumer has
  observed literal EOF, even when the validator drained the raw provider ahead
  while withholding terminal chunks. `Finalize(nil)` must fail before that same
  consumer boundary. The first finalization result is authoritative.
- Stream middleware must commit success, tracing status, and adaptive feedback
  in `Finalize`, never on EOF or cleanup-only `Close`. Invocation cancellation
  observed before terminal acceptance rejects the response.
- Runtime model streams publish one provisional presentation lifecycle. Live
  text and thinking carry its presentation ID. Stream finalization stages valid
  content; the planner activity commits all ready presentations in one atomic
  canonical response event, then emits accepted for each presentation, or
  discarded for all of them on any attempt failure. The canonical event carries
  the presentation IDs and authoritative response messages. Partial tool-call
  JSON never leaves the model boundary.
- Streamed tool arguments may normalize an empty payload to `{}`, but malformed
  or truncated JSON must fail with a provider-scoped error. Never silently
  coerce malformed model output into a valid tool payload.
- Gemini and Vertex implement exact `model.TokenCounter` but do not implement
  streaming; `Stream` returns `model.ErrStreamingUnsupported`. Treat streaming
  as a provider capability, not a universal consequence of `model.Client`.
  Unary continuation is opt-in through `MaxGenerationRequests` (initial request
  included; zero rejects continuation; SDK retries are separate). Require one
  candidate, fresh tokens, valid hop usage, bounded output, and terminal STOP.
  Never resume MAX_TOKENS or expose partial output. Aggregate billing stays in
  TokenUsage; RequestInputUsage keeps first PromptTokenCount including cache but
  excluding tool-use prompts for canonical request facts and failed-call evidence.
- Provider-safe tool names must be deterministic, byte-bounded, collision
  checked, and reversible through the request-scoped canonical mapping. Do not
  truncate long canonical IDs without a stable hash suffix.
- Provider tool names and tool-use correlation IDs are separate codecs. For
  Anthropic and Bedrock request encoding, reserve all provider-safe tool-use IDs
  before assigning synthetic `tN` values to unsafe IDs, skip occupied values,
  and keep replayed tool-use/result pairs correlated through one request-local
  mapping.
- Anthropic explicit cache checkpoints mark the nearest preceding cacheable
  block in the applicable system or conversation history. A leading or
  checkpoint-only message can mark a block in an earlier encoded message.
  Encoding must return a validation error when no cacheable block exists. It
  must never silently drop the checkpoint.
- Middleware must preserve optional model capabilities truthfully. In
  particular, a wrapped client implements `model.TokenCounter` only when the
  underlying provider does; do not replace interface absence with a runtime
  unsupported error.
- Toolset tools are runtime-only by default. Project a method-backed toolset
  tool into MCP only with `Expose(AgentRuntime, MCPSurface)` plus
  `MCPPlacement(service, mcpServer)`, and keep the placement on the same service
  as the bound method. Method-level `Tool(...)` declarations remain MCP-only.
- Projected MCP tools use generated toolset specs for MCP `ToolInfo` schemas
  and generated `Dispatch<Tool>Method(...)` for execution. Do not duplicate
  `BindTo(...)` transforms in MCP adapters.
  Validate normalized arguments against that same generated payload schema
  before dispatch, for both direct calls and the discovery proxy.
- Registry-routed generated providers publish only explicit Loom error remedy
  safe messages. Unremedied service failures and result-encoding failures use
  `tool execution failed`; never place raw `err.Error()` text in
  `ToolResultMessage`.
- `Inject(...)` fields are server-owned: generated public payload structs and
  codecs keep them for runtime injection, while generated
  `ToolSpec.Payload.Schema`, `ExampleJSON`, and `ExampleInput` hide them and
  remove them from model-facing `required`. Preserve requirements from both
  the named type and the tool's `Args` declaration. Injection renderers must inspect
  the prepared public payload field and emit pointer or value assignments that
  match its generated Go type.
- Keep direct JSON v2 encoding semantics for fully tagged structs in nested
  MCP envelopes. With `omitempty`, zero and false remain explicit.
- Generated method dispatchers with injected fields validate `MapPayload` output
  before field injection. Mapper errors, nil results, and wrong types become tool
  errors, not panics.
- Map rich features on projected MCP tools by contract. `Inject(...)` reads
  `ToolCallMeta` from `mcpruntime.WithProjectedToolCallMeta` and fails if
  verified request context is absent. `BoundedResult(...)` uses standard MCP
  output schemas, `structuredContent`, and matching JSON text.
  `ResultReminder(...)` stays agent-only and does not enter MCP content.
  Reject `Confirmation(...)` because elicitation is not authorization
  evidence. Reject `ServerData(...)` because MCP metadata cannot guarantee
  exclusion from model context. None of the supported mappings requires a
  client capability.
- Tool confirmation is runtime-owned and design-visible: declare
  `Confirmation(...)` in tool DSL for default approval requirements, or use
  `runtime.WithToolConfirmation(...)` for runtime overrides. The runtime emits
  `AwaitConfirmation`, resumes through `ProvideConfirmation`, records
  `ToolAuthorization`, executes only approved calls, and synthesizes
  schema-compliant denied results. After the entire await queue is satisfied,
  the workflow schedules one logical planner resume and acts on its result.
  This includes planner awaits mixed with tool calls and tool pauses. Resume
  activities remain retryable.
- Service-level `StaticPrompt(...)` declarations are order-independent from
  `MCP(...)`. The service must still declare MCP.
- MCP is a two-way bridge:
  - consume external MCP servers through `runtime/mcp` callers,
  - expose designed services as MCP servers through generated adapters and registrations.
- `FromMCP(service, server)` must resolve an MCP server declared on the named
  service unless the toolset declares inline `Tool` schemas for an external
  endpoint. Reject an unresolved provider that would otherwise generate zero tools.
- The official MCP Go SDK is the only MCP wire transport. It owns protocol
  negotiation, Streamable HTTP, standard SSE, cancellation, and sessions.
- Runtime MCP callers delegate client lifecycle handling to the official SDK.
  For MCP `2025-11-25` and earlier, constructors send
  `notifications/initialized` before they return or send normal requests. If a
  Streamable HTTP server assigns a session ID, the caller includes it. MCP
  `2026-07-28` uses stateless `server/discover` instead.
- The shared SDK bridge selects the POST response type before invoking the SDK.
  SSE is the default. `StreamableHTTP.JSONResponse` selects JSON. Return HTTP
  406 when the client does not accept the selected type. If a client sends only
  the selected type, add both MCP media types only to the cloned SDK request.
  Do not modify the original request.
- The shared SDK bridge installs the JSON-RPC error normalizer as official
  receiving middleware. Preserve typed SDK errors. Map generated invalid and
  resource errors to `-32602`. Map unknown handler errors to `-32603`.
  The official SDK exclusively owns request envelopes and bodies. Do not read,
  buffer, replace, or parse request bodies in bridge or generated code. Do not
  rewrite SDK response bodies.
- MCP designs do not declare `ProtocolVersion`, `Notification`, `Subscription`,
  `SubscriptionMonitor`, or MCP-only `JSONRPC` blocks. Explicit non-MCP
  `JSONRPC` transports remain valid.
- Generate only the MCP service types, adapter, local-provider registration,
  OAuth discovery, prompt provider, and `SDKServer`. Do not generate a native
  MCP client, server, SSE extension, session store, or broadcaster.
- Adapter tool and resource calls are unary. Collect a streaming Loom method
  into one MCP result. Use `runtime/mcp.ReportProgress` for intermediate
  progress.
- Generated MCP service fields use `loom.JSONValue` for `Any`,
  `map[string]loom.JSONValue` for `MapOf(String, Any)`, and
  `loom.Nullable[loom.JSONValue]` only for explicitly nullable `Any`. Optional
  permits omission; nullable permits explicit JSON `null`. Adapter boundaries
  must preserve `jsontext.Value` and `loom.JSONValue` without decoding through
  `any`.
- MCP metadata is design-owned. Implementation `WebsiteURL`/`ServerIcons` and
  list-surface `ToolIcons`/`ResourceIcons`/`PromptIcons`/`DynamicPromptIcons`
  should be declared in the DSL and allowed to flow through codegen into
  `initialize`, `tools/list`, `resources/list`, and `prompts/list`.
- Dynamic prompt design validation requires a non-empty prompt name. It also
  validates all attached icons before code generation.
- OAuth `AuthorizationServer(...)` values must be non-empty HTTPS issuer URLs
  without query or fragment components. Reject invalid values during design
  evaluation so protected-resource metadata cannot advertise invalid servers.
- Generated resource URI decoders must call `runtime/mcp.CoerceQueryTyped`
  with string and repeated-field shapes from the resource payload schema.
  Literal boolean, numeric, and RFC 3339 text must stay strings for `String`
  and `ArrayOf(String)` fields. A one-value array must stay an array. Untyped
  fields keep value inference. Register payload resources as RFC 6570 resource
  templates so the MCP SDK routes query-bearing URIs to the generated decoder.
  Percent-encode field-name bytes that RFC 6570 does not permit in variables.
- MCP skill exposure is design-owned too: declare local agent skill roots with
  `SkillDirectory(...)`. Generated SDK servers implement the MCP Skills
  extension (`io.modelcontextprotocol/skills`, SEP-2640): they advertise
  `capabilities.extensions` with `directoryRead`, serve `skills/list`,
  `skills/get`, and `resources/directory/read` from `runtime/mcp/sdkbridge`,
  and read every skill file through `resources/read`. The extension entry is
  the digest manifest; there is no `_manifest` resource.
- MCP adapter allow policies define the server's maximum resource grant.
  Request-scoped allowed names, including raw `x-mcp-allow-names`, may narrow
  that grant but must never broaden it; request and server denies are additive.
  Treat headers as untrusted input and keep authentication and grant derivation
  in application-owned middleware backed by verified credentials.
- MCP streamable-HTTP sessions bind the issued session ID to one verified
  principal. The generated SDK wrapper must check that pair on every POST, GET,
  and DELETE request. It must reject missing authenticated bindings and
  anonymous-session adoption. Authentication middleware must run outside the
  generated handler.
- `WatchableResource` enables standard SDK subscriptions and makes initialize
  advertise `resources.subscribe: true`. The generated
  `SDKServer.ResourceUpdated(ctx, uri)` method sends resource-update
  notifications. Reject unknown URIs and reject watchable resources with
  stateless Streamable HTTP.
- Model-facing skill exposure is design-owned through
  `Toolset(FromSkills(..., SkillPreload(...), SkillReload(...)))`; generated
  agent registration should wire these skills into `runtime/agent/runtime`
  skill tools rather than MCP resource handlers.
- Long-term memory is separate from transcript memory. `memory.Store` persists
  raw run events, `memory.Searcher` searches indexed raw events, and
  `memory.Service` stores/searches durable `memory.Entry` values. Expose
  long-term memory intentionally with `FromMemory(MemoryLongTerm(), ...)` and
  `PreloadLongTermMemory(...)`; do not overload transcript preload or
  `load_memory` with extracted facts.
  In-memory label filters require key presence even for empty values. Preserve
  deterministic event encoding for idempotent re-ingestion at the same ordinal.
- Local skills use the Agent Skills `SKILL.md` format for both
  `SkillDirectory` and `FromSkills`: required `name` (equal to the directory
  name) and `description`, optional `license`, `compatibility`, `metadata`,
  and space-separated `allowed-tools`; other fields pass through verbatim.
  Loom's retired `id`, `allowed_tools`, `preload`, and `reload` fields,
  non-conforming frontmatter, duplicate names, and skills above 512 files or
  16 MiB are hard errors, not silent skips.
- Generated MCP adapters can opt into progressive discovery with
  `MCPAdapterOptions.ToolSearch`. Compact mode makes `tools/list` authoritative:
  it exposes `search_tools`, `call_tool`, and validated `AlwaysVisible` pins.
  Hidden tools are callable only through the generated `call_tool` tool;
  direct hidden `tools/call` requests are always rejected. `search_tools` must
  support tokenized natural-language queries, fuzzy name/title matching,
  strong name/title match narrowing (exact, normalized, prefix, and contains),
  and DSL tuning through `ToolSearch(...)`; it must return exact `call_tool`
  JSON examples. `call_tool` schema text must require top-level `name` and
  `arguments` and warn not to use `args`.
- Projected MCP tools must participate in compact discovery like method-level
  MCP tools: validated `AlwaysVisible` pins, hidden `search_tools` discovery,
  and `call_tool` invocation through `MCPAdapter.ToolsCall`.
- Generated MCP packages with tools expose an in-process progressive-discovery
  `ToolsetRegistration` built from the same `MCPAdapter`. Its compact specs,
  search, visibility, interceptors, and method/projected dispatch must match
  public MCP behavior without initialization, sessions, JSON-RPC, or HTTP.
- MCP Tasks extension (SEP-2663): `ToolTask()` on a method-level `Tool` lets
  opted-in clients get a durable task; `TaskRequired()` returns `-32021` to
  clients without the extension. `SDKServerOptions.Tasks` takes a
  `runtime/mcp/tasks.Options` with a Selvedge `App`; it is the only durable
  owner of task state. `sdkbridge` depends only on `mcpruntime.TaskEngine`, so
  servers without task tools never link Selvedge. Attempts re-run the tool like
  MRTR retries and need `AttemptContext` to restore identity. Keep
  `docs/formal/MCPTasks.tla` and the `integration_tests/fixtures/assistant/tasks`
  conformance suite in step with any lifecycle change. `notifications/tasks` is
  not available until the MCP Go SDK supports task subscriptions.
- Generated SDK-backed MCP servers expose prompt argument completion for
  enum-backed dynamic prompt arguments and place runtime client-feature
  adapters in request contexts so service code can call `runtime/mcp.Elicit`
  and request-scoped `runtime/mcp.ReportProgress` during MCP calls. Elicitation
  uses the official multi-round-trip `InputRequests`/`InputResponses` contract:
  generated handlers return input-required results and re-enter service code on
  retry, with bounded, versioned opaque request state carrying issued input
  contracts, the exact pending round, and earlier client-supplied responses
  across multi-step flows. Generated servers encrypt and authenticate every
  state value with AES-GCM, bind it to the original logical request, and require
  a stable 32-byte
  `SDKServerOptions.RequestStateKey` shared by endpoint replicas. Treat the
  protected responses as client assertions and never as authorization evidence
  or server-owned state.
  Each `runtime/mcp.Elicit` call requires one round trip. The pinned SDK's
  legacy middleware also supports sequential elicitation for `2025-11-25`
  clients by re-entering until completion. Official `2026-07-28` streamable HTTP
  is stateless and sessionless;
  each retry is a separate POST. Reject wrong input-response types, invalid
  elicitation actions, responses outside the exact pending input-request set,
  changed elicitation contracts on re-entry, and bounded-state violations.
  Preserve invalid-client-input markers through tool dispatch so these become
  protocol errors, not tool-level `isError` results. Code before elicitation
  must be retry-safe.
  MCP `2026-07-28` sampling and roots are deprecated and are not exposed through
  Loom runtime client-feature adapters. Keep official-SDK conversion and
  request-state handling in `runtime/mcp/sdkclient`, not duplicated in generated
  files.
- Runtime HTTP/SSE callers send `loom-mcp/<library module version>` as their
  HTTP User-Agent; local/unavailable build versions use `loom-mcp/dev`.
  `HTTPOptions.UserAgent` overrides this identity independently from MCP
  `ClientName`/`ClientVersion`; invalid header values fail before I/O. Preserve
  existing headers and explicit empty suppression. Host transports retain final
  override authority. Clone the client value and request headers, preserve host
  timeout/jar/redirect/transport policy, and forward `CloseIdleConnections`
  without automatically closing host-owned connections. Do not add retries.
- Runtime HTTP/SSE and stdio callers expose optional `ElicitationHandler`
  callbacks in `HTTPOptions` and `StdioOptions`. Nil leaves elicitation
  unsupported; application callbacks own user interaction and consent. The SDK
  owns capability advertisement and sequential retries. `StdioOptions.MaxLineLength`
  forwards the SDK's inbound frame limit: zero uses 16 MiB, negative disables
  the cap. A framing failure closes the transport. Stateless HTTP request
  failures do not poison later calls, and Loom does not retry failed calls.
- Generated SDK servers and adapters provide typed service descriptors and
  closures to `runtime/mcp/sdkbridge`. The bridge owns common registration,
  tool interceptor composition, prompt and resource dispatch, resource policy,
  skill dispatch, request context, errors, sessions, subscriptions, CORS, and
  observation. Keep schemas, codecs, typed service calls, and result conversion
  in generated code. Do not use reflection.
  The generator reads `sdkbridge.CompatibilityVersion` and emits its value as a
  literal. Keep the version for additive runtime fixes and optional fields with
  safe zero-value behavior. Increment it when old descriptors or callbacks are
  unsafe under the new runtime contract. Regenerate every SDK fixture, including
  `integration_tests/fixtures/sdkbridge_consumer`, after an increment. Do not add
  a compatibility path for old versions.
  Typed-tool descriptors are additive: keep compatibility version 3 and the
  frozen SDK consumer baseline unchanged for descriptor generation alone.
- Generated SDK servers expose Loom transport observability directly through
  `SDKServerOptions.TransportObserver`; keep external middleware wrapping as an
  application-wide alternative, not the only enablement path.
- SDK-backed transport observation enriches terminal events from the official
  SDK's redacted parsed-request summary. Single-message POSTs report method,
  normalized call ID, notification status, and the request or issued session
  ID without rereading the body. SSE stream events receive the same fields
  after parsing. Pre-parse rejections and batches keep protocol fields empty
  and batch count zero. MCP removed JSON-RPC batching in `2025-06-18`.
  Keep parsed request metadata limited to single messages. The official SDK
  owns legacy batch handling and protocol-version rejection; the outer
  observer still reports HTTP outcomes.
- Runtime semantic telemetry is engine-neutral: stable
  `loom_mcp.runtime.*` run/planner/tool metrics and `tool.execute` spans come
  from planner activities and newly inserted canonical events. Planner metrics
  count retryable attempts; run/tool events are event-key deduplicated. Keep
  correlation IDs on spans rather than metric dimensions.
- `telemetry.NewClueMetrics` reports instrument-creation failures through the
  global OpenTelemetry error handler once per effective instrument name. Keep
  this diagnostic fail-soft path when changing runtime metric adapters.
- Preserve explicit source JSON-RPC CORS policies when building the synthetic
  MCP transport. CORS controls browser response policy. The shared SDK bridge
  validates each present `Origin` header on every HTTP method before MCP
  processing, including GET for SSE. It returns HTTP 403 for invalid origins
  and uses bridge-owned `OriginProtection` as the unsafe-method CSRF layer.
- Non-generated HTTP server scaffolds must retain bounded read and idle
  timeouts. Long-lived MCP SSE servers keep `WriteTimeout: 0` so a generic HTTP
  deadline cannot terminate a healthy stream.
- Generated `MCPAdapterOptions.DropIfSlow` is a typed `*bool`: nil keeps the
  safe drop-on-overflow default and an explicit false pointer enables
  backpressure. Do not restore untyped compatibility or silent fallback.
- Codegen should use partial evaluation and `NameScope` helpers rather than string surgery or runtime branching over static structure.
- `loom example` scopes bootstrap, planner, and executor scaffolds by service
  under `internal/agents/<service>/`. Every scaffold uses `SkipExist` and
  must preserve application changes on later example-generation runs.
- Every MCP transport adaptation is owned through stable upstream section
  identifiers and evaluated generator data. Missing or duplicate expected
  sections must fail generation. Never inspect, parse, or rewrite rendered Go
  source to extend an upstream generator; add or replace a named section and
  enforce its exact cardinality instead.
- DSL/codegen/runtime internals should trust evaluated design invariants and fail fast instead of adding speculative fallback paths.
- loom-mcp DSL context failures must name the public DSL function explicitly;
  declarations that require a service `MCP(...)` contract must report that
  missing contract separately from general nesting errors.

- RunPolicy Context configures compaction with TriggerAt, KeepRecentTokens,
  Summarize, Recall and Disable. Tools support KeepResultInContext. Context conflicts with
  Workflow. Every generated planner config has optional ContextModel;
  Summarize requires it. Explicit runtime compaction options override generated default/disabled policy. Recall(false) belongs to ContextRecovery only.
  Keep flags join explicit KeepResultTools at registration and are stamped.
  Disable emits ContextDefault.Disabled; it does not cancel explicit runtime
  options. Workflow protocol remains 19. See codegen-contracts.md and
  user-guides/dsl-reference.md for validation and generated acceptance details.

## Agent Testing

- Harness construction installs a model registration hook before register runs.
  RegisterModel and RegisterModelClient expose only gated clients, after runtime
  context-limit decoration. Retained rt.ModelClient/registration return values
  stay gated in hooks and planners using the supplied run context. Runtime installs
  the private Options.modelHook setter through internal/agenttesthook at init;
  agenttest sets it before construction. No public wrapper option is exposed.
  The hook runs under the registry lock after context-limit decoration and must
  return a non-nil client without calling runtime methods.
  Freeze gate identities before Seal and retain post-Seal verification. Later
  registrations return runtime.ErrRegistrationClosed. Ordinary runtimes have no hook.
- Capture counts interceptor side calls and their outer recorded call once per
  call identity. Direct runtime clients do not record requests; a gated call that
  stops before recording returns ErrCaptureNoModelCall without provider execution.
  Use planner-context clients for recorded requests. Original application-held
  clients (even if also registered), unregistered clients and h.Model clients for
  Decide remain outside capture. Preserve supplied contexts: detached contexts
  without run or call identity cannot be associated with capture.
- Capture supports default and explicit context policies. Summary clients use a
  registered ContextModel.ID and the same FA2 registration-time gate. Preserve
  ProviderConfigurationInfo forwarding and all optional model method sets.
- RawStub result-decoder failures are dispatch `StubError` values, recorded in
  stub and harness calls and reported by Run and Close.
- Request fixtures reject unknown envelope and nested request members by
  comparing the full request to its canonical re-encoding before verifying its
  digest. JSON whitespace and object member order remain flexible.
- Repeat counts failure followed by Skip as a failed attempt. Only skips without
  failure skip the parent and stop. Attempt cleanup restores Setenv and Chdir
  (including PWD) and removes TempDir directories before the next attempt.
  Process-state changes retain the parent test's parallel-test restrictions.
  Repeat obtains the parent ArtifactDir once on the caller goroutine before
  starting attempts; parent-directory failure aborts Repeat. ArtifactDir lazily
  creates stable, distinct attempt subdirectories under that base; files survive
  attempt cleanup and subdirectory creation errors fail the attempt. Documentation snippets reject trailing blank lines; only compiled
  source regions trim them.
  OS and Attr failures remain attempt-local; Skipped reads local state, and
  Output/Attr use attempt-prefixed logs. Fixture reads and writes are folder-confined.
  Child awaits report ErrUnansweredAwait; child-first capture calls name the child
  run and direct callers to capture that agent. Partial eval results retain unique
  check and score names even when Assert fails.

## Candidate Content

- Use `eval/candidate` for declared edit surfaces and immutable byte candidates.
  Keep it a leaf package. Runtime installation belongs to the execution host.
- Declare activation, supported operations, finite limits and binding versions.
  Absent slots are unsupported. Host validators own activation and semantic rules.
- Start drafts from the authorized baseline or a stored frozen candidate.
  Apply atomic edits with expected revisions. Freeze before use by execution code.
- Preserve owned bytes and canonical manifest identities across persistence.
  Use one host-owned Store writer per directory. See
  `references/runtime-contracts.md` and `docs/agent_testing.md` for the contract.

## Eval Scenarios

- Use top-level `eval` for immutable Go/JSONL datasets, scenario validation and
  single-attempt Execute over agenttest sessions. Claim declares criteria only;
  eval does not import eval/judge. See references/runtime-contracts.md.
- Eval JSONL uses LF only, rejects leading/trailing line whitespace and accepts
  at most 16 MiB per line excluding LF; the final LF is optional. Header-only
  files report ErrEmptyDataset at line 2. Validate prefixes every diagnostic
  line while preserving DecodeError and its causes.
- Plan/Run adds validated variant matrices, fresh harnesses, bounded concurrency,
  verdicts, token limits and partial reports. WithDefaultRunOptions forwards run
  defaults through every harness run path. See references/agent-testing.md for
  runner usage and references/runtime-contracts.md for lifecycle and accounting.
- Open/Begin/Writer persist version-1 experiments in a self-gitignored local
  store. New directories use 0700; callers own existing directory permissions. Store full exports plus final messages, EventsUnverified and trace
  IDs for trajectory parity. Read prompt refs and fingerprints from records.
  Resolve last from summaries. Reserved v1 judging fields retain claim subjects
  and tools, judgment subjects and step locators, and judge usage and tokens.
  Map Claim fields explicitly. See references/runtime-contracts.md.
- Keep generated assistant imports in the fixture module. The root module's
  eval tests cover pure contracts and custom callbacks without fixture imports.
- Preserve image and document attachments in stored tool results. Validate
  their fields strictly and preserve dynamic JSON numbers exactly.
- Show/Summary read stored verdicts and reconstruct trajectories. ShowJSON embeds
  trajectories by default; Export adds raw exports. Compare pools repeats on the
  scenario/item intersection, with integer pass fractions, changed check/claim
  fractions, score medians and modal tool-sequence edits. CompareVariants handles
  one experiment; CompareOptions.Parent overlays whole rerun groups. Preserve
  calibration/truncation flags only on affected judgments and all stable warnings.
  Show orphan judgments explicitly. Variant totals retain each comparison's baseline
  intersection. Parent overlays warn about incomplete parents. List returns valid
  sorted summaries alongside joined errors for invalid headers. See docs/runtime.md and
  references/runtime-contracts.md for report formats and ordering.
- Execute supports concurrent use of one harness. Drive, Assert and expectation
  predicates must be concurrency-safe and cooperate with cancellation.
- Eval runner attempts recheck cancellation before factory entry. The first stop
  reason wins; later cancellation joins existing errors. Nil variant Policy
  preserves earlier run defaults. OnAttempt panics stop dispatch, disable later
  callbacks and return a partial report with the panic stack after workers drain;
  the stop reason is callback_panic unless an earlier stop already took effect.
  The triggering record retains the panic in HarnessErr. Raw Usage field sums
  can differ from fallback-based Tokens when recorded TotalTokens are zero.

- Embed eval/evalcli.Main(ctx, args, cfg) in the application command. Keep
  signal handling in the caller. Persist each attempt before stderr progress;
  Finish atomically replaces the attempt log from the final report so callback panic errors survive persistence,
  cancel on sticky store errors, and read the final summary from the store.
  For run, exit 0 includes quality failures and token stops; 1 is operational failure;
  2 is usage error. Never enable live models in the CLI. See
  references/agent-testing.md and references/runtime-contracts.md.
- check <ref> --policy strict evaluates stored attempts without harness/scenarios,
  model calls or reruns. eval.CheckQualityStrict is the pure reusable evaluator.
  Strict requires status complete, at least one attempt, every planned index,
  no truncated tail and all passed verdicts. Text/JSON include counts and stable
  reason codes. Check exits: 0 pass, 3 reject, 2 usage/reference, 1 storage/decode/output.
  last remains newest non-running, including stopped. Use a compiled binary in CI
  so go run does not replace its exit status.
- Config.NewJudge receives judge.NewDirCache(<store dir>/_calibration); wrap its
  result with judging.New and persist Report.Judge before Finish. --no-judge
  skips the factory. ErrLiveModelDisabled prints a notice and runs without a
  judge, leaving gating claims pending; other factory errors fail before Begin.

- Prepared attempts use exclusive `Config.PrepareAttempt` with a matching `PreparedWriter`.
  Persist receipt/capture before registration; close, quiesce, collect and retain before release.
  Require positive cooperative callback timeouts. Never wrap their observer with `Writer.OnAttempt`.
- Explicit `Probe`/`BeginProbe` run one prepared attempt without quality assertions.
  Quality remains `not_assessed`; all probes stay outside quality denominators.
  Prepared/probe stores use schema 2; legacy schema 1 output remains unchanged.
  Keep provisional artifact marks after failed quiescence. See runtime-contracts.md.

## Eval Judge

- `eval/judging` implements eval.OutcomeJudge and renders answer, last-run
  trajectory, session and root-run step prefixes. Current result bounds are
  excluded from step prefixes; earlier completed results retain their bounds.
  Execute resolves placeholders;
  Run prepares calibration before dispatch, judges after Close under a separate
  five-minute default timeout, and counts judge tokens toward the budget.
  Gating judgment errors are errors, non-entailed units fail, absent judgments
  stay pending. Deterministic metrics are always prepended and recurse through
  child totals. Persist Report.Judge with Writer.SetJudge before Finish.
- `eval/judge` judges rendered text with a forced `record_judgments` tool through
  Complete, temperature zero, no thinking and a required positive output cap.
  It imports neither eval nor trajectory. Codex rejects the required MaxTokens.
- Task, reference and claim text are quoted with escaped control characters;
  subject text is fenced. PromptHash includes the quoting contract.
- Validate claims and complete request size before calibration. Renderer elision
  sets Input.Truncated; the judge never cuts input. Default request cap is 512 KiB
  and schemas are capped at 1 MiB. Corrections also obey the request cap.
- Calibration runs once per Judge, with four built-ins plus user examples and
  one call per non-empty example. New rejects blank examples unless every expected
  label is not_addressed. Accepted blank examples make no call and label every
  claim not_addressed. Caller cancellation or deadline expiry permits a later
  calibration retry on the same Judge even if the provider returns another error.
  Active waiters retry with their own contexts; canceled waiters receive their
  own context error. Other infrastructure failures remain
  retained by that Judge. Cache completed passes and failures, never infrastructure
  failures or judgments. Raw corrections echo only declared tools with JSON object
  inputs; malformed inputs and wrong tools receive user-message diagnostics.
  Recalibrate bypasses completed cache entries. See
  references/runtime-contracts.md and docs/runtime.md for correction and cache rules.
- Config.Live uses agenttest.LiveModelEnabled; scripted clients leave it false.

- Named tool customization callbacks execute once. Materialize their local
  `Required` constraints on the copied declaration after customization, preserving
  the original shared type and any callback-selected replacement type.

- JSON transport union adapters must populate `uniongen.Field.MethodName`,
  `FieldName`, and kind suffixes from `unionnames.Resolve`, matching Loom's
  shared renderer and transforms.

## Command Reminders

```bash
go install github.com/CaliLuke/loom/cmd/loom@v1.15.0-alpha.3
loom version
loom gen <module-import-path>/design
loom example <module-import-path>/design
```

- Correct: `loom gen example.com/myapi/design`
- Incorrect: `loom gen ./design`

## References

- `references/agent-testing.md`: application agent/tool tests with agenttest, expect and trajectory.
- `references/repo-map.md`: source routing for repo docs and packages
- `references/runtime-contracts.md`: current runtime, planner streaming, stream profile, and agent-as-tool rules
- `references/codegen-contracts.md`: current DSL/codegen/type-ref/MCP generation rules
- `references/user-guides/runtime.md`: broader runtime narrative and examples
- `references/user-guides/toolsets.md`: toolset behavior, retry hints, injected fields, executors
- `references/user-guides/composition.md`: agent composition and child-run UX
- `references/user-guides/mcp-integration.md`: current MCP routing and caller examples
- `references/user-guides/testing.md`: testing patterns
- `references/user-guides/production.md`: production operations and deployment patterns

## Selection Rules

- For an application's agent/tool tests, start with `references/agent-testing.md`.
- Start with `references/runtime-contracts.md` or `references/codegen-contracts.md`, depending on the task.
- Use `references/repo-map.md` to jump into the right repo docs or packages.
- Use the `references/user-guides/*.md` files only when the contract files and repo docs are not enough.
- When docs and code disagree, trust the current repo code and update the skill/reference files accordingly.

## K18 session continuation (protocol 17)

Only successful compaction roots with a final response publish; failed/canceled
roots record a skipped outcome, and children/default-only agents do not publish.
RecordContent fixes predecessor, position and limits. Copy only rendered bytes
from Origin.Scope, preserving origins and SummaryPos. ContinuationStore requires
ID-first body comparison and atomic head advancement after run_sealed. Minimal
carry means bounded text/argument parts and placeholder results, independently
of the implementation flag. Preview each shrink from the original rendered part;
re-carry keeps one argument wrapper and the original omitted-byte count.
Seal payloads omit continuation fields for ordinary agents and never duplicate
head/pending state. Recall and citations walk recorded Prev, never the live head.
Optional Pos/Prev exports and schemas remain backward compatible. Overflow retry
errors retain adopted usage for start/resume accounting. Record continuation
from a second run in the same session. Structural templates remain 5.

## K22a multimodal tool-result API

K22a retained protocol 17; K22b advances to 18. Runtime-owned ToolResultPart.Parts accepts images
and byte/URI documents with Cite false, never error results. Empty Parts retains
existing JSON bytes. Anthropic and Bedrock Claude encode attachments; unsupported
adapters fail before I/O with model.UnsupportedPartError. ToolResultPartsInfo is
an optional capability forwarded by all client wrappers. Recall attachment reads
and recorded support facts are K22b, not part of K22a. See runtime-contracts.md.

### Multimodal recall (K22b, protocol 18)

A result read pages text, including document Text and Chunks in original part
order. At offset zero it lists every image and byte/URI document in
`attachments`, with the original 1-based part index, kind, format, bytes and
estimated tokens. Read one attachment with
`{"read":{"id":"1","part":"attachment","index":2,"offset":0}}`.
Only attachment reads accept `index`; their offset must be zero. Each spends one
read allowance. Text parts and missing indices return `recall_not_found`.
Malformed input returns `recall_invalid_input`.

The activity selects only original user-message parts in the current run or an
authorized earlier run reached through the recorded continuation chain. It
never follows server-only Record/Output content or a tool result's attachments.
Reading a recall result returns its JSON source descriptor without attachments.
Successful reads clear document Cite, copy a canonical user-message part blob
into the current scope, and return its hash; attachment bytes never cross the
workflow boundary. The next model request includes that part in
`ToolResultPart.Parts`. Clearing, hiding and eviction remove these parts from the
rendered result. They are not checkpoint pins.

`RequestFacts.tool_result_parts` records support from the registered client.
The first view-bearing observation fixes each model's support. Compaction and
RunRecord intersect all observed models in sorted order; support starts empty
and can narrow only when another model appears. Recovery without threshold
compaction uses the same facts. The workflow stamps this intersection and
ProtectRecentToolTokens resolved at MinB into each recall activity.
Image and byte-document uploads must fit the provider byte ceiling and the token
allowance. Images cost 1,500 tokens; byte documents cost ceil(bytes/2). URI
documents cost 1,500 tokens with no byte ceiling; their descriptor reports zero
uploaded bytes. Unsupported reads return `recall_unsupported_part` with format,
bytes and reason (provider, too_large or uri). Size rejections add `limit` and
`limit_unit` (`bytes` or `tokens`); other rejections omit the unit. A switch
to narrower support after recall fails with the typed non-retryable adapter error;
automatic degradation remains follow-up work.

`context_recalled.parts` counts returned attachments (omitted at zero). Carried
tool results drop attachment blobs and NonText, retain their JSON descriptor,
and become previews. Summary inputs and GenAI telemetry omit nested attachments.
Request snapshots preserve them; `agenttest.LastToolResultParts` matches them.
Protocol 18 includes main, budget, summary, child, child_run, confirmed_pause,
continued and multimodal real Temporal histories. Protocol 17 rejects before
workflow effects; its run-record exports remain readable. Drain v17 workflows
before deployment. Structural TemplateProtocolVersion stays 5.

### Qualified defaults (K21a, protocol 19)

Planner agents stamp Default and KeepNonTextResident unless disabled or explicit.
WithContextQualification self-certifies exact configuration/model pairs; only
Bedrock routing prefixes normalize. The first adopted view-bearing terminal call
fixes qualification and support. New models narrow eligibility. Explicit opt-in
retains canonical bytes, unknown-limit errors and its default attachment waiver.
Default unknown limits remain diagnostic. Reserved recall names disable defaults
with one registration warning. ContextDefault.ContextModel uses a registered ID;
WithoutContextDefault disables the default, with explicit options authoritative.

RecordContent checks exact original attachment compatibility when required,
including pending and evicted entries, before threshold decisions. Compact
coverage/support facts and canonical adoption keep P2 unchanged. Missing content
fails; residency is sticky, diagnosed once, and never blocks overflow recovery.
RunRecord verifies self-contained export evidence and first failed-call provenance.
Successful qualified/nonresident defaults may publish continuation; other defaults
preserve the previous head, and stores lacking continuation support start fresh.
Both engines reject earlier, future or missing protocol versions
before effects. Structural templates stay 5. Retired policy APIs have no aliases; use Context and registered ContextModel.
No production qualifications or live-provider gates are introduced here.

- Codex terminal responses must retain completed provider message boundaries. Never replay individual streaming text deltas as separate assistant messages.

- Codex defaults to client compatibility revision `0.162.1` (live-validated with `gpt-6-luna`). Treat a catalog model rejection as potentially revision-dependent; use the supported `ClientVersion` option only with verified compatibility.

### Retained experiment inspection

Use `eval/inspect` for immutable bounded views of explicitly published experiment evidence.
The host fixes origin, candidate/baseline identity, attachments, expected outputs, scope and versioned role policies.
Keep solver/selector metadata free of internal names, lineage, provenance and run/call identities.
Canonical projections deny private/configuration/reasoning leaves before host callbacks. Nil artifact redaction makes no sanitization claim.
Retain candidate/eval/inspect roots for locator lifetime. Reopen uses persisted approved bytes without callbacks.
Use `references/{agent-testing,runtime-contracts}.md` for publication, role, cap, missing/provisional and restart contracts.
The external `eval/component_inspect_test.go` proves physical unopened sources, exact outputs/renderings, linked diffs and process restart.

### Optional experiment control

Use `eval/control` for explicitly granted Go/native candidate editing, durable host submissions and scoped evidence reads.
Keep `Executor` host-owned; acceptance persists request/job identity before acknowledgement and never replays uncertain effects.
Use direct UTF-8 `content` OR canonical `content_base64` for put, expected revisions for edits and frozen digests for submissions.
Bind `EvidenceProvider` per authorized durable job to a fresh finite `inspect.View` with fixed role/policy.
Do not expose JobRecord/Submission, raw error causes, selector lineage or caller-selected scope/roots/credentials/live permission.
`eval/controlcli` remains a leaf adapter over existing `evalcli.Extension`; its binder must honor the selected store.
Use `store.Dir()` for the selected absolute eval directory and derive adjacent host-owned state from it; keep paths out of model requests.
Cancellation intent is not stoppedness. Terminal job states are immutable; lost execution ownership becomes interrupted.
See `references/{agent-testing,runtime-contracts}.md` and the control/recovery/agent-feature tests for contracts and executable wiring.

## Consumer experiment reuse

Use explicit candidate `PreviewCopy` then confirmed `Copy` for reusable component closures; never infer reuse from eval Parent.
Keep v1 identity unchanged without origins and use v2 only for immediate-source provenance.
Validate host binding/activation support before installing frozen bytes.
Require real helper stdout and generated-child output to affect retained consumer deliverables.
Task B must begin from baseline, import only a previewed selected procedure closure and read fresh B facts.
Keep memory/plugins unadvertised unless a host implements them; instructions never grant security authority.
See `references/agent-testing.md` and `references/runtime-contracts.md` for proofs and production consumer boundaries.
