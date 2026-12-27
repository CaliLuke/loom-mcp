# loom-mcp DSL Reference

This document explains how to author agents, toolsets, and runtime policies with the DSL used in
this repository. The repo is now named `loom-mcp`, but the current Go import path for the DSL is
still `github.com/CaliLuke/loom-mcp/v2/dsl`.
Use it alongside `docs/overview.md` and `docs/runtime.md` for the broader architecture and runtime
details.

## Overview

- **Import path:** `"github.com/CaliLuke/loom-mcp/v2/dsl"` (typically dot-imported alongside the core Loom DSL).
- **Entry point:** Declare agents inside a regular `Service` definition. The DSL augments the design
  tree and is processed during `loom gen`.
- **Outcome:** `loom gen` produces agent packages (`gen/<service>/agents/<agent>`), tool
  codecs/specs, activity handlers, and registration helpers. A contextual `AGENTS_QUICKSTART.md` is
  written at the module root unless disabled via `DisableAgentDocs()`.

The DSL is evaluated by the shared design `eval` engine, so the same rules apply as with the
standard service/transport DSL: expressions must be invoked in the proper context, and attribute
definitions reuse the same type system (`Attribute`, `Field`, validations, examples, etc.).

Context errors name the exact loom-mcp DSL function that was misplaced, for
example `invalid use of Expose in toolset "internal"`. Method- or service-level
MCP declarations distinguish a missing `MCP(...)` declaration from a general
nesting error, for example `Tool requires service "assistant" to declare MCP`.

## Quickstart

```go
package design

import (
 . "github.com/CaliLuke/loom/dsl"
 . "github.com/CaliLuke/loom-mcp/v2/dsl"
)

var DocsToolset = Toolset("docs.search", func() {
 Tool("search", "Search indexed documentation", func() {
  Args(func() {
   Attribute("query", String, "Search phrase")
   Attribute("limit", Int, "Max results", func() { Default(5) })
   Required("query")
  })
  Return(func() {
   Attribute("documents", ArrayOf(String), "Matched snippets")
   Required("documents")
  })
  Tags("docs", "search")
 })
})

var _ = Service("assistant", func() {
 Description("External MCP provider")
})

var AssistantSuite = Toolset(FromMCP("assistant", "assistant-mcp"), func() {
 Tool("lookup", "Look up a document", func() {
  Args(String)
  Return(String)
 })
})

var _ = Service("orchestrator", func() {
 Description("Human front door for the knowledge agent.")

 Agent("chat", "Conversational runner", func() {
  Use(DocsToolset)
  Use(AssistantSuite)
  Export("chat.tools", func() {
   Tool("summarize_status", "Produce operator-ready summaries", func() {
    Args(func() {
     Attribute("prompt", String, "User instructions")
     Required("prompt")
    })
    Return(func() {
     Attribute("summary", String, "Assistant response")
     Required("summary")
    })
    Tags("chat")
   })
  })
  RunPolicy(func() {
   DefaultCaps(
    MaxToolCalls(8),
    MaxRecoveryTurns(3),
   )
   TimeBudget("2m")
   OnMissingFields("await_clarification")
  })
 })
})
```

Running `loom gen example.com/assistant/design` produces:

- `gen/orchestrator/agents/chat`: workflow + planner activities + agent registry.
- `gen/orchestrator/agents/chat/specs`: payload/result structs, JSON codecs, typed tool descriptors, tool schemas.
- `gen/orchestrator/agents/chat/agenttools`: helpers that expose exported tools to other agents.
- MCP registration helpers when an MCP toolset is referenced via `Use`.

Each per-toolset specs package defines typed tool identifiers (`tools.Ident`) and uses those
constants inside the exported `Specs` slice:

```go
const (
    Search tools.Ident = "orchestrator.search.search"
)

var Specs = []tools.ToolSpec{
    { Name: Search, /* ... */ },
}
```

Use these constants anywhere you need to reference tools.

Each specs package with typed codecs also emits one `tools.TypedTool[P, R]`
descriptor per tool in `codecs.go`, immediately after the typed codec block.
For example, a primitive echo tool exposes
`EchoTool = tools.TypedTool[*EchoPayload, EchoResult]{Name: Echo, Payload: EchoPayloadCodec, Result: EchoResultCodec}`.
Type arguments match the generated codecs exactly, including pointer and value
semantics. An empty result has a concrete `struct{}` type and codec. Generation
fails if either typed codec is missing.

Descriptor names use `<Const>Tool`, with a scope suffix on collision. They are
reserved after all tool constants, types, and derived `Spec<Const>`,
`Inject<Const>`, `Decode<Const>`, and `With<Const>` names so existing names stay stable.
Exported-agent and used-toolset helpers re-export these descriptors using the
resolved specs names. There is no generated `Typed()` list.

Both descriptors and identifier constants satisfy `tools.Named` via `Ident()`.
Registry toolsets use untyped codecs and expose `tools.Ident` for Named-only
use; registry specs do not emit typed descriptors.

### Agent‑as‑Tool Composition (Child Workflows)

When agent A "uses" a toolset exported by agent B, the framework wires composition automatically:

- The exporter (agent B) package includes a generated `agenttools` package with typed tool IDs and
  `NewRegistration(rt, systemPrompt, ...runtime.AgentToolOption)` helpers.
- The consumer registers the returned `runtime.ToolsetRegistration` with its runtime. The consumer
  does not need the exporter’s planner locally; it only needs routing metadata.
- At runtime, invoking an exported tool starts the exporter agent as a **child workflow** using the
  generated route metadata. The parent emits `ChildRunLinked` and the returned `ToolResult`
  includes a `RunLink` handle to the child run.

Each run has its own event stream. Stream profiles select which event kinds are emitted to
different audiences and link child runs via run handles rather than flattening run identity.

---

## Prompt Management in v1

Loom MCP v1 supports two prompt concepts with an explicit bridge for simple shared declarations:

- **MCP protocol prompts** are prompts your server publishes to MCP clients. Clients can discover
  them with `prompts/list` and fetch them with `prompts/get`. Declare these in the DSL with
  `StaticPrompt(...)` and `DynamicPrompt(...)`.
- **Runtime-managed prompts** are internal prompt templates Loom uses while running planners,
  agents, and prompt override flows. Register baseline prompt specs through the runtime registry, or
  declare `RuntimePrompt(...)` on a single-message `StaticPrompt(...)` to generate a registrar from
  the same design-owned prompt declaration.

`StaticPrompt(...)` can appear before or after `MCP(...)` in the same service. The service must
declare `MCP(...)`.

The runtime-managed prompt layer works like this:

- Register baseline prompt specs via `Runtime.PromptRegistry.Register(prompt.PromptSpec{...})`.
- For single-message MCP static prompts, call the generated
  `RegisterRuntimePrompts(rt.PromptRegistry)` helper to register the matching baseline specs.
- Configure scoped overrides with `runtime.WithPromptStore(...)` (for example, Mongo prompt store).
- Render prompts in planners using `PlannerContext.RenderPrompt(...)`.
- For agent-as-tool registrations, consumer-side prompt rendering is optional. If you need the
  consumer to render a payload-only user message, you may map tool IDs to prompt IDs with
  `runtime.WithPromptSpec(...)` (or provide templates/text). When no consumer-side content is
  configured, the runtime uses the canonical JSON tool payload bytes as the nested user message,
  and provider planners can render their own prompts with injected server-side context.

This separation keeps MCP prompt exposure explicit in the service DSL while prompt rollout and
overrides remain operational at the runtime/store layer.

---

## Function Reference

### Agent Functions

| Function                          | Context                     | Purpose                                                         |
| --------------------------------- | --------------------------- | --------------------------------------------------------------- |
| `Agent(name, description, dsl)`   | Inside `Service`            | Declares an LLM agent with tool usage/exports and run policy    |
| `Use(value, dsl?)`                | Inside `Agent`              | Declares toolset consumption (referencing or inline definition) |
| `Export(value, dsl?)`             | Inside `Agent` or `Service` | Declares toolsets exposed to other agents                       |
| `Workflow(dsl)`                   | Inside `Agent`              | Defines a generated deterministic workflow planner              |
| `Step(name, tool, payloadJSON)`    | Inside `Workflow`           | Adds one deterministic tool-call step or graph node             |
| `Parallel(dsl)`                   | Inside `Workflow`           | Declares concurrently ready step nodes                          |
| `Join(name, deps...)`             | Inside `Workflow`           | Declares a graph dependency barrier                             |
| `RequestInput(name, title, schemaJSON)` | Inside `Workflow`     | Declares a schema-typed human input graph node                  |
| `Loop(name, tool, payload, opts...)` | Inside `Workflow`         | Declares a bounded repeated tool node                           |
| `MaxIterations(n)`                | Argument to `Loop`          | Caps loop iterations                                            |
| `UntilJSONPath(step, path, equals)` | Argument to `Loop`        | Stops loop when a result JSONPath equals a value                |
| `Branch(name, fromStep, opts...)` | Inside `Workflow`           | Declares deterministic branch selection                         |
| `Case(path, equals, target)`      | Argument to `Branch`        | Routes to target node when JSONPath equals a value              |
| `BranchDefault(target)`           | Argument to `Branch`        | Routes to target node when no case matches                      |
| `FinalMessage(message)`           | Inside `Workflow`           | Sets the assistant message after workflow completion            |
| `AgentToolset(svc, agent, ts)`    | Top-level or inside `Use`   | References a toolset exported by another agent                  |
| `UseAgentToolset(svc, agent, ts)` | Inside `Agent`              | Combines `AgentToolset` with `Use`                              |
| `DisableAgentDocs()`              | Inside `API`                | Disables `AGENTS_QUICKSTART.md` generation                      |
| `Passthrough(tool, target...)`    | Inside exported `Tool`      | Forwards tool execution to a bound service method               |

### Toolset Functions

| Function                          | Context                    | Purpose                                     |
| --------------------------------- | -------------------------- | ------------------------------------------- |
| `Toolset(args...)`                | Top-level                  | Defines a provider-owned toolset            |
| `FromMCP(service, toolset)`       | Argument to `Toolset`      | Configures an in-design or schema-declared external MCP provider |
| `FromRegistry(registry, toolset)` | Argument to `Toolset`      | Configures registry as toolset provider     |
| `FromSkills(roots..., opts...)`    | Argument to `Toolset`      | Exposes skill files as model-facing tools   |
| `SkillPreload(mode)`              | Argument to `FromSkills`   | Configures skill instruction preload mode   |
| `SkillReload(mode)`               | Argument to `FromSkills`   | Configures skill file reload mode           |
| `Tags(values...)`                 | Inside `Toolset` or `Tool` | Attaches metadata labels for categorization |

`FromMCP` resolves the named service and MCP server from the current design. If
the service exists but the server does not, the toolset must declare at least one
inline `Tool` schema for an external MCP endpoint. Otherwise design validation
fails instead of generating an empty toolset.

### Tool Functions

