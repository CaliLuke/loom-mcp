# Loom compatibility verification

Use this process before releasing Loom when the candidate includes changes that
could affect `loom-mcp`. It proves the unreleased sibling checkout first, then
records the new published tag as the reproducible CI baseline.

## Preconditions

- Start with clean, reviewable worktrees in both sibling repositories.
- Use the canonical `loom` checkout at `../loom`, or set `LOOM_DIR` explicitly.
- Install the toolchain required by both repositories, including Go, `protoc`,
  the protobuf generators, and `golangci-lint`.
- Choose the intended Loom release version before starting. Do not put an
  unreleased version or a branch name in any `loom-mcp` module file.

Record these inputs in the release or pull request notes:

```bash
git -C ../loom rev-parse HEAD
git -C ../loom describe --tags --always --dirty
git status --short --branch
make loom-status
```

If either checkout contains unrelated changes, identify and preserve them. Do
not use `git clean`, `git stash`, `git reset`, or `git checkout` to prepare the
test.

## 1. Prove the Loom release candidate locally

Point all five managed modules at the exact sibling checkout:

```bash
make loom-local
make loom-status
```

The status output must show the same absolute local Loom path for the root,
assistant, agent-features, SDK bridge consumer, and quickstart modules. Every
path must resolve to the recorded candidate commit.

Regenerate current checked-in surfaces because compiler success alone does not
detect generator contract drift:

```bash
make gen-registry
make regen-quickstart
make regen-assistant-fixture
make regen-progressive-discovery-fixture
make regen-agent-feature-fixture
```

Increment `sdkbridge.CompatibilityVersion` before you regenerate
`sdkbridge_consumer`. You can repeat regeneration while the version increase
is not committed. Commit the runtime version, the design, and generated files
as one change. CI compares this snapshot with the pull request or push base.

Review the diff before testing. Each generated change must come from the Loom
candidate. Investigate unexpected changes as compatibility failures. Never
edit generated files by hand.

Run the routine repository gates, including generated application fixtures:

```bash
make ci
```

Run `make qualification` additionally when changing compaction qualification,
statistical evaluation or full growth contracts. It preserves the complete
longrun and 1,000-step workloads. Do not also run the exhaustive `make itest` or
`make verify-mcp-local`, which would duplicate that acceptance work. Routine CI
success does not establish statistical or live-provider qualification.

`make test-timing-qualification` separately checks Temporal dispatch latency
and exclusion of external waits from the active-time budget. It runs in scheduled
qualification; use a host without competing build workloads for these measurements.
Routine fixture acceptance synchronizes on hook state with bounded waits and
reports the observed events when a required state is not reached.

All required checks must pass. If a failure is caused by Loom, fix it in Loom and
repeat this section from regeneration. Do not add a `loom-mcp` workaround for
an upstream regression. Record the failing command, package or scenario, and
relevant test output in the Loom release issue or pull request.

A failed check gates the affected upgrade or release; it does not end the task.
Fix the root cause in the owning repository within the authorized scope and
continue independent authorized work. Keep investigation focused on the evidence
needed for a fix or actionable upstream ticket, without unrelated rabbit holes.
Escalate only when further progress requires unavailable access, a user decision,
or an action outside the authorized scope. Never replace a root-cause fix with a
local shim or bypassed check.

## 2. Publish and pin the Loom release

Only after the local ladder is green, commit and push the Loom candidate and
dispatch `make release SOURCE=<full-loom-commit-sha>` from `../loom`. Follow the
trusted workflow through completion and verify its exact-source CI evidence.
The workflow allocates an alpha; stable publication explicitly promotes an
existing alpha with `make release-promote ALPHA=vX.Y.Z-alpha.N VERSION=vX.Y.Z`. The GitHub Release prerelease state must match the tag: true
for a hyphenated semantic prerelease and false for a stable tag. Confirm that
both the tag and GitHub Release exist:
```bash
git -C ../loom ls-remote --tags origin "refs/tags/vX.Y.Z" "refs/tags/vX.Y.Z^{}"
gh release view vX.Y.Z --repo CaliLuke/loom
```

Then update `REMOTE_VERSION` in `scripts/loom_core_mode.sh` and switch the
managed modules to the release:

```bash
make loom-remote
make loom-status
make verify-generated
```

`make loom-remote`, `make loom-local` and `make update-mcp-go-sdk` also record
the workspace module checksums in `go.work.sum`. Commit `go.work.sum` with the
`go.mod` and `go.sum` changes. `make verify-generated` fails when `go.work.sum`
is incomplete.

