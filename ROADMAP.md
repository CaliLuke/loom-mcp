# Roadmap

Updated 2026-12-17. Track individual defects in
[open GitHub issues](https://github.com/CaliLuke/loom-mcp/issues?q=is%3Aissue+is%3Aopen).

## Ready for implementation

### Durable cross-workflow continuations

Allow a workflow to finish successfully while waiting for clarification,
confirmation, typed input, answers to questions or external tool results.
Resume the pending request in a new workflow on the current worker release.

- Persist an immutable, versioned suspension in application-owned storage.
  Bind it to the session, predecessor run, turn, pending request, model tool
  call, runtime execution and required tools.
- Add `Continue` and `StartContinuation`. Atomically claim the suspension
  for one successor run and reject duplicate responses.
- Restore the transcript and outstanding bounded-result chains. Revalidate
  payloads, results, terminal policies and tool registrations before
  scheduling work.

Test version and identity mismatches, duplicate claims and revalidation
failures. Cover every wait type in the generated agent fixture. Verify with
a real Temporal worker replacement that the original workflow closes before
the next release resumes the request.

### A2A protocol interoperability

Implement the [A2A V1 design](docs/wips/a2a_interoperability_design.md).

- Add runtime support for durable admission, acknowledged clarification and
  cancellation evidence.
- Expose selected agents through Agent Cards and a separate A2A handler.
  Keep runtime correlation identifiers server-side by default.
- Allow callers to use remote agents through explicit task tools.
- Verify interoperability with an independent client and server.

## Waiting on upstream support

### MCP task notifications

Add `notifications/tasks` for subscribed clients once the Go SDK can handle
task IDs on `subscriptions/listen` and send notifications to those streams.
Track [Go SDK issue #1559](https://github.com/modelcontextprotocol/go-sdk/issues/1559).

## Decisions needed before implementation

### MCP OAuth transport

Choose who can enforce scopes for individual operations and write the HTTP
response. The options are an SDK transport hook or outer middleware that
parses and restores the request body before SDK dispatch.

- If approved, add tool-level `RequireScope(...)`. Return a 403
  `insufficient_scope` challenge with the minimum scopes and protected
  resource metadata URL.
- Preserve 401 discovery for missing and invalid tokens. Replace the split
  middleware only if the new handler can emit `error="invalid_token"` for
  invalid credentials.
- Test missing tokens, insufficient and sufficient scopes, and discovery
  with a real client against the bundled specification.
- Consider OIDC issuer discovery only when a client requires it. Prefer
  advertising the issuer over proxying its discovery document.

### Persistent session state

Choose which state scopes to support across sessions, users, applications
and individual runs. Define a store separate from memory and transcripts,
replace `noopAgentState` when configured, and record mutations for replay.
Add MongoDB persistence once the contract is stable.

### Durable long-term memory

Identify a deployment's storage and retrieval needs before adding a
PostgreSQL-backed `memory.Service`. Consider MongoDB or a retrieval provider
only for a concrete deployment. Decide whether the runtime or an application
callback should trigger automatic ingestion.

### Artifact scoping and versioning

Confirm a need for cross-session files or versioned assets before adding
named versions and user or session scopes. Preserve run-scoped artifacts.

### Live bidirectional multimodal sessions

Identify a voice or video use case before designing a live-session interface
with binary media transport and interruption support.

### Agent configuration and generic runners

Decide whether a workflow needs YAML agent configuration or generic web and
API runners. If so, compile the inputs into existing design and runtime
contracts.

### Resources and prompts for tool-only MCP clients

Confirm which capabilities a tool-only client needs before adding opt-in
tools. Reuse native handlers, authorization and visibility rules.

- For resources, expose `list_resources` and `read_resource` with URI-template
  matching and safe binary encoding.
- For prompts, expose `list_prompts` and `get_prompt` with native arguments and
  structured messages.

### MCP tasks for resources and prompts

Decide whether to extend task support to resource reads or prompt requests.

### MCP client configuration export

Choose whether the Loom CLI or `loom-mcp` codegen should export `mcpServers`
JSON for stdio servers. Include the command, arguments and environment,
using absolute executable paths where required. Write to stdout or an
explicit output file. Keep client-specific configuration merging separate.