| Function                                      | Context                                | Purpose                                                                                              |
| --------------------------------------------- | -------------------------------------- | ---------------------------------------------------------------------------------------------------- |
| `Tool(name, description?, dsl?)`              | Inside `Toolset` or `Method`           | Declares a callable tool                                                                             |
| `Args(type)`                                  | Inside `Tool`                          | Defines input parameter schema                                                                       |
| `Return(type)`                                | Inside `Tool`                          | Defines output result schema                                                                         |
| `ServerData(kind, type, dsl?)`                | Inside `Tool`                          | Defines server-only data emitted alongside results (never sent to model providers)                   |
| `ServerDataDefault("on" \| "off")`            | Inside `Tool`                          | Default emission for optional server-data when `server_data` is omitted or `"auto"`                  |
| `BindTo(method)` or `BindTo(service, method)` | Inside `Tool`                          | Binds tool to a service method                                                                       |
| `Inject(fields...)`                           | Inside `Tool`                          | Marks fields as server-injected (hidden from LLM)                                                    |
| `CallHintTemplate(tmpl)`                      | Inside `Tool`                          | Go template for call display hint                                                                    |
| `ResultHintTemplate(tmpl)`                    | Inside `Tool`                          | Go template for result display hint                                                                  |
| `BoundedResult(dsl?)`                         | Inside `Tool`                          | Declares a runtime-owned bounded-result contract; optional sub-DSL can declare paging cursor fields  |
| `Cursor(name)`                                | Inside `BoundedResult(func() { ... })` | Declares which payload field carries the paging cursor (optional)                                    |
| `NextCursor(name)`                            | Inside `BoundedResult(func() { ... })` | Declares the projected result field name for the next-page cursor (optional)                         |
| `ResultReminder(text)`                        | Inside `Tool`                          | Static system reminder injected after tool result                                                    |
| `Confirmation(dsl)`                           | Inside `Tool`                          | Declares that tool execution must be explicitly approved out-of-band                                 |
| `KeepResultInContext()`                       | Inside `Tool`                          | Preserves the whole result during context clearing; cannot be combined with `Bookkeeping()`          |
| `Bookkeeping()`                               | Inside `Tool`                          | Excludes successful control-plane calls from the run-level domain-call budget                        |
| `TerminalRun()`                               | Inside `Tool`                          | Marks a bookkeeping tool that completes the run after successful execution                           |
| `Idempotent()`                                | Inside `Tool`                          | Emits transcript-scoped idempotency metadata for planners/orchestrators                              |
| `Expose(surfaces...)`                         | Inside toolset `Tool`                  | Declares design-time exposure permission; omitted means `AgentRuntime`                               |
| `MCPPlacement(service, mcpServer)`            | Inside toolset `Tool`                  | Places a method-backed toolset tool into an existing service MCP server when `MCPSurface` is exposed |

### Tool JSON values

Tool payloads and results represent `Any` as `loom.JSONValue` from
`github.com/CaliLuke/loom/pkg`. Arrays and maps preserve this raw JSON representation:
`ArrayOf(Any)` becomes `[]loom.JSONValue`, and `MapOf(String, Any)` becomes
`map[string]loom.JSONValue`. The generator supplies the required imports in
public tool types, private transport types, and collection codecs.

Arrays and maps of named objects are supported in both tool payloads and results.
Generated codecs convert these collections between public types and the private
transport package. Nested shared types keep their `struct:pkg:path` package location.

### Tool payload defaults (Feature)

Tool payload defaults follow the shared request-style semantics used by the generated transports:

- Codecs decode JSON into helper “decode‑body” structs with pointer fields to distinguish **missing**
  from **zero**.
- Codecs then transform helper → final payload using the generated transform helper, which injects
  default values deterministically.
- As a result, optional primitive fields with defaults are emitted as **value fields** (non‑pointers)
  in the final tool payload type.

See [`docs/tool_payload_defaults.md`](tool_payload_defaults.md) for the complete contract and the
generator invariants.

### Bounded results (returned / total / truncated / refinement_hint)

`BoundedResult` exists so tools can return a bounded view (caps, window clamping,
downsampling, pagination) while Loom MCP exposes a single canonical bounds contract.
The semantic tool result remains domain-specific; the runtime contract lives in
`planner.ToolResult.Bounds`.

Canonical model-visible fields:

- `returned` (**required**, Int)
- `truncated` (**required**, Boolean)
- `total` (optional, Int)
- `refinement_hint` (optional, String)
- `next_cursor` (optional, String) when declared via `NextCursor(...)`

Single source of truth:

- `BoundedResult(...)` records the contract in generated `tools.ToolSpec.Bounds`.
- Codegen projects the canonical bounded fields into the generated JSON result schema.
- Successful bounded tool executions must set `planner.ToolResult.Bounds`.
- The runtime projects those bounds back into encoded tool-result JSON, result-hint
  template data, hooks, and stream events.
- Runtime enforcement is strict across all ingress paths: if `truncated=true`,
  bounds must include either `next_cursor` or `refinement_hint`.

Tool-facing return types therefore must not duplicate canonical bounded fields just
so the model can see them. Validation rejects authored `Return(...)` shapes that
declare `returned`, `total`, `truncated`, `refinement_hint`, or the configured
`next_cursor` field. Keep authored result types semantic and domain-focused.

For method-backed `BindTo` tools, the bound service method result may still carry
the canonical bounded fields so the generated executor can build
`planner.ToolResult.Bounds`, but only `returned` and `truncated` may be required.
`total`, `refinement_hint`, and `next_cursor` remain optional parts of the bounds
contract.

### Pagination (cursor / next_cursor)

Tools that return potentially large datasets should support cursor-based pagination when practical.
Cursor-paged tools identify two canonical paging fields:

- **payload cursor field** (declared via `Cursor("field_name")`)
- **projected result next-cursor field** (declared via `NextCursor("field_name")`)

Contract:

- Treat cursors as **opaque**: do not parse, modify, or synthesize them.
- When paging, keep **all other arguments unchanged**; only set the payload cursor field.
- Paged tools should also be `BoundedResult(...)` tools and return the next cursor through
  `planner.ToolResult.Bounds.NextCursor`.

### Bookkeeping and terminal tools

`Bookkeeping()` marks a control-plane tool. Successful calls do not use the
run-level `MaxToolCalls` budget. They also do not reset the recovery budget.

The runtime retains each bookkeeping request and result in the durable
transcript. It does not return successful bookkeeping output to the planner.
A bookkeeping-only turn must also complete the run or enter an await state.

The per-turn tool-call limit counts bookkeeping calls. The runtime accepts or
rejects each provider tool-call batch as one unit. It never executes a partial
batch because the run budget is too small.

`TerminalRun()` marks a tool that completes the run after successful execution.
It also marks the tool as bookkeeping. A failed terminal call fails the run.

```go
Tool("record_completion", "Record the final result", func() {
    Args(CompletionPayload)
    Return(CompletionResult)
    TerminalRun()
})
```

### Tool Confirmation (Human-in-the-Loop)

Some tools represent **irreversible** or **operator-sensitive** actions (writes, deletes, commands).
Use `Confirmation` to declare that a tool must be approved out-of-band before execution.

At code generation time, Loom MCP records the confirmation policy in the generated `tools.ToolSpec`.
At runtime, the workflow emits a confirmation `AwaitConfirmation` request and only executes the tool
after an explicit approval is provided.

Example:

```go
Tool("dangerous_write", "Write a stateful change", func() {
    Args(DangerousWriteArgs)
    Return(DangerousWriteResult)
    Confirmation(func() {
        Title("Confirm change")
        PromptTemplate(`Approve write: set {{ .Key }} to {{ .Value }}`)
        DeniedResultTemplate(`{"summary":"Cancelled","key":"{{ .Key }}"}`)
    })
})
```

Notes:

- The runtime owns how confirmation is requested. The built-in confirmation protocol uses a dedicated
  `AwaitConfirmation` await and a `ProvideConfirmation` decision call. See `docs/runtime.md` for the
  expected payloads and flow.
- Confirmation templates (`PromptTemplate` and `DeniedResultTemplate`) are Go `text/template` strings
  executed with `missingkey=error`. In addition to the standard template functions (e.g. `printf`),
  Loom MCP provides:
  - `json v` → JSON encodes `v` (useful for optional pointer fields or embedding structured values).
  - `quote s` → returns a Go-escaped quoted string (like `fmt.Sprintf("%q", s)`).
- Design-time confirmation is the **common case** (“this tool always needs approval”), but runtimes
  can also require confirmation dynamically for additional tools via `runtime.WithToolConfirmation(...)`
  (see runtime docs).

### Idempotency metadata

`Idempotent()` adds the generated tag
`loom-mcp.idempotency=transcript`. It declares that, for the lifetime of one run
transcript, a successful result is a pure function of canonical arguments.
Custom planners or orchestration layers may use that metadata to suppress a
repeat call with identical arguments.

The built-in runtime does not currently cache or de-duplicate calls from this
tag. Do not rely on `Idempotent()` for exactly-once execution, cross-run
deduplication, or side-effect safety. Use it only when a custom execution layer
implements the corresponding transcript-local policy.

### Context Functions

| Function              | Context            | Purpose                                                                  |
| --------------------- | ------------------ | ------------------------------------------------------------------------ |
| `Context(dsl)`        | Inside `RunPolicy` | Enables threshold compaction for a planner agent                         |
| `TriggerAt(t)`        | Inside `Context`   | Sets an exact fraction, with `0 < t < 1` and at most four decimal places |
| `KeepRecentTokens(n)` | Inside `Context`   | Sets a positive token budget for the recent transcript                   |
| `Summarize(dsl)`      | Inside `Context`   | Configures summaries; requires `ContextModel` in generated agent config  |
| `Instructions(text)`  | Inside `Summarize` | Adds non-empty summary instructions                                      |
| `Prompt(text)`        | Inside `Summarize` | Replaces the summary template                                            |
| `Recall(enabled)`     | Inside `Context`   | `Recall(false)` disables recall advertising                              |
| `Disable()`           | Inside `Context`   | Disables generated qualified defaults                       |

```go
RunPolicy(func() {
    Context(func() {
        TriggerAt(0.85)
        KeepRecentTokens(8000)
        Summarize(func() {
            Instructions("Keep every order ID verbatim.")
        })
    })
})
```

Each declaration may appear only once in its parent. `Context` cannot be
combined with a deterministic `Workflow`. An agent with `Context`
cannot use tools whose names contain `recall_context`.

`Summarize` requires `Instructions`, `Prompt`, or both. Templates receive only
`.Previous`, `.Evicted`, `.Instructions`, and `.Budget`; they must reference
`.Evicted` and, when instructions are declared, `.Instructions`. Design
validation parses and executes the template with the summary prompt's function
map (no custom functions) and missing keys treated as errors. The probe uses
`Previous = "previous"`, `Evicted = "evicted"`, `Instructions = "instructions"`,
and `Budget = 100`. Only executed branches are checked: `if .Previous` takes
its true branch, so errors or required references in its else branch are not
checked. Test custom templates with empty and nonempty previous summaries and
representative runtime values. The runtime registers the prompt as
`<agent>.context.summary`.

