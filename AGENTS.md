# Repository Guidelines

## Working Style

- Plan before acting. For work touching 1-2 files, state a short plan and implement. For 3+ files, write a step-by-step plan first.
- Read before editing. Search the repo and current docs before changing code.
- Fix root causes. Do not ship local workarounds.
- Keep status updates short during multi-step work.

## Scope Control

- Before editing, write the ticket contract. List required behavior, acceptance proof, affected surfaces, and explicit exclusions.
- Treat the issue body and user instructions as the scope boundary.
- Do not add adjacent fixes, refactors, compatibility work, or speculative edge cases.
- Add work only when the contract requires it or the current diff causes a regression.
- Record an out-of-scope finding as follow-up work. Necessary gate repairs are part of completing the requested work and do not require another routine approval.
- For scope beyond the requested behavior and necessary gate repairs, get explicit user approval. Update the contract before you continue.
- Freeze the scope before implementation. Freeze the diff before final verification.
- During review, classify findings as contract blockers, diff regressions, or follow-ups. Only blockers and regressions reopen the diff.
- Run targeted checks while editing. Run each required repository gate once after the diff is frozen.
- Diagnose lint, formatting, and test failures, fix their root causes, and rerun the affected gates. Investigate tooling and cache faults before treating diagnostics as source defects.
- Keep unrelated gate repairs in a separate focused ticket and commit, then continue the original work. Do not stop merely because a repair is outside the original diff.
- Preserve checks, thresholds, and mandatory hooks. Do not suppress diagnostics or bypass hooks to make a gate pass. Escalate only when repair needs unavailable access, a product decision, or an irreversible action beyond the user's authorization.
- Implement each ticket as exactly one atomic commit. Never combine tickets or split one ticket across commits.
- Before each commit, get one independent review of the frozen diff against the ticket contract.
- Resolve contract blockers and diff regressions. Treat all other review suggestions as follow-up work.
- After a correction, freeze the diff and get one new review. Do not change the diff after a clean review.
- Prefer less code, strong contracts, and fail-fast behavior over defensive fallbacks.
- **Avoid unnecessary backward compatibility.** Add or keep a legacy API,
  alias, fallback, or version branch only when a supported contract or a
  verified consumer requires it. State what depends on it and when it can
  be removed. An old test alone is insufficient evidence.
- When replacing behavior, remove obsolete paths and tests that cover only
  those paths. Preserve tests for supported contracts, including generated
  consumers. Document any required regeneration or migration.
- Use the repo-local skill at `.agents/skills/loom-mcp/SKILL.md` for framework-specific guidance.

## Go Style

- Use Go 1.27+ and format with `go fmt ./...`.
- Group stdlib imports separately. Let `gofmt` order them.
- Use `lower_snake_case.go` filenames and keep files reasonably small; split proactively when a file starts carrying multiple concerns.
- Exported identifiers require GoDoc. Non-trivial helpers should have brief contract comments.
- Prefer `any` over `interface{}` in new code.
- Keep signatures on one line when they fit; only wrap genuinely long signatures.
- Never ignore errors or discard them with `_`.
- Use `len(x) == 0` directly for slices and maps; do not guard `len` with nil checks.
- Use multi-line blocks. Do not write single-line `if`, `for`, `switch`, or `func` bodies.

## File Organization

Order declarations as:

1. Types
2. Constants
3. Variables
4. Public functions
5. Public methods
6. Private functions
7. Private methods

Within each section, place main logic first and helpers last.

## loom-mcp Repo Rules

- Design packages are the source of truth. This includes top-level `design/*.go`, service-local design packages such as `registry/design`, and fixture designs such as `integration_tests/fixtures/assistant/design`.
- Never edit generated `gen/` files by hand.
- Put validations in the Goa DSL, not in service internals.
- Use Goa import paths for generator commands, not filesystem paths.
- After design changes, regenerate with `loom gen <module-import-path>/design`.
- Run `loom example <module-import-path>/design` only when new scaffold files are intentionally desired.
- Prefer repo `make` targets for standard generation flows:
  - `make gen-registry` for `registry/design`
  - `make regen-assistant-fixture` for `integration_tests/fixtures/assistant/design`
