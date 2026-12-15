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

### Findings from v1.15.0-alpha.1

**Prioritize tool examples and error metadata.**

- [Tool examples](../codegen/agent/specs_builder_misc.go) predate Loom's
  [example canonicalizer](https://github.com/CaliLuke/loom/blob/v1.15.0-alpha.1/expr/example_canonicalization.go).
  In [AuthoredPayloadExample](../codegen/agent/tests/testscenarios/authored_payload_example.go),
  change `limit` to `Int64` and set its example to `9007199254740993`.
  On both v1.14.0 and v1.15.0-alpha.1 the generated schema kept the integer
  but `ExampleJSON` contained `9007199254740992`. The local helper decodes
  through `any` before rewriting unions. In separate helper probes it wrapped
  an untagged string and kept `field:wire` as the key. Loom preserved the
  string and integer and used `wire`. Evaluate
  `expr.CanonicalizeExample` before any lossy JSON conversion and
  `ValueContext.ProjectJSON` for validated projection. Preserve
  [authored examples, hidden injected fields and tool/path errors](../codegen/agent/tests/golden_authored_payload_example_test.go).
  Canonicalization alone can return an unmatched example unchanged.
- [MCP error data](../runtime/mcp/error_data.go) resolves the owner and then
  asserts a concrete type. A named owner exposing a matching
  `LoomServiceError()` lost its temporary and timeout flags in that assertion.
  [Loom's resolved response](https://github.com/CaliLuke/loom/blob/v1.15.0-alpha.1/pkg/error_response.go)
  already supplies `ServiceError` with both flags. Use that field when adopting
  the behavior. Keep [instance IDs private](../runtime/mcp/error_data_test.go)
  and preserve [ownership across joins](../runtime/mcp/error_ownership_test.go).

**Reduce duplicate generator code.**

- [Import helpers](../codegen/shared/import_utils.go) date to 2025. Loom added
  [both helpers](https://github.com/CaliLuke/loom/blob/v1.15.0-alpha.1/codegen/import.go)
  in March 2026. `JoinImportPath` has an identical body and matched nine path
  combinations. Delegate path resolution directly. Loom already traverses
  recursive types and unions. Retain the `Any` runtime import until
  [Loom #1092](https://github.com/CaliLuke/loom/issues/1092) is resolved in a
  pinned release and [generated Any tools compile](../codegen/agent/any_types_compile_test.go)
  with Loom's imports alone.
- [Temporary root validation](../codegen/shared/expr_builder_base.go) manually
  swaps global state and runs three passes. Prefer
  [`expr.PrepareValidateFinalize`](https://github.com/CaliLuke/loom/blob/v1.15.0-alpha.1/expr/root_runner.go).
  Preserve [pending diagnostics and caller state](../codegen/shared/expr_builder_base_test.go)
  and check that invalid roots never finalize.

**Consider a framework extension for activity adapters.** Loom already owns
the [typed activity contracts](../runtime/agent/engine/activity.go). Its
[Selvedge registration](https://github.com/CaliLuke/loom/blob/v1.15.0-alpha.1/execution/selvedge/activities.go)
requires typed handlers. A general adapter for type-erased registrations
could share [JSON invocation](../runtime/agent/engine/internal/activity/handler.go)
and [option conversion](../runtime/agent/engine/selvedge/activity_options.go)
for callers using the same backend. Require equivalent payloads, per-call overrides, retry caps
and replay before replacing either. Keep class defaults and heartbeat context
local. The [workflow roles](https://github.com/CaliLuke/loom/blob/v1.15.0-alpha.1/docs/execution.md#durable-workflow-roles)
lack signals, queries, cancellation and child workflows. Those capabilities
still require the native engine, including cancellation for
[MCP tasks](../runtime/mcp/tasks/engine.go).