Every planner agent has optional `ContextModel *runtime.ContextModel` in its
generated config. It is required by `Config.Validate` only when `Summarize` is
declared. Its ID must name a registered model when the runtime is sealed.

Omitted settings preserve runtime defaults. `Disable()` can be combined with
`Recall(false)`, but not `TriggerAt`, `KeepRecentTokens`, or `Summarize`.
`Disable()` emits `ContextDefault{Disabled: true}`; explicit runtime compaction
options remain authoritative.

`KeepResultInContext()` marks the generated tool spec. At agent registration,
flagged specs join `ContextCompaction.KeepResultTools` in the stamped keep set.
This prevents clearing that result, not later whole-unit eviction. Toolsets
registered after the agent do not change its keep set.

### Policy Functions

| Function                           | Context                   | Purpose                                                                      |
| ---------------------------------- | ------------------------- | ---------------------------------------------------------------------------- |
| `RunPolicy(dsl)`                   | Inside `Agent`            | Configures runtime execution constraints                                     |
| `DefaultCaps(opts...)`             | Inside `RunPolicy`        | Sets resource limits using option functions                                  |
| `MaxModelCalls(n)`                 | Argument to `DefaultCaps` | Maximum logical model invocation reservations per run; positive only          |
| `MaxToolCalls(n)`                  | Argument to `DefaultCaps` | Maximum total tool invocations                                               |
| `MaxRecoveryTurns(n)` | Argument to `DefaultCaps` | Maximum replacement planner activities after rejected output                 |
| `TimeBudget(duration)`             | Inside `RunPolicy`        | Maximum active execution time; clarification, confirmation, typed-input, and external-tool waits pause the budget |
| `InterruptsAllowed(bool)`          | Inside `RunPolicy`        | Enables user interruption handling                                           |
| `OnMissingFields(action)`          | Inside `RunPolicy`        | Validation behavior: `""`, `"finalize"`, `"await_clarification"`, `"resume"` |
| `Interceptors(ids...)`             | Inside `RunPolicy`        | Declares application-owned runtime interceptor IDs                           |
| `RetryAndReflect(opts...)`         | Inside `RunPolicy`        | Converts tool errors into planner retry hints                                |
| `MaxRetries(n)`                    | Argument to `RetryAndReflect` | Per-run/tool reflected retry budget                                      |
| `ErrorIfRetryExceeded(bool)`       | Argument to `RetryAndReflect` | Return the original tool error after retry budget exhaustion              |
| `PreloadMemory(opts...)`           | Inside `RunPolicy`        | Injects bounded memory snippets into planner input                           |
| `MemoryScopeCurrentRun()`          | Argument to `PreloadMemory` | Reads snippets from the current run memory snapshot                        |
| `MemoryScopeIndexed()`             | Argument to `PreloadMemory` | Reads snippets through the configured runtime memory searcher               |
| `MemoryMaxResults(n)`              | Argument to memory helpers | Caps memory tool or preload result count                                     |

`MaxRecoveryTurns` defaults to 3 when the design does not set a positive
value. One turn replaces one rejected model or recoverable tool output.
Successful registered domain work resets the allowance.

Recovery stores bounded framework guidance and response evidence. It does not
store rejected model output or submitted tool arguments. Final-answer recovery
disables tools for the replacement turn.

### Timing Functions

| Function           | Context                        | Purpose                                |
| ------------------ | ------------------------------ | -------------------------------------- |
| `Timing(dsl)`      | Inside `RunPolicy`             | Groups timing configuration            |
| `Budget(duration)` | Inside `RunPolicy` or `Timing` | Alias for `TimeBudget`; caps active work and pauses during external waits |
| `Plan(duration)`   | Inside `RunPolicy` or `Timing` | Timeout for Plan and Resume activities |
| `Tools(duration)`  | Inside `RunPolicy` or `Timing` | Default timeout for tool activities    |

### Cache Functions

| Function        | Context            | Purpose                                       |
| --------------- | ------------------ | --------------------------------------------- |
| `Cache(dsl)`    | Inside `RunPolicy` | Configures prompt caching hints               |
| `AfterSystem()` | Inside `Cache`     | Place cache checkpoint after system messages  |
| `AfterTools()`  | Inside `Cache`     | Place cache checkpoint after tool definitions |

### MCP Functions