Update the longrun fixture separately while `make loom-remote` omits it.
The root, assistant, longrun, SDK bridge consumer, quickstart and agent-features
modules must require the same Loom release without local replacements.

```bash
rg -n 'github.com/CaliLuke/loom v|replace github.com/CaliLuke/loom' \
  go.mod quickstart/go.mod integration_tests/fixtures/*/go.mod
```

Update user-facing install/version examples, such as the root `README.md`, in
the same change.

## 3. Prove published-module parity

Repeat the gates without local replacements so the result matches CI and a
downstream user's module graph:

```bash
make ci
```

Inspect the final diff and module graph:

```bash
for mod in go.mod quickstart/go.mod integration_tests/fixtures/*/go.mod; do
  echo "$mod"
  GOWORK=off go -C "$(dirname "$mod")" list -m github.com/CaliLuke/loom
done
git status --short --branch
```

The compatibility change is ready only when local candidate verification and
published-tag parity both pass. Include the Loom commit, Loom tag, generated
diff summary, exact verification commands, and any compatibility impact in the
pull request or release notes.

## Review Loom reuse

For each upgrade, inspect the published API and revisit older helpers, including
ones outside the release diff. For new work, check the relevant area before
introducing another implementation. Resolve the source that consumers see with
`GOWORK=off go list -m -f '{{.Dir}}' github.com/CaliLuke/loom` in remote mode.

1. Compare the local contract with the public API. Read the change that
   introduced the local behavior and the tests that protect it. Look for newer
   APIs in generation, validation, error handling and execution.
2. Exercise both paths on the same inputs. For generators, compile the output
   and check the wire value. For durable execution, check recorded history and
   replay. Distinguish a helper comparison from an end-to-end test.
3. Record what can move to an existing API, what needs a general framework
   capability, and what must remain application or protocol policy. Update the
   findings below with evidence and a removal condition. Retire resolved items.
4. Keep independent refactors separate from the bump. Check for an upstream
   report before filing a confirmed defect or necessary workaround. Use a
   standalone example in the receiving project's terms. A possible extension
   needs a general use case and separate authorization for upstream development.

### Reuse baseline for v1.15.0-alpha.4

Loom's numeric enum comparison for imported OpenAPI examples and map key
formatting for CLI examples are internal to those paths. Keep using the public
`ValueContext` for MCP tool examples. The tool generator still owns the
decision to omit injected arguments from the advertised schema.

- [Tool examples](../codegen/agent/specs_examples.go) use Loom's
  `ValueContext` for selection, synthesis, resolution and JSON projection.
  [Generated specs](../codegen/agent/tests/golden_authored_payload_example_test.go)
  must preserve exact integers in both example forms, omit injected fields
  and identify the tool and field for invalid union examples.
- [MCP error data](../runtime/mcp/error_data.go) takes flags from
  `ResolveErrorResponse`'s selected service error. Keep instance IDs private.
- [Temporary roots](../codegen/shared/expr_builder_base.go) use
  `expr.PrepareValidateFinalize`. Construction errors stop the build before
  entering Loom's isolated evaluation session.
- [Import helpers](../codegen/shared/import_utils.go) delegate path resolution
  and import collection to Loom. Since [Loom #1092](https://github.com/CaliLuke/loom/issues/1092),
  the collector includes the runtime for `loom.JSONValue`. Check that
  [generated Any tools compile](../codegen/agent/any_types_compile_test.go)
  and that [plain Go map keys and type overrides](../codegen/shared/import_utils_test.go)
  introduce no unused runtime imports.
- [Selvedge activity registration](../runtime/agent/engine/selvedge/activities.go)
  uses Loom's caller-owned registry with the existing raw JSON contract.
  [Dispatch](../runtime/agent/engine/selvedge/activity_execution.go) binds each
  executor to its workflow scope. Preserve [retry and timeout overrides](../runtime/agent/engine/selvedge/activity_options_test.go)
  and [recorded history replay](../integration_tests/fixtures/agent_features/selvedge_replay_test.go).

### Remaining opportunities

A general JSON invocation API for Loom's type-erased `execution/adapter.Handler`
could replace the [local handler bridge](../runtime/agent/engine/internal/activity/handler.go).
It would need to construct the declared input, support error-only handlers
and preserve the existing JSON bytes without an envelope. Revisit native
workflow ownership only if Loom exposes signals, queries, cancellation and
child workflows. [MCP tasks](../runtime/mcp/tasks/engine.go) also require cancellation.