- User-facing DSL, runtime, or codegen changes must also update the repo docs under `docs/` and any corresponding external docs set that publishes this project.
- The upstream Model Context Protocol reference lives in the submodule at `third_party/modelcontextprotocol`; the canonical spec folder for this repo is `third_party/modelcontextprotocol/docs/specification`.
- Keep repo-local skills current with the product. Update the skill files directly rather than adding sidecar delta documents.
- When bumping the forked `github.com/CaliLuke/loom`, pin a release tag (`vX.Y.Z`), not a branch. The fork cuts releases from its checkout via `make release VERSION=...`; resolve the freshest tag from actual refs (`git ls-remote --tags`, `gh release view`), update `REMOTE_VERSION` in `scripts/loom_core_mode.sh`, and run `make loom-remote` so root, fixture, and quickstart modules move together (bump `integration_tests/fixtures/agent_features` separately).
- Do not use web search to verify whether a release exists. Check releases, tags, or published module versions from the authoritative source directly, such as `git ls-remote`, `gh release view`, or `go list -m -versions`.
- Use local Loom checkout mode for iterative development and the pinned remote fork for CI. The standard toggle is `make loom-local` for local iteration and `make loom-remote` before CI-facing verification or commits. `make loom-status` shows the current mode.
- After switching to local mode, use `make ci-integration` for the routine MCP fixture/framework verification ladder. `make verify-mcp-local` additionally runs exhaustive longrun qualification.
- Use `make regen-assistant-fixture` when the assistant MCP fixture design changes so generated churn is intentional and reproducible.
- The canonical local core checkout for this repo is the peer folder `../loom` (loom-mono layout); `scripts/loom_core_mode.sh` resolves it relative to the repo root and honors a `LOOM_DIR` override. If local mode points somewhere else, treat that as drift and correct it before interpreting test results.
- Do not compensate in `loom-mcp` for upstream `loom` regressions. If a bump breaks this repo, reproduce the failure, identify the owning code, and record a concrete upstream ticket. Fix the root cause in the owning repository within the authorized scope; never add a local shim or bypass verification. Keep the affected upgrade or release gated until its checks pass, but continue independent authorized work. Bound the investigation to evidence needed for a fix or actionable handoff; do not pursue unrelated rabbit holes. A failed upgrade is not an instruction to stop working or end the task. Escalate only when further progress requires unavailable access, a user decision, or an action outside the authorized scope.

## Testing

- Before non-trivial work, write a behavioral test matrix from the frozen ticket contract. Add failing tests or exact executable scenarios before implementation. Do not add test dimensions that the contract excludes unless the current diff introduces them.
- Write fast, deterministic, table-driven tests in `*_test.go`.
- Name tests `TestXxx`.
- Prefer `testify/assert`; use `testify/require` only when the test cannot continue after a failure.
- Treat pre-commit and commit-time hooks as mandatory. If a hook fails for any reason, fix the problem before committing; do not bypass the hook, do not use `--no-verify`, and do not classify the failure as unrelated debt to avoid fixing it.
- When bumping frameworks or dependencies, or when doing refactors or general improvement work, run the full verification suite rather than only targeted package checks. At minimum this means `make lint`, `make test`, and `make ci-integration` before calling the work done. `make ci` adds generated-output, build, publisher and Docker checks. Run `make qualification` for changes to compaction qualification, statistical evaluation or full growth contracts; it is not required for every change. `make itest` remains the exhaustive combined integration command.
- Normal verification flow:
  1. `make lint`
  2. fix issues
  3. `make test`
  4. `make ci-integration` when integration behavior changed
- For local Loom framework validation, verify in this order:
  1. Choose Loom source intentionally: `make loom-local` for iterative local feedback, `make loom-remote` for CI/parity checks.
  2. Regenerate all affected outputs intentionally:
     - run `make gen-registry` when registry design or upstream generation behavior changed
     - run `make regen-assistant-fixture` when the assistant fixture design or upstream generation behavior changed
  3. Run `make ci` once for generation, build, lint, unit/coverage, routine integration and Docker checks.
  4. Run `make qualification` when the change affects compaction qualification, statistical evaluation or full growth contracts. Do not duplicate it through `make itest` or `make verify-mcp-local`.
- If a new `loom` fork bump breaks only integration semantics, do not patch around it in `loom-mcp`; capture the failing scenarios and return upstream tickets with exact scenario file references.

## Safety

| Action | Policy |
|--------|--------|
| `git clean/stash/reset/checkout` | FORBIDDEN |
| `go clean -cache` | FORBIDDEN during normal work |
| edit `gen/` directly | FORBIDDEN |
| new dependencies | explain why first |
| changes touching 3+ files | describe the plan first |

## Repo Skills

- Use `.agents/skills/loom-mcp/SKILL.md` for `loom-mcp` runtime, codegen, MCP, planner, and agent-as-tool guidance.
- Use `.agents/skills/loom-compatibility-release/SKILL.md` before releasing a Loom change that may affect loom-mcp, or when sequencing Loom and loom-mcp releases together.
- For any new MCP protocol feature or spec catch-up work, use `.agents/skills/new-mcp-feature-development/SKILL.md` as the default workflow. MCP feature work must start with a real client-vs-framework validation test and proceed red-green until fully green.
- Use `.agents/skills/loom-mcp-release/SKILL.md` when cutting, tagging, pushing, or verifying a `loom-mcp` release from finished code.
- Use `.agents/skills/mcp-tool-design/SKILL.md` when shaping MCP-facing tool contracts.

<!-- graphicle:start (added by graphicle setup; graphicle disconnect removes it) -->
## Graphicle

This repository is indexed by Graphicle: a code graph and memory of its code, documents, reviewed decisions and past agent sessions, with citations. Use its MCP tools (the `graphicle` server) before searching files by hand:

- `recall_project` with the question, for how something works, where it is defined, what calls what, or why it was built this way. Answer from the excerpts it returns and cite their sources.
- `query_graph` with the question to walk the code graph around it; `get_node`, `get_neighbors` and `shortest_path` for one symbol, its callers and callees, and how two symbols connect.
- `read_project_source` to read a cited source past its excerpt, and `repository_files` to list paths.
- `session_timeline` for what earlier agent sessions in this repository did.
- `propose_memory`, when the server offers it, to keep a decision or procedure, quoting its sources word for word; a person reviews it before it is used.

Without the tools, run `graphicle context "<question>"` in a terminal.
<!-- graphicle:end -->