| Function                                      | Context                                      | Purpose                                                                                                                           |
| --------------------------------------------- | -------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------- |
| `MCP(name, version, opts...)`                 | Inside `Service`                             | Enables MCP protocol for the service                                                                                              |
| `WebsiteURL(url)`                             | Option for `MCP`                             | Sets implementation website metadata for `initialize.serverInfo`                                                                  |
| `ServerIcons(icons...)`                       | Option for `MCP`                             | Sets implementation icons for `initialize.serverInfo`                                                                             |
| `SkillDirectory(root)`                        | Option for `MCP`, or inside `Service`        | Serves child skill directories through the MCP Skills extension. Each `SKILL.md` uses the Agent Skills format and its `name` equals the directory name |
| `Tool(name, description)`                     | Inside `Method` (with MCP enabled)           | Marks method as MCP tool                                                                                                          |
| `ToolIcons(icons...)`                         | Option for method-level `Tool`               | Sets tool icons for `tools/list`                                                                                                  |
| `ToolTask(opts...)`                           | Option for method-level `Tool`               | Lets opted-in clients run the tool as an MCP Tasks extension task; see [Tasks extension](mcp_sdk_server.md#tasks-extension)      |
| `TaskRequired()`                              | Option for `ToolTask`                        | Rejects clients that did not declare the tasks extension with `-32021` instead of running synchronously                          |
| `Resource(name, uri, mime, opts...)`          | Inside `Method`                              | Marks method as MCP resource provider                                                                                             |
| `ResourceIcons(icons...)`                     | Option for `Resource` or `WatchableResource` | Sets resource icons for `resources/list`                                                                                          |
| `WatchableResource(name, uri, mime, opts...)` | Inside `Method`                              | MCP resource with subscription support                                                                                            |
| `StaticPrompt(name, desc, msgs..., opts...)`  | Inside `Service` (with MCP)                  | Defines static MCP prompt template                                                                                                |
| `PromptIcons(icons...)`                       | Option for `StaticPrompt`                    | Sets prompt icons for `prompts/list`                                                                                              |
| `RuntimePrompt(agentID, role, opts...)`       | Option for single-message `StaticPrompt`     | Also emits a runtime `prompt.PromptSpec` registration helper from the same prompt declaration                                      |
| `RuntimePromptVersion(version)`               | Option for `RuntimePrompt`                   | Sets the baseline runtime prompt version; omitted versions are derived by the runtime registry                                     |
| `DynamicPrompt(name, description, opts...)`   | Inside `Method` (with MCP enabled)           | Marks method as dynamic prompt generator                                                                                          |
| `DynamicPromptIcons(icons...)`                | Option for `DynamicPrompt`                   | Sets dynamic prompt icons for `prompts/list`                                                                                      |
| `Icon(src, opts...)`                          | MCP metadata helper                          | Declares one icon entry                                                                                                           |
| `IconMIMEType`, `IconSizes`, `IconTheme`      | Options for `Icon`                           | Configure MIME type, sizes, and light/dark theme                                                                                  |
| `OAuth(opts...)`                              | Option for `MCP`                             | Declares the service is an OAuth 2.0 protected resource; drives RFC 9728 PRM emission and the RFC 6750 WWW-Authenticate challenge |
| `AuthorizationServer(url)`                    | Option for `OAuth`                           | Advertises one HTTPS OAuth 2.0 issuer URL without a query or fragment; blank, relative, HTTP, query-bearing, and fragment-bearing URLs fail design validation |
| `OAuthScope(name, description)`               | Option for `OAuth`                           | Documents one scope the resource defines (emitted in `scopes_supported` and in challenge `scope`)                                 |
| `ResourceIdentifier(url)`                     | Option for `OAuth`                           | Pins the canonical audience URI emitted as `resource` in PRM; enables the generated `EnforceAudience` verifier wrapper            |
| `BearerMethodsSupported(methods...)`          | Option for `OAuth`                           | Bearer token transport methods; defaults to `["header"]`                                                                          |
| `ResourceDocumentationURL(url)`               | Option for `OAuth`                           | Surfaces as `resource_documentation` in PRM                                                                                       |
| `TrustProxyHeaders()`                         | Option for `OAuth`                           | Opts into consuming `X-Forwarded-*` / `Forwarded` headers; default is to ignore them for safety                                   |

SDK-backed generated MCP servers expose `completion/complete` when prompts are
defined. Completion currently returns deterministic suggestions for dynamic
prompt arguments with enum-backed payload fields.

SDK-backed generated MCP servers also expose the active MCP client elicitation
channel to tool, resource, and prompt implementations through
`runtime/mcp.Elicit(ctx, req)`. Use it from service code when a workflow needs
form-mode user input during an MCP call. The generated handler returns an
official MCP `InputRequiredResult` containing `elicitation/create`, then
re-enters the implementation with the client's `inputResponses`. Code before
the runtime call can therefore execute again and must be retry-safe. Sequential
elicitations use one round trip each; the SDK also supports them for legacy
`2025-11-25` clients through its compatibility middleware. Carried
`requestState` is AES-GCM protected, bound to the original logical request, and
portable across processes that share the generated SDK server's stable 32-byte
`RequestStateKey`. Its elicitation responses remain client assertions and are
not authorization evidence.

#### OAuth 2.0 protected-resource configuration

```go
MCP("assistant-mcp", "1.0.0",
    OAuth(
        AuthorizationServer("https://auth.example.com"),
        OAuthScope("read", "Read tool results"),
        OAuthScope("write", "Mutating tool invocations"),
        ResourceIdentifier("https://api.example.com/mcp"),
        ResourceDocumentationURL("https://docs.example.com/mcp-auth"),
    ),
)
```

The `OAuth(...)` block makes the generated server advertise OAuth 2.0
discovery per RFC 9728 and emit spec-compliant `WWW-Authenticate` challenges
per RFC 6750. Declaring it triggers generation of:

`OAuthScope(...)` is advertised metadata, not authorization enforcement. The
application's token verifier or authorization middleware must validate that a
token carries the scopes required by the requested tool/resource operation.

- `HandleProtectedResourceMetadata` — serves `/.well-known/oauth-protected-resource`
  and the path-suffixed form per RFC 9728 §3.1. Returns **400 Bad Request** on
  malformed forwarded headers rather than emitting a document with an
  attacker-influenced `resource` field.
- `OAuthChallengeHeader(r, mountPath)` — formats the `Bearer` challenge.
- `OAuthInvalidTokenChallengeHeader(r, mountPath, errorDescription)` — formats
  an RFC 6750 §3.1 `invalid_token` challenge when application auth middleware
  can identify that failure class.
- `OAuthMetadataPath(mountPath)` — returns the well-known URL to route to
  `HandleProtectedResourceMetadata`.
- `ExpectedResourceIdentifier()` — returns the pinned identifier or empty
  string.

When `ResourceIdentifier(...)` is declared, two more helpers are generated:

- `EnforceAudience(base mcpauth.TokenVerifier) mcpauth.TokenVerifier` — wraps
  the consumer's verifier so tokens whose `aud` claim does not match the
  pinned identifier are rejected with `ErrAudienceMismatch`. The claim is
  read from `TokenInfo.Extra["aud"]` and accepted as `string`, `[]string`,
  or `[]any` (matching how JSON decoding represents a JWT `aud` array).
  Missing or wrong-typed claims fail closed.
- `ErrAudienceMismatch` — wraps `mcpauth.ErrInvalidToken` so
  `mcpauth.RequireBearerToken` rejects the request. The current
  `mcpruntime.WithOAuthChallenge` middleware is error-agnostic: it adds the
  standard Bearer challenge but does not add `error="invalid_token"`
  automatically. Emit `OAuthInvalidTokenChallengeHeader` from error-aware auth
  middleware when that distinction is required.

#### Forwarded-header trust posture

By default, loom-mcp **does not trust** `X-Forwarded-Proto`,
`X-Forwarded-Host`, or RFC 7239 `Forwarded` headers. The generated server
derives the canonical resource URL and the challenge origin from
`r.Host` + `r.TLS` only. This is the safe posture for any server reachable
directly by clients: without it, an attacker with direct network access
could set forwarded headers to control the `resource` field the PRM
document advertises.

Enable `TrustProxyHeaders()` **only** when every request reaches the server
through a reverse proxy the operator fully controls and that strips these
headers from direct-client requests. When enabled, malformed forwarded
headers are rejected strictly (400 on PRM, lenient fallback on challenge).

For most deployments, pinning `ResourceIdentifier(...)` is preferred over
relying on forwarded-header derivation: a declared identifier bypasses the
derivation entirely and is the spec's recommended posture.

#### Mounting the OAuth-protected server

```go
import (
    mcpassistant "example.com/assistant/gen/mcp_assistant"
    mcpruntime "github.com/CaliLuke/loom-mcp/v2/runtime/mcp"
    mcpauth "github.com/modelcontextprotocol/go-sdk/auth"
)

// Consumer-provided verifier: validates the JWT, populates TokenInfo.
// EnforceAudience wraps it so audience mismatch fails closed.
verifier := mcpassistant.EnforceAudience(consumerVerifier)

protected := mcpruntime.WithOAuthChallenge(
    mcpauth.RequireBearerToken(verifier, nil)(sdkServer.Handler),
    "/rpc",
    mcpassistant.OAuthChallengeHeader,
)

mux := http.NewServeMux()
mux.Handle("/rpc", protected)
mux.HandleFunc(mcpassistant.OAuthMetadataPath("/rpc"), mcpassistant.HandleProtectedResourceMetadata)
mux.HandleFunc(mcpassistant.OAuthMetadataPath(""), mcpassistant.HandleProtectedResourceMetadata)
```

### Registry Functions

| Function                     | Context                                | Purpose                                        |
| ---------------------------- | -------------------------------------- | ---------------------------------------------- |
| `Registry(name, dsl?)`       | Top-level                              | Declares a remote registry source              |
| `URL(url)`                   | Inside `Registry`                      | Sets the registry endpoint URL (required)      |
| `APIVersion(version)`        | Inside `Registry`                      | Sets registry API version (default: "v1")      |
| `Security(scheme)`           | Inside `Registry`                      | References a declared security scheme for auth |
| `Timeout(duration)`          | Inside `Registry`                      | Sets HTTP request timeout                      |
| `Retry(maxRetries, backoff)` | Inside `Registry`                      | Configures retry policy                        |
| `SyncInterval(duration)`     | Inside `Registry`                      | Sets catalog refresh interval                  |
| `CacheTTL(duration)`         | Inside `Registry`                      | Sets local cache duration                      |
| `Federation(dsl)`            | Inside `Registry`                      | Configures external registry imports           |
| `Include(patterns...)`       | Inside `Federation`                    | Glob patterns for namespaces to import         |
| `Exclude(patterns...)`       | Inside `Federation`                    | Glob patterns for namespaces to skip           |
| `PublishTo(registry)`        | Inside `Toolset` (in `Export`)         | Deprecated; reports unsupported publication    |
| `Version(version)`           | Inside `Toolset` (with `FromRegistry`) | Pins toolset version                           |

---

## Agent, Use, and Export

### Agent

`Agent` declares an LLM-powered agent within a service. Each agent becomes a runtime
registration with:

- A workflow definition and Temporal activity handlers
- PlanStart/PlanResume activities with DSL-derived retry/timeout options
- A `Register<Agent>` helper that registers workflows, activities, and toolsets

```go
Service("orchestrator", func() {
    Agent("chat", "Conversational assistant for operations", func() {
        Use(CommonTools)           // Consume toolsets
        Export("assistant", func() { // Export toolsets for other agents
            Tool("summarize", "Summarize conversation", func() { ... })
        })
        RunPolicy(func() { ... })  // Configure execution constraints
    })
})
```

### Use

`Use` declares that the current agent consumes a toolset. The value can be:

- A `*ToolsetExpr` returned by `Toolset` or `FromMCP` (provider-owned)
- A string name for an inline, agent-local toolset definition

An optional DSL function can:

- Subset tools from a referenced provider toolset by name
- Define ad-hoc tools local to this agent

After origin tools are materialized, every tool name in the consumed toolset
must be unique. An overlay may add distinctly named tools, but it cannot
redefine an inherited tool name; select that origin tool by name instead.

```go
// Reference existing toolset
Use(CommonTools)

// Reference and subset
Use(CommonTools, func() {
    Tool("notify")  // Only consume the notify tool
})

// Inline definition
Use("adhoc", func() {
    Tool("custom_tool", "Agent-specific tool", func() {
        Args(func() { Attribute("input", String) })
        Return(func() { Attribute("output", String) })
    })
})
```

### Export

`Export` declares that the agent or service exports a toolset for other agents to consume.
Exported tools enable agent-as-tool composition where one agent can invoke another as a tool.

```go
Agent("specialist", "Domain expert", func() {
    Export("analysis", func() {
        Tool("deep_analyze", "Perform deep analysis", func() {
            Args(AnalysisRequest)
            Return(AnalysisResult)
        })
    })
})

// Consumer agent uses the exported toolset
Agent("orchestrator", "Main coordinator", func() {
    Use(AgentToolset("service", "specialist", "analysis"))
})
```

Cross-agent references resolve after the whole design is evaluated, so service
declaration order never affects `Use(AgentToolset(...))` or `Use(handle)`
references — including references to `Export(handle)` clones of shared
toolsets. Cross-agent toolset references must be acyclic; a cycle of
`AgentToolset` references fails design evaluation with a DSL error.

### Passthrough

`Passthrough` defines deterministic forwarding for an exported tool to a service method.
Use it when an exported tool should directly invoke an existing service method without custom
executor logic.

```go
Export("logging-tools", func() {
    Tool("log_message", "Log a message", func() {
        Args(func() { Attribute("message", String) })
        Return(func() { Attribute("logged", Boolean) })
        Passthrough("log_message", "LoggingService", "LogMessage")
    })
})
```

---

## Toolset

### Basic Toolset Definition

`Toolset` declares a provider-owned group of related tools. When declared at top level, the
toolset becomes globally reusable; agents reference it via `Use` and services can expose it
via `Export`.

```go
var CommonTools = Toolset("common", func() {
    Description("Shared utility tools")
    Tags("utility", "common")
    Tool("notify", "Send notification", func() {
        Args(func() {
            Attribute("message", String, "Message to send")
            Attribute("channel", String, "Notification channel")
            Required("message")
        })
        Return(func() {
            Attribute("sent", Boolean, "Whether notification was sent")
        })
    })
})
```

### MCP-Backed Toolsets

`FromMCP` configures a toolset to be backed by an MCP server. Two patterns are supported:

#### Pattern 1: MCP server generated from the same design

When your MCP server is defined in the same design using the `MCP` DSL:

```go
Service("assistant", func() {
    MCP("assistant-mcp", "1.0.0")
    Method("search", func() {
        Payload(SearchParams)
        Result(SearchResults)
        Tool("search", "Search documents")  // Mark as MCP tool
    })
})

// Reference the MCP toolset
var AssistantSuite = Toolset(FromMCP("assistant", "assistant-mcp"))

Agent("chat", "Chat agent", func() {
    Use(AssistantSuite)
})
```

#### Pattern 2: External MCP server (inline schemas)

For external MCP servers, declare a service name and define the tool schemas inline. The service does not declare an MCP server.

```go
Service("remote", func() {
    Description("External MCP provider")
})

var RemoteSearch = Toolset("remote-search", FromMCP("remote", "search"), func() {
    Tool("web_search", "Search the web", func() {
        Args(func() { Attribute("query", String) })
        Return(func() { Attribute("results", ArrayOf(String)) })
    })
})

Agent("helper", "Helper agent", func() {
    Use(RemoteSearch)
})
```

At runtime, supply an `mcpruntime.Caller` for the toolset ID.

### Registry-Backed Toolsets

`FromRegistry` configures a toolset to be sourced from a remote registry:

```go
var CorpRegistry = Registry("corp", func() {
    URL("https://registry.corp.internal")
    Security(CorpAPIKey)
})

var DataTools = Toolset(FromRegistry(CorpRegistry, "data-tools"))

// With version pinning
var PinnedTools = Toolset(FromRegistry(CorpRegistry, "data-tools"), func() {
    Version("1.2.3")
})
```

Generated registry specs must be discovered before `RegisterUsedToolsets`.
Discovery may refresh the generated cache during startup; registration calls
`FreezeSpecs`, takes an immutable snapshot, and rejects later refreshes. Use the
race-safe generated `Specs()` accessor for startup inspection. Long-running
catalog synchronization through `runtime/registry.Manager` affects registry
discovery, but a running agent must be restarted and registered again to adopt
new generated tool schemas.

Generated `ValidatePayload` and `ValidateResult` use the shared JSON Schema
validator for registry-provided schemas. This includes `allOf`, array-valued
`type`, and schema-valued `additionalProperties`. Local references resolve
against the supplied document; external references fail closed. Validation
failures retain the generated `SchemaValidationErrors` type. To allow null,
use a JSON Schema `type` union that includes `null`.

### Skill-Backed Toolsets

`FromSkills` exposes local skill directories as model-facing tools. The generated agent package
registers a runtime skill toolset with `list_skills`, `load_skill`, and `load_skill_resource`
tools. This is distinct from MCP `SkillDirectory`: MCP skill directories serve skills to MCP
clients through the MCP Skills extension, while `FromSkills` makes those authoring assets callable
by the agent planner. Both read the same `SKILL.md` format.

```go
var LocalSkills = Toolset(FromSkills(
    ".agents/skills",
    "shared/skills",
    SkillPreload(SkillPreloadOnStart),
    SkillReload(SkillReloadPerCall),
))

Agent("assistant", "Skill-aware assistant", func() {
    Use(LocalSkills)
})
```

Each skill is a child directory with a `SKILL.md` in the
[Agent Skills format](https://agentskills.io/specification):

```markdown
---
name: code-review
description: Review code changes for correctness.
license: Apache-2.0
allowed-tools: shell git
metadata:
  owner: platform
---
# Code Review
```

Frontmatter is required. `name` must equal the directory name and use 1-64
lowercase letters, digits, and single hyphens. `description` is required and
has at most 1,024 characters. `compatibility` has at most 500 characters,
`metadata` maps strings to strings, and `allowed-tools` is a space-separated
string; `list_skills` returns it as a list. Other fields pass through unchanged.

`SkillPreload` and `SkillReload` apply to the whole toolset. Loom's earlier
per-skill `id`, `allowed_tools`, `preload`, and `reload` fields are rejected:
rename the directory to the skill name, write `allowed-tools`, and configure
preload and reload on `FromSkills`. Non-conforming frontmatter, duplicate names,
and skills with more than 512 files or 16 MiB fail discovery.

### Artifact-Backed Toolsets

`FromArtifacts` exposes persisted run artifacts as model-facing tools. The generated agent
package registers `list_artifacts` and `load_artifact` through the runtime; application code
must configure an artifact store with `runtime.WithArtifactStore(...)`.

```go
var Artifacts = Toolset("artifacts", FromArtifacts(
    MaxArtifactBytes(65536),
    MaxArtifacts(50),
))

Agent("assistant", "Artifact-aware assistant", func() {
    Use(Artifacts)
})
```

Tools return `artifact.Content` values on `planner.ToolResult.Artifacts`; the runtime stores
the bodies and carries only `artifact.Ref` values through planner outputs, hook events, API
envelopes, and memory. Activity-backed tool execution carries those refs across the
workflow boundary, so generated service-backed tools and inline/runtime-backed tools expose
the same artifact references in run outputs and events.

### Memory-Backed Toolsets

`FromMemory` exposes bounded memory lookup as model-facing tools. With no source
option it preserves the existing transcript behavior and exposes
`load_memory` for current-run and indexed event lookup. Explicit source options
replace that default:

- `MemoryTranscript()` exposes current-run transcript events.
- `MemoryIndexedTranscript()` exposes indexed transcript events.
- `MemoryLongTerm()` exposes long-term entries through `search_memory`.

The generated agent package registers the toolset through the runtime;
application code should configure `runtime.WithMemoryStore(...)` for
current-run lookup, `runtime.WithMemorySearcher(...)` for indexed lookup, and
`runtime.WithMemoryService(...)` plus `runtime.WithMemoryScopeResolver(...)`
for long-term memory.

```go
var Memory = Toolset("memory", FromMemory(MemoryMaxResults(20)))
var PersonalMemory = Toolset("personal_memory", FromMemory(MemoryLongTerm(), MemoryVisibilityUser(), MemoryMaxResults(20)))

Agent("assistant", "Memory-aware assistant", func() {
    Use(Memory)
    Use(PersonalMemory)
    RunPolicy(func() {
        PreloadMemory(MemoryScopeCurrentRun(), MemoryMaxResults(5))
        PreloadLongTermMemory(MemoryVisibilityUser(), MemoryMaxResults(5))
    })
})
```

`memory.load_memory` accepts `scope`, `event_types`, `labels`, and `limit`, and returns
`events`, `truncated`, and `scope`. `scope:"current_run"` can fall back to the configured
memory store. `scope:"indexed"` requires `runtime.WithMemorySearcher(...)`; otherwise the
tool returns a structured `unsupported_operation` retry hint.

`memory.search_memory` accepts `query`, optional `labels`, and optional `limit`,
and returns model-facing long-term memory `hits` with content, author, public
labels, score, and snippet. Visibility and scope are owned by the design/runtime
configuration, not by model payloads. Raw scope, source references, and metadata
are not returned to the model. User-scoped toolsets require a resolved user ID;
shared memory requires explicit
`MemoryVisibilityShared()`.

### Generated Feature Acceptance Fixture

The repo keeps a generated acceptance fixture at
`integration_tests/fixtures/agent_features`. Its design combines `FromArtifacts`,
`FromMemory`, `FromSkills`, graph `Workflow` nodes, `RequestInput`, and
`RunPolicy(Interceptors(...), RetryAndReflect(...), PreloadMemory(...))`.

Regenerate it from the fixture directory:

```bash
go run github.com/CaliLuke/loom/cmd/loom gen example.com/agentfeatures/design
```

Verify the generated runtime path with:

```bash
go test -C ./integration_tests/fixtures/agent_features ./... -count=1
```

---

## Tool

Each `Tool` describes a callable capability. Tools can be defined inside toolsets for agent
consumption, or inside methods for MCP exposure.

### Tool in Toolset Context

Define the tool's schema inline with `Args` and `Return`:

```go
Toolset("utils", func() {
    Tool("summarize", "Summarize a document", func() {
        Args(func() {
            Attribute("text", String, "Document text to summarize")
            Attribute("max_length", Int, "Maximum summary length", func() {
                Minimum(10)
                Maximum(1000)
                Default(200)
            })
            Required("text")
        })
        Return(func() {
            Attribute("summary", String, "Summarized text")
            Attribute("word_count", Int, "Word count of summary")
            Required("summary")
        })
        Tags("nlp", "summarization")
    })
})
```

### Tool in Method Context (MCP)

When used inside a Method with MCP enabled, `Tool` marks the method as an MCP tool.
The method's payload becomes the tool input schema and the result becomes the output schema:

```go
Service("calculator", func() {
    MCP("calc", "1.0.0")
    Method("add", func() {
        Payload(func() {
            Attribute("a", Int, "First number")
            Attribute("b", Int, "Second number")
            Required("a", "b")
        })
        Result(func() {
            Attribute("sum", Int, "Sum of the numbers")
        })
        Tool("add", "Add two numbers")  // Marks method as MCP tool
    })
})
```

When the payload contains a `OneOf(...)` union, the generated MCP `inputSchema`
preserves the union envelope with `oneOf` variants and the declared discriminator
field names. When variants declare `Meta("oneof:type:tag", "...")`, the
generated discriminator enum values use those explicit tags consistently across
the MCP schema, agent tool schemas, and related generated contracts rather than
falling back to derived type names. This is the schema clients receive from
`tools/list`.

Agent tool union branch names must map to distinct Go identifiers. The DSL
rejects collisions before generation: for example, `foo_bar` and `fooBar` both
map to `FooBar`. Rename one branch and use `Meta("oneof:type:tag", "...")` when
you need to preserve its wire discriminator.

Custom envelope keys declared with `Meta("oneof:type:field", "action")` and
`Meta("oneof:value:field", "payload")` are also authoritative. Generated
schemas, examples, validation errors, and JSON marshal/unmarshal methods all use
`action`/`payload` instead of the default `type`/`value` keys.

Generated union decoders use the same contract at call time. An unknown
discriminator value is reported as a validation error with the allowed enum
values, and a present discriminator with a missing nested `value` object is
reported as a missing `value` field rather than leaking a low-level JSON decode
error.

### Projecting Toolset Tools Into MCP

Toolset tools are runtime-only by default. A method-backed toolset tool can opt
into both runtime and MCP exposure with `Expose(AgentRuntime, MCPSurface)` and
`MCPPlacement(service, mcpServer)`. The placement must name an existing
`MCP(...)` block for the same service as the bound method:

```go
Toolset("projected", func() {
    Tool("projected_lookup_tool", "Lookup projected runtime tool data", func() {
        Args(ProjectedLookupToolPayload)
        Return(ProjectedLookupToolResult)
        BindTo("assistant", "projected_lookup")
        Expose(AgentRuntime, MCPSurface)
        MCPPlacement("assistant", "assistant-mcp")
    })
})
```

`Expose(...)` is a design-time permission set, not a deployment decision.
Runtime registration still chooses whether the generated toolset is available to
agents; MCP adapter construction still chooses which generated MCP server is
served. Method-level `Tool(...)` inside a Goa method remains MCP-only and must
not use `Expose(AgentRuntime)` or `MCPPlacement(...)`.
The projection contract maps each rich tool feature separately:

| Tool feature | MCP projection | Required support or failure |
| --- | --- | --- |
| `Inject(...)` | The input schema omits injected fields. The adapter gets values from verified request context. | The application must call `mcpruntime.WithProjectedToolCallMeta`. The tool call fails if this context is absent. |
| `Confirmation(...)` | Not supported. | Design validation fails. MCP elicitation is a client assertion, not authorization evidence. |
| `ServerData(...)` | Not supported. | Design validation fails. Standard MCP metadata does not guarantee exclusion from model context. |
| `BoundedResult(...)` | The output schema and result contain canonical bounds. The adapter uses `structuredContent` and matching JSON text. | No client capability is required. Older clients can read the JSON text result. |
| `ResultReminder(...)` | The reminder stays in the agent runtime. The MCP result omits it. | No client capability is required. |

Projected MCP tools must be method-backed with `BindTo(...)`. They must include
`AgentRuntime` with `MCPSurface`. Validation also rejects missing or inert
placements, cross-service placements, unresolved MCP servers, duplicate
surfaces, and catalog name collisions.

### Args and Return

`Args` defines the input parameter schema for a tool. It follows the same patterns as the
service `Payload` function:

```go
// Inline schema
Args(func() {
    Attribute("query", String, "Search query")
    Attribute("limit", Int, "Max results")
    Required("query")
})

// Reuse existing type
Args(SearchParams)

// Primitive type for simple tools
Args(String)  // Single string parameter
```

`Return` defines the output result schema, following the same patterns as the service `Result`:

```go
// Inline schema
Return(func() {
    Attribute("results", ArrayOf(Document))
    Attribute("total", Int)
    Required("results")
})

// Reuse existing type
Return(SearchResults)

// Primitive type
Return(Int)  // Single integer return
```

### ServerData (Non-Model Data)

`ServerData` defines structured data attached to tool results that is **not** sent to the model
provider. Use it for full-fidelity data that backs a bounded model-facing result, or for
server-only metadata that must be persisted alongside tool executions.

```go
Tool("get_time_series", "Get time series data", func() {
    Args(GetTimeSeriesArgs)
    Return(GetTimeSeriesReturn)           // Model sees this (summary/bounded view)
    ServerData("atlas.time_series", TimeSeriesData) // Full data for UI/downstream only
    ServerDataDefault("off")                        // Opt-in by default
})
```

Server-data is never included in prompts to the LLM. Optional server-data may be projected into
observer-facing UI artifacts (e.g., `planner.ToolResult.Artifacts` and stream events) while
always-on server-data is intended for in-process subscribers such as persistence and telemetry.

#### Declaring a server-data audience (`Audience*`)

Each `ServerData` entry declares an _audience_ that downstream consumers use to route the payload
without relying on kind naming conventions:

- `"timeline"`: persisted and eligible for observer-facing projection (e.g., timeline/UI cards)
- `"internal"`: tool-composition attachment; not persisted or rendered
- `"evidence"`: provenance references; persisted separately from timeline cards

Use the DSL helpers inside the `ServerData` block:

```go
Tool("get_time_series", "Get time series data", func() {
    // ...
    ServerData("atlas.time_series.chart_points", TimeSeriesChartPoints, func() {
        Description("Chart-oriented points for downstream tool composition.")
        AudienceInternal()
        FromMethodResultField("ChartSidecar")
    })
    ServerData("aura.evidence", ArrayOf(Evidence), func() {
        Description("Provenance references for server-side persistence.")
        AudienceEvidence()
        ModeAlways()
        FromMethodResultField("Evidence")
    })
})
```

#### Controlling optional server-data emission (`server_data` + `ServerDataDefault`)

Tools that declare optional `ServerData` automatically accept a reserved payload field named `server_data`
with values `"auto"`, `"on"`, and `"off"`:

- `"on"`: enable optional server-data for this call.
- `"off"`: suppress optional server-data for this call.
- `"auto"` (or omitted): use the tool’s default behavior.

Use `ServerDataDefault("off")` inside the tool DSL to make optional server-data opt-in by default when
`"auto"` or omission is used. This is useful for tools whose observer-facing output is only appropriate
when the user explicitly asked for a visualization.

#### Always-on server-data (server-side persistence)

When you need server-only metadata that must be emitted/persisted regardless of `server_data` toggles,
declare an always-on ServerData entry:

```go
Tool("get_time_series", "Get time series data", func() {
    // ...
    ServerData("aura.evidence", func() {
        ModeAlways()
        FromMethodResultField("Evidence")
    })
})
```

### BindTo (Service Method Binding)

`BindTo` associates a tool with a service method implementation. This enables tools to
reuse existing service logic with generated transforms between tool and method types.

```go
Service("docs", func() {
    Method("search_documents", func() {
        Payload(func() {
            Attribute("query", String)
            Attribute("session_id", String)  // Infrastructure field
            Required("query", "session_id")
        })
        Result(func() {
            Attribute("documents", ArrayOf(Document))
        })
    })

    Agent("assistant", "Document assistant", func() {
        Use("doc-tools", func() {
            Tool("search", "Search documents", func() {
                Args(func() {
                    Attribute("query", String, "Search query")
                    Required("query")
                })
                Return(func() {
                    Attribute("documents", ArrayOf(Document))
                })
                BindTo("search_documents")  // Bind to method in same service
                Inject("session_id")        // Hide from LLM, set at runtime
            })
        })
    })
})

// Cross-service binding
Tool("notify", "Send notification", func() {
    Args(func() { Attribute("message", String) })
    BindTo("notifications", "send")  // Different service
})
```

Codegen produces transform helpers when shapes are compatible:

- `Init<Tool>MethodPayload(in *<Tool>Payload) *<MethodPayload>`
- `Init<Tool>ToolResult(in *<MethodResult>) *<Tool>ToolResult`

These helpers live in the owner-scoped
`gen/<service>/toolsets/<toolset>/` package.

### Tool payload examples

The generator uses the last applicable authored `Example` or asks Loom to
synthesize one when none was supplied. Loom projects the example onto the
advertised JSON schema, including wire field names and tagged or untagged
union branches. Generated `ExampleJSON` and the parsed `ExampleInput` map
retain integer precision, including values above 2⁵³. Invalid authored union
examples fail generation with the tool and field path.

### Inject (Server-Side Fields)

`Inject` marks payload fields as server-injected. Injected fields are:

1. Hidden from the LLM (excluded from `ToolSpec.Payload.Schema`, `ExampleJSON`, and `ExampleInput`)
2. Exposed in generated structs
3. Populated by generated injection helpers from runtime metadata or run labels

When `Args` adds required fields to a named payload, the model-facing schema
and recovery example retain the requirements from both declarations. Only
the injected fields drop out of the required list.

```go
Tool("get_data", "Get user data", func() {
    Args(func() {
        Attribute("user_id", String, "User to look up")
        Attribute("session_id", String, "Current session")
        Required("user_id", "session_id")
    })
    BindTo("data_service", "get_user")
    Inject("session_id")  // Hidden from LLM, set by runtime
})
```

Names matching `runtime.ToolCallMeta` fields (`run_id`, `session_id`,
`turn_id`, `tool_call_id`, `parent_tool_call_id`) are metadata-backed. Other
required string fields are label-backed and are read from run labels, for
example `runtime.WithLabels(map[string]string{"household_id": "house-42"})`.
Generated toolset specs expose `Inject<Tool>` and `Decode<Tool>` helpers so
custom executors can decode payload JSON and apply injection in one step.
Generated codecs and public payload structs still include injected fields so
the injection helpers can populate the bound service method payload after model
input is decoded. Only the advertised model-facing schema and examples hide
those fields and remove them from `required`. Because removing a required
primitive may make its generated public field pointer-backed, generated
`Inject<Tool>` and `Decode<Tool>` helpers derive each assignment from the final
prepared Go field type. Fields that remain value-backed, including fields with
defaults, continue to receive values directly.
Registry-served bound tools should use metadata-backed names until registry
tool-call messages carry run labels.

### Display Hint Templates

`CallHintTemplate` and `ResultHintTemplate` configure Go templates for UI display.
These templates are rendered by the runtime against typed Go values and surfaced
via hook + stream events as `DisplayHint` (call) and result previews (result).

```go
Tool("search", "Search documents", func() {
    Args(func() {
        Attribute("query", String)
        Attribute("limit", Int)
    })
    Return(func() {
        Attribute("count", Int)
        Attribute("results", ArrayOf(String))
    })
    CallHintTemplate("Searching for: {{ .Query }} (limit: {{ .Limit }})")
    ResultHintTemplate("Found {{ .Result.Count }} results")
})
```

Templates are compiled with `missingkey=error`. Keep hints concise (≤140 characters recommended).
Template variables use Go field names, not JSON keys.

- Call templates receive the typed payload as the template root (for example,
  `.Query`, `.Limit`).
- Result templates receive an explicit wrapper where semantic fields live under
  `.Result` and bounded metadata lives under `.Bounds` (for example,
  `.Result.Count`, `.Bounds.Returned`). `.Bounds` is nil when the tool result
  is unbounded.

**Runtime contract:**

- Tool call scheduled events default to `DisplayHint==""` at construction time. The runtime may enrich
  and persist a **durable default** hint when it can decode the typed payload and execute the template.
- If you set `DisplayHint` explicitly (non-empty) before publishing the hook event, the runtime treats it
  as authoritative and will not overwrite it.
- If typed decoding fails, the runtime leaves `DisplayHint` empty (strict contract: no rendering against
  raw JSON bytes).

**Per-consumer overrides (optional):**

If you need a different hint for a specific deployment/consumer (e.g., UI wording), configure a runtime
override via `runtime.WithHintOverrides`. Overrides take precedence over DSL templates for streamed
`tool_start` events.

### BoundedResult

`BoundedResult` marks a tool's result as a bounded view over potentially larger data. When set:

- Generated `tools.ToolSpec.Bounds` describes the bounded-result contract
- Generated JSON result schemas include the canonical bounded fields
- Runtime requires `planner.ToolResult.Bounds` and attaches those bounds to hook events and streams

```go
Tool("list_devices", "List devices in scope", func() {
    Args(ListDevicesArgs)
    Return(ListDevicesReturn)
    BoundedResult(func() {
        Cursor("cursor")
        NextCursor("next_cursor")
    })
})
```

Services and finalizers are responsible for trimming and populating
`planner.ToolResult.Bounds`. Loom MCP then projects those bounds into the
model-visible result JSON using the canonical field names declared by
`BoundedResult(...)`. Result-hint templates access the same runtime metadata via
`.Bounds`; Loom MCP does not merge those fields into the semantic result value.

### Tags

`Tags` attaches metadata labels to tools or toolsets for categorization and filtering:

```go
Tool("delete_file", "Delete a file", func() {
    Args(func() { Attribute("path", String) })
    Tags("filesystem", "write", "destructive")
})

Toolset("admin-tools", func() {
    Tags("admin", "privileged")
    Tool("reboot", "Reboot server", func() { ... })
})
```

Common tag patterns include:

- Domain: `"nlp"`, `"database"`, `"api"`, `"filesystem"`
- Capability: `"read"`, `"write"`, `"search"`, `"transform"`
- Risk: `"safe"`, `"destructive"`, `"external"`

### ResultReminder

`ResultReminder` configures a static system reminder that is injected into the conversation
after the tool result is returned. Use this to provide backstage guidance to the model about
how to interpret or present the result to the user.

The reminder text is automatically wrapped in `<system-reminder>` tags by the runtime. Do not
include the tags in the text.

This DSL function is for static, design-time reminders that apply every time the tool is
called. For dynamic reminders that depend on runtime state or tool result content, use
`PlannerContext.AddReminder()` in your planner implementation instead. Dynamic reminders
support rate limiting, per-run caps, and can be added or removed based on runtime conditions.

```go
Tool("get_time_series", "Get Time Series", func() {
    Args(GetTimeSeriesToolArgs)
    Return(GetTimeSeriesToolReturn)
    ResultReminder("The user sees a rendered graph of this data in the UI.")
})
```

---

## RunPolicy, Caps & Context

`RunPolicy` configures execution limits and behavior enforced at runtime:

```go
RunPolicy(func() {
    // Resource limits
    DefaultCaps(
        MaxToolCalls(20),
        MaxRecoveryTurns(3),
    )

    // Timing
    TimeBudget("5m")
    Timing(func() {
        Budget("10m")   // Active work; external waits pause it
        Plan("45s")     // Planner activity timeout
        Tools("2m")     // Default tool timeout
    })

    // Behavior
    InterruptsAllowed(true)
    OnMissingFields("await_clarification")
    RetryAndReflect(
        MaxRetries(2),
        ErrorIfRetryExceeded(true),
    )

    // Explicit token retention
    Context(func() {
        KeepRecentTokens(8000)
    })

    // Prompt caching
    Cache(func() {
        AfterSystem()
        AfterTools()
    })
})
```

`RetryAndReflect` installs an agent-scoped interceptor. When a tool executor returns an error, the
interceptor converts that failure into a planner retry hint so the planner can repair the tool call
arguments on a follow-up turn.
Each interceptor process tracks at most 4096 run/tool failure keys. It discards
the least-recently-failed keys when full. A discarded key starts at attempt one
if it fails again.

`Interceptors("audit", "safety")` records design-owned interceptor IDs in generated registration.
Application runtime wiring provides the concrete implementations with
`runtime.WithNamedInterceptors(...)`; generated code does not instantiate policy-specific
interceptors itself.

`PreloadMemory` is opt-in. It injects only bounded transcript/event snippets
into `planner.PlanInput.PreloadedMemory` and
`planner.PlanResumeInput.PreloadedMemory`; default transcript/history behavior
is unchanged. Use explicit `Toolset("memory", FromMemory(...))` tools when the
planner should ask for additional memory.

`PreloadLongTermMemory` searches the configured long-term memory service with
the latest loaded-view user text and injects durable entries into
`PreloadedMemoryEntries`. Planners that want prompt text can render these
entries with `memory.FormatEntriesForPrompt(...)`.

```go
RunPolicy(func() {
    PreloadMemory(MemoryScopeCurrentRun(), MemoryMaxResults(5))
    PreloadLongTermMemory(MemoryVisibilityUser(), MemoryMaxResults(5))
})
```

### DefaultCaps Options

| Option                             | Purpose                                |
| ---------------------------------- | -------------------------------------- |
| `MaxModelCalls(n)`                 | Maximum logical model invocation reservations per run; positive only |
| `MaxToolCalls(n)`                  | Maximum total tool invocations per run |
| `MaxRecoveryTurns(n)` | Stop after N rejected-output replacement activities |

`MaxModelCalls` is unlimited when omitted. It counts each outer `Complete` or
`Stream` invocation before middleware, including summary and finalizer calls.
Retries reserve new slots; failed or uncertain reservations are not refunded.
Provider HTTP retries inside one invocation use the same slot. Child runs use
their own registered cap. A refused invocation terminates with `model_call_cap`
and does not create a provider call record. Use `WithRunMaxModelCalls(n)` for a
positive per-run override; nil overrides inherit and explicit zero is invalid.
See [model-call admission budgets](runtime.md#model-call-admission-budgets).

### OnMissingFields Values

| Value                   | Behavior                                        |
| ----------------------- | ----------------------------------------------- |
| `""` (empty)            | Let the planner decide based on context         |
| `"finalize"`            | Stop execution when required fields are missing |
| `"await_clarification"` | Pause and wait for user input                   |
| `"resume"`              | Continue execution despite missing fields       |

### Context retention

Use qualified defaults or explicit `Context` settings for token retention and
summary folding. Every planner config exposes optional `ContextModel`; only
explicit `Summarize` requires it. See [removed API migration](runtime.md#migration-from-removed-history-apis).

### Cache Policies

Cache policies configure prompt caching hints for providers that support it:

```go
RunPolicy(func() {
    Cache(func() {
        AfterSystem()  // Cache checkpoint after system messages
        AfterTools()   // Cache checkpoint after tool definitions
    })
})
```

### Timing Configuration

Fine-grained timeout control:

```go
RunPolicy(func() {
    Timing(func() {
        Budget("10m")  // Active work; external waits pause it
        Plan("45s")    // Timeout for Plan/Resume activities
        Tools("2m")    // Default timeout for tool activities
    })
})
```

`Timing` is intentionally semantic. `Plan(...)` and `Tools(...)` describe the
attempt budget for planner and tool work once execution begins. They do not
configure workflow-engine mechanics such as queue-wait timeouts or heartbeat
liveness. Those deployment concerns belong in the selected engine adapter (for
example `temporal.Options.ActivityDefaults` for the Temporal engine).
`Budget(...)` is equivalent to `TimeBudget(...)`. It limits active planner
and tool work. The budget pauses during clarification, confirmation, typed
input, or an external tool wait. Agent workflow submissions do not set a fixed
engine timeout because every workflow can enter these wait paths. Enforce an
end-to-end wall-clock limit at the caller or workflow boundary.

---

## Workflow Composition

`Workflow` defines a generated deterministic planner for multi-tool flows. A plain sequence of
`Step` calls remains source-compatible and emits one tool request at a time. Every step name must
be unique because it becomes the tool-call ID used to correlate workflow output. Graph helpers
switch the generated planner to `planner.NewGraphWorkflowPlanner(...)`, where node completion is
keyed by stable step IDs rather than `len(ToolOutputs)`.

`PlanResumeInput.ToolOutputs` contains result references and bounded previews,
with empty inline `Result`, `ServerData`, and `Payload`. Custom planners load
canonical JSON with `input.Content.LoadToolResult(ctx, output.Refs)` (or the
server-data/payload loader methods). Generated graph result predicates load through
that same root-scoped `ContentLoader`; sequential workflows use output metadata.
This is a breaking planner contract in workflow protocol 5.

Graph node IDs cannot contain `#`. The planner reserves that character for loop iteration IDs.

```go
Agent("release", "Release workflow", func() {
    Use(ReleaseTools)
    Workflow(func() {
        Step("draft", "release.notes.draft", `{"audience":"operators"}`)
        Step("review", "release.notes.review", `{"strict":true}`)
        FinalMessage("workflow complete")
    })
})
```

Graph workflows can express parallel fan-out, joins, bounded loops, and deterministic branches:

```go
Workflow(func() {
    Parallel(func() {
        Step("draft", "release.notes.draft", `{"audience":"operators"}`)
        Step("review", "release.notes.review", `{"strict":true}`)
    })
    Join("ready", "draft", "review")
    RequestInput("approval", "Approval", `{
        "type":"object",
        "properties":{"approved":{"type":"boolean"}},
        "required":["approved"]
    }`)
    Loop("revise", "release.notes.revise", `{}`, MaxIterations(2), UntilJSONPath("revise", "$.done", "true"))
    Branch("route", "revise",
        Case("$.approved", "true", "publish"),
        BranchDefault("review"),
    )
    Step("publish", "release.notes.publish", `{}`)
    FinalMessage("workflow complete")
})
```

`RequestInput` emits a typed human-input await item with the supplied JSON schema.
The answer resumes through `Runtime.ProvideTypedInput` and is available to the
generated graph planner as `PlanResumeInput.TypedInputs`; it does not enter
`ToolOutputs`. The answer carries `PayloadRef` with empty `Payload`; custom planners
read it through `input.Content.LoadTypedInput(ctx, answer.PayloadRef)`. Finalization
continues to pass no typed inputs.

Workflow graph dependencies must be acyclic. Dependency IDs, branch source and
target IDs, and loop `UntilJSONPath` step IDs must all name declared graph
nodes; invalid graphs fail during design validation rather than at runtime.
Branch and loop predicates support flat object keys in `$.<key>` form, including
keys such as `$.content-type`; nested (`$.a.b`) and bracket paths are unsupported.

`BranchDefault` is named to avoid colliding with Goa's `Default` DSL helper when both DSL packages
are dot-imported.

---

## MCP Server Definition

Enable MCP protocol for a service with `MCP`:

```go
Service("calculator", func() {
    MCP("calc", "1.0.0",
        WebsiteURL("https://example.com/calc"),
        SkillDirectory(".agents/skills"),
        ServerIcons(
            Icon("https://example.com/icons/calc-light.png",
                IconMIMEType("image/png"),
                IconSizes("48x48"),
                IconTheme(IconThemeLight)),
        ),
    )

    Method("add", func() {
        Payload(func() {
            Attribute("a", Int)
            Attribute("b", Int)
        })
        Result(func() {
            Attribute("sum", Int)
        })
        Tool("add", "Add two numbers",
            ToolIcons(
                Icon("https://example.com/icons/add.png",
                    IconMIMEType("image/png"),
                    IconSizes("48x48")),
            ),
        )
    })

    Method("readme", func() {
        Result(String)
        Resource("readme", "file:///docs/README.md", "text/markdown",
            ResourceIcons(
                Icon("https://example.com/icons/readme.png",
                    IconMIMEType("image/png"),
                    IconSizes("48x48")),
            ),
        )
    })

    Method("status", func() {
        Result(func() {
            Attribute("status", String)
        })
        WatchableResource("status", "status://system", "application/json")
    })

    StaticPrompt("greeting", "Friendly greeting",
        "user", "You are a helpful assistant",
        PromptIcons(
            Icon("https://example.com/icons/greeting.svg",
                IconMIMEType("image/svg+xml"),
                IconSizes("any")),
        ),
        RuntimePrompt("assistant.chat", "system", RuntimePromptVersion("v1")),
    )

    Method("code_review", func() {
        Payload(func() {
            Attribute("language", String)
            Attribute("code", String)
        })
        Result(ArrayOf(Message))
        DynamicPrompt("code_review", "Generate code review prompt",
            DynamicPromptIcons(
                Icon("https://example.com/icons/code-review.png",
                    IconMIMEType("image/png"),
                    IconSizes("48x48")),
            ),
        )
    })
})
```

The official MCP Go SDK negotiates the protocol version. The MCP DSL does not
select or advertise a wire-protocol version.

`SkillDirectory(root)` scans the root at runtime. Each child directory with a
`SKILL.md` file is a skill, in the format described in
[Skill-Backed Toolsets](#skill-backed-toolsets). Generated servers implement the
[MCP Skills extension](https://modelcontextprotocol.io/extensions/skills/overview)
(`io.modelcontextprotocol/skills`): they declare it with `directoryRead`, list
skills with `skills/list` and `skills/get`, list directories with
`resources/directory/read`, and serve every file as `skill://<name>/<path>`
through `resources/read`. See
[Design-Declared Skills](mcp_sdk_server.md#design-declared-skills) for the wire
contract. It may be passed as an `MCP` option or written as a service statement before or
after `MCP`; declaration order does not change the result. A service that uses
`SkillDirectory` without declaring `MCP` fails design validation.

### Progressive Tool Discovery Policy

Generated adapters can expose a compact MCP tool catalog by setting
`MCPAdapterOptions.ToolSearch` at runtime. The MCP DSL can also declare the
generated ranking defaults used by that compact search:

```go
MCP("assistant", "1.0.0",
    ToolSearch(
        ToolSearchMaxResults(5),
        ToolSearchExactMatch(ToolSearchExactMatchNarrow),
        ToolSearchFuzzyNameMatching(true),
        ToolSearchBroadFallback(true),
        ToolSearchWeights(
            ToolSearchNameWeight(1000),
            ToolSearchTitleWeight(900),
            ToolSearchMetadataWeight(400),
            ToolSearchDescriptionWeight(250),
            ToolSearchParameterWeight(100),
            ToolSearchFuzzyNameWeight(600),
        ),
    ),
)
```

The default policy favors agent actionability: exact and normalized tool-name or
title matches rank above prefix/contains matches, fuzzy name/title matches use
generated token scoring, and broad metadata/description/parameter/schema
matches are only fallback signals. `ToolSearchExactMatchNarrow` suppresses weak
matches when a query clearly names a tool; `ToolSearchExactMatchBoost` keeps
weaker matches eligible; `ToolSearchExactMatchOff` disables exact-match special
handling.

### MCP Capabilities

| DSL Function                 | MCP Capability                                         |
| ---------------------------- | ------------------------------------------------------ |
| `Tool(name, desc)` in Method | `tools/list`, `tools/call`                             |
| `Resource(name, uri, mime)`  | `resources/list`, `resources/read`                     |
| `SkillDirectory(root)`       | Skills extension: `skills/list`, `skills/get`, `resources/directory/read`, `skill://` reads |
| `ToolTask(...)` on a `Tool`  | Tasks extension: task results from `tools/call`, `tasks/get`, `tasks/update`, `tasks/cancel` |
| `WatchableResource(...)`     | Resources with `resources/subscribe`                   |
| `StaticPrompt(...)`          | `prompts/list`, `prompts/get` (static)                 |
| `RuntimePrompt(...)`         | Generated `RegisterRuntimePrompts(*prompt.Registry)`   |
| `DynamicPrompt(...)`         | `prompts/list`, `prompts/get` (dynamic, method-backed) |

Dynamic prompts enable the prompt capability when a service declares no static
prompts. A dynamic-prompt-only design generates a valid SDK server.

Each dynamic prompt must have a non-empty name. Each attached icon must have a
non-empty source and a valid theme.

`WatchableResource` generates standard SDK subscription handlers. Call
`SDKServer.ResourceUpdated(ctx, uri)` after the resource changes. Watchable
resources cannot use stateless Streamable HTTP.

Generated adapters also support runtime-configured progressive discovery for
large MCP catalogs. Set `MCPAdapterOptions.ToolSearch` (or
`SDKServerOptions.Adapter.ToolSearch`) to replace the default `tools/list`
catalog with synthetic `search_tools` and `call_tool` entries plus pinned real
tools from `ToolSearchOptions.AlwaysVisible`. Hidden real tools are discovered
through `search_tools` and invoked through `call_tool`. Direct hidden calls are
always rejected.

This is an adapter option, not a DSL declaration: the design still owns the real
tool contracts, while deployment code decides whether to expose the full catalog
up front or require on-demand discovery. Tool declarations can improve discovery
with MCP options such as `ToolTitle`, `ToolDiscoveryCategory`,
`ToolDiscoveryTags`, `ToolDiscoveryKeywords`, and
`ToolDiscoveryCallTemplateArg`; generated `search_tools` descriptors include
that metadata and can filter by category or tags. `ToolDiscoveryCallTemplateArg`
adds exemplar optional arguments to generated `call_tool` examples only; it does
not make those fields required at runtime.
Projected toolset tools participate in the same catalog and compact-discovery
path as method-level MCP tools: they can be pinned with `AlwaysVisible`, found
through hidden search, and invoked through `call_tool`. Their MCP `ToolInfo`
schemas are emitted from the generated toolset specs, so the runtime tool
contract and MCP adapter contract stay aligned.

---

## Registry

`Registry` declares a remote registry source for tool discovery. Registries are centralized
catalogs of MCP servers and toolsets that agents can discover and consume.

```go
var CorpRegistry = Registry("corp-registry", func() {
    Description("Corporate tool registry")
    URL("https://registry.corp.internal")
    APIVersion("v1")
    Security(CorpAPIKey)
    Timeout("30s")
    Retry(3, "1s")
    SyncInterval("5m")
    CacheTTL("1h")
})
```

### Federation

Federation configures importing toolsets from external registries with filtering:

```go
var AnthropicRegistry = Registry("anthropic", func() {
    Description("Anthropic MCP Registry")
    URL("https://registry.anthropic.com/v1")
    Security(AnthropicOAuth)
    Federation(func() {
        Include("web-search", "code-execution", "data-*")
        Exclude("experimental/*", "deprecated/*")
    })
    SyncInterval("1h")
    CacheTTL("24h")
})
```

### Publishing to Registries

Automatic registry publication is not implemented. `PublishTo` is retained for source
compatibility but fails DSL evaluation with an actionable error instead of silently doing
nothing. Register exported toolsets explicitly with the registry client.

### Security for Registries

Registry implements the shared `SecurityHolder` interface, allowing the standard security DSL
functions to work inside Registry blocks. This includes `APIKeySecurity`, `OAuth2Security`,
`JWTSecurity`, and `BasicAuthSecurity`.

```go
// API Key authentication
var CorpAPIKey = APIKeySecurity("corp_api_key", func() {
    Description("Corporate API key")
})

var CorpRegistry = Registry("corp-registry", func() {
    URL("https://registry.corp.internal")
    Security(CorpAPIKey)
})

// OAuth2 authentication
var AnthropicOAuth = OAuth2Security("anthropic_oauth", func() {
    ClientCredentialsFlow(
        "https://auth.anthropic.com/oauth/token",
        "",
    )
    Scope("registry:read", "Read access to registry")
})

var AnthropicRegistry = Registry("anthropic", func() {
    URL("https://registry.anthropic.com/v1")
    Security(AnthropicOAuth)
})
```

Multiple `Security()` calls define alternative requirements. If requirements reuse a scheme, the registry client generates one authentication type and option for that scheme.

Scheme names must produce unique exported Go identifiers. Generation fails if different scheme names produce the same identifier.

---

The default suite identifier is derived from `<service>.<agent>.<toolset>`. Use `Suite()` to
override when you need a specific identifier for cross-platform compatibility.

---

## Agent API Types (Re-exported)

The DSL re-exports standardized agent API types for use in service designs:

- `AgentRunPayload`: input for agent run/start/resume endpoints
- `AgentRunResult`: terminal result for non-streaming endpoints
- `AgentRunChunk`: streaming progress events
- Supporting types: `AgentMessage`, `AgentToolEvent`, `AgentToolError`, `AgentRetryHint`, etc.

```go
Service("orchestrator", func() {
    Method("run", func() {
        Payload(AgentRunPayload)
        StreamingResult(AgentRunChunk)
        JSONRPC(func() { ServerSentEvents(func() {}) })
    })
    Method("run_sync", func() {
        Payload(AgentRunPayload)
        Result(AgentRunResult)
    })
})
```

These types map to runtime/planner types via generated conversions and should be used only at API
boundaries.

---

## Generated Artifacts

For each service/agent combination, `loom gen` produces:

### Agent Package (`gen/<svc>/agents/<agent>/`)

- `agent.go` — agent identity, workflow/activity names, construction, worker
  configuration, route, and client helpers
- `config.go` — runtime options bundle; includes `MCPCallers` when MCP
  toolsets are used
- `registry.go` — registers the runtime's shared `ExecuteWorkflow` handler,
  planner/activity metadata, policy, and aggregate specs

The runtime owns the durable execution loop and activity implementations.
Generation records their names, retry options, and registration in the agent
package; it does not emit separate `workflow.go` or `activities.go` files.

### Toolset Owner Packages (`gen/<svc>/toolsets/<toolset>/`)

Generated once per defining toolset (the owner), and imported by all consumers.

- `types.go` — tool-local payload/result/sidecar Go types
- `codecs.go` — canonical JSON codecs for payload/result/sidecar
- `specs.go` — `[]tools.ToolSpec` entries for the toolset
- `transforms.go` — method-backed transforms when `BindTo` is used and shapes are compatible

### Agent Specs (`specs/`)

The agent package contains an aggregated tool catalog used by planners/runtime.

- `specs.go` — aggregated `[]tools.ToolSpec` for all `Use`d toolsets
- `tool_schemas.json` — backend-agnostic JSON catalog (payload/result JSON Schemas)

Tool schemas are also written to:

```text
gen/<service>/agents/<agent>/specs/tool_schemas.json
```

### Agent Tool Exports (`exports/<export>/`)

Generated when an agent exports toolsets (agent-as-tool). Export packages provide:

- Typed tool identifiers (`tools.Ident` constants)
- Alias payload/result types and codecs
- Registration helpers (for providers) and consumer wiring helpers

### MCP Packages

When a service declares `MCP(...)`, `loom gen` emits the SDK adapter, server,
local registration, OAuth discovery, and prompt provider files. MCP services do
not require `JSONRPC(...)` declarations.

An explicit `JSONRPC(...)` declaration still controls a non-MCP transport. The
MCP generator does not change that transport.

---

## Wiring Example

```go
rt := runtime.New(
    runtime.WithEngine(temporalClient),
    runtime.WithMemoryStore(mongoStore),
)

if err := chat.RegisterChatAgent(ctx, rt, chat.ChatAgentConfig{
    Planner: myPlanner,
}); err != nil {
    log.Fatal(err)
}

// MCP toolset wiring
caller := mcp.NewHTTPCaller("https://assistant.example.com/mcp")
if err := mcpassistant.RegisterAssistantToolset(ctx, rt, caller); err != nil {
    log.Fatal(err)
}

// Execute agent
client := chat.NewClient(rt)
out, err := client.Run(ctx, "session-1", messages)
```

---

## Best Practices

**Keep tool descriptions concise** — Generated helper prompts reuse this text. Write clear,
actionable descriptions that help LLMs choose the right tool.

**Reuse toolsets** — `var Shared = Toolset("shared", ...)` avoids duplication across agents.

**Use specific validations** — `Required`, `MinLength`, `Enum`, `Pattern` give planners strong
schemas with clear constraints.

**Treat run policies as API contracts** — Choose bounds that match downstream SLAs. Document
expected time budgets and tool limits.

**Use `BoundedResult()` for large views** — Mark tools that return potentially large lists,
graphs, or windows as bounded. Services own trimming; the runtime propagates bounds metadata.

**Let codegen manage MCP registration** — Avoid hand-written glue for consistent codecs.

**Use display hint templates** — `CallHintTemplate` and `ResultHintTemplate` improve UI feedback
during tool execution.

**Use Artifact for full-fidelity data** — Keep model payloads bounded; attach rich artifacts
via `Artifact` for downstream consumers.

---

## Transforms and Compatibility (BindTo)

When a tool is bound to a method via `BindTo`, codegen analyzes shapes and emits transform
helpers if compatible:

```go
var SearchPayload = Type("SearchPayload", func() {
    Attribute("query", String); Required("query")
})
var SearchResult = Type("SearchResult", func() {
    Attribute("documents", ArrayOf(String))
})

Service("svc", func() {
    Method("Search", func() {
        Payload(SearchPayload)
        Result(SearchResult)
    })

    Agent("a", "", func() {
        Use("ts", func() {
            Tool("search", "", func() {
                Args(SearchPayload)
                Return(SearchResult)
                BindTo("svc", "Search")
            })
        })
    })
})
```

Distinct authored tool names can normalize to the same Go identifier. Generated
helper names are disambiguated while each helper retains its own method binding
and payload, result, and server-data shapes. Authored tool IDs remain unchanged.

Method-backed tools also support primitive payloads (`String`, `Boolean`, numeric
types, `Bytes`, and `Any`) and arrays or maps, including object elements. Payload codecs return
pointers; `Init<Tool>MethodPayload` accepts a value for these shapes. Generated
method dispatchers and registry providers dereference the decoded payload before
calling the transform. Custom executors must likewise pass `*args` for these
shapes; object payload transforms accept `args` directly. Generated example
executor comments use the same argument form.

Generated transforms in `gen/svc/toolsets/ts/transforms.go`:

```go
// In your executor stub:
args, err := ts.UnmarshalSearchPayload(call.Payload)
if err != nil { return nil, err }
mp := ts.InitSearchMethodPayload(args)
result, err := yourClient.Search(ctx, mp)
if err != nil { return nil, err }
tr := ts.InitSearchToolResult(result)
return planner.ToolResult{Result: tr}, nil
```

Notes:

- Compatibility uses the shared type system (names and structure, including `Extend`)
- For nested shapes, keep pointers in user types for validators/codecs
- Mapping lives in executors; transforms are conveniences when types align
