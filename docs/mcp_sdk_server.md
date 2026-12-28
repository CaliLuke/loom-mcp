# MCP SDK Server

This document describes the generated MCP SDK server: how to construct one,
the customization hooks exposed through `SDKServerOptions`, and the runtime
contract guarantees Loom-MCP makes for context propagation and per-call
request metadata.

Projected tool calls validate arguments against the generated toolset payload
schema before invoking the service, through both direct calls and the discovery
proxy. This enforces the same schema advertised by `tools/list`, including
unknown-field restrictions. Omitted arguments are validated as an empty object.

## Migration from native MCP transport

Version `v2.1.0-alpha.5` removes Loom's native MCP JSON-RPC client and server.
It also removes `ProtocolVersion`, `Notification`, `Subscription`, and
`SubscriptionMonitor` from the MCP DSL.

To migrate:

1. Remove those DSL declarations and any MCP-only `JSONRPC` blocks.
2. Regenerate with `loom gen <module-import-path>/design`.
3. Construct only the generated `NewSDKServer` for remote MCP access.
4. Replace custom stream events with `runtime/mcp.ReportProgress`.
5. Replace broadcaster updates with `WatchableResource` and
   `SDKServer.ResourceUpdated`.
6. Remove imports of obsolete generated `gen/jsonrpc/mcp_*` packages.

Explicit non-MCP HTTP and JSON-RPC transports are unchanged. Application SSE
and WebSocket event buses are also unchanged.

## Construction

`loom gen` emits `gen/mcp_<service>/sdk_server.go` for every service that
declares an MCP block. The file exports a single constructor:

```go
package main

import (
    mcpassistant "example.com/assistant/gen/mcp_assistant"
)

server, err := mcpassistant.NewSDKServer(
    assistantapi.NewAssistant(), // your service implementation
    &mcpassistant.SDKServerOptions{
        PromptProvider: myPromptProvider{},
        RequestStateKey: []byte(os.Getenv("MCP_REQUEST_STATE_KEY")),
        RequestContext: func(ctx context.Context, r *http.Request) context.Context {
            // see "Request Context Callback" below
            return ctx
        },
        TransportObserver: myTransportObserver,
    },
)
if err != nil {
    log.Fatal(err)
}

mux := http.NewServeMux()
mux.Handle("/rpc", server.Handler)
http.ListenAndServe(":8080", mux)
```

`server.Handler` is a standard `http.Handler`. The official SDK owns the MCP
wire protocol, Streamable HTTP, and sessions.

## Response content negotiation

The generated wrapper checks the `Accept` header before each HTTP POST.
POST responses use SSE by default. Set `StreamableHTTP.JSONResponse` to `true`
to use a plain JSON response.

The handler returns HTTP 406 when the request does not accept the selected
response type. The handler does not send SSE framing with this error.

The MCP specification requires clients to send both response media types. The
wrapper also supports a client that sends only the selected media type. It adds
both media types only to the cloned request that enters the official SDK.
The wrapper does not modify the original request.

## Generated/runtime bridge boundary

Generated SDK servers and adapters are compact, typed bindings over
`runtime/mcp/sdkbridge`. Generated code supplies service descriptors and
closures. The bridge does not use reflection for dispatch.

| Generated for each service | Owned once by `sdkbridge` |
| --- | --- |
| Public service payload and result types | Official SDK registration loops |
| JSON schemas, descriptors, icons, and result conversion | Streamable HTTP defaults and cross-origin protection |
| Typed tool, prompt, and resource service closures | Tool interceptor composition and prompt or resource dispatch |
| Resource query codecs and prompt argument validation | Resource policy, skill dispatch, and common request logging |
| Dynamic prompt completion values and watchable resource URI set | Request context, sessions, subscriptions, CORS, and observation |

Application authentication and authorization stay outside the bridge. The
generated adapter supplies session-principal hooks after application
middleware has put a verified principal in the request context. The official
SDK remains the owner of MCP negotiation and wire behavior.

### Compatibility and consumer regeneration

For the checked-in assistant fixture, `gen/mcp_assistant/adapter_server.go`
decreased from the 2,818-line issue #276 baseline to 2,665 lines. Generated
code still owns typed codecs, service calls, and result conversion.

The runtime owns common tool interceptor composition. It also owns prompt and
resource dispatch, resource policy, skill dispatch, and request logging. Direct
runtime tests cover these contracts. Official-SDK integration tests cover the
generated closures and the complete server.

The current bridge compatibility version is `3`. The generator writes this
value as a literal in each generated server. The generated server never reads
the runtime constant during initialization. A release can include compatible
runtime corrections without another version increase.

Keep the version unchanged for compatible additions. Examples include internal
bug fixes, new optional fields, and new hooks with safe zero-value behavior.
A consumer can link these runtime changes without regeneration.

Increment `sdkbridge.CompatibilityVersion` when old generated descriptors or
callbacks are not safe with the new runtime contract. This includes these
changes:

- A required field is added to `sdkbridge.Config` or a binding type.
- A field or callback changes meaning, required behavior, or invocation order.
- The runtime removes behavior that old generated closures require.
- The runtime cannot safely interpret the old generated literal.

Do not increment the version for an additive runtime fix. Do not support two
contract versions with a compatibility path.

For an incompatible change, update the runtime constant first. The generator
then emits the new literal. You can repeat regeneration until you commit the
change. Commit the runtime version, the design, and generated files as one
change. Run these commands before release:

```bash
make regen-assistant-fixture
make regen-progressive-discovery-fixture
make regen-sdkbridge-consumer-fixture
make verify-generated
make verify-mcp-local
```

A stale generated server fails during construction. The error contains the
generated version and the runtime version.

The external fixture at `integration_tests/fixtures/sdkbridge_consumer` stays
outside `go.work`. Its commands use `GOWORK=off` and link the current runtime
through a module replacement. A real official SDK client calls its generated
server. This proves that same-version runtime fixes do not require consumer
regeneration.

`make verify-generated` regenerates current checked-in surfaces but leaves this
compatibility fixture frozen. CI compares the design and generated snapshot
with the pull request or push base. `make verify-mcp-local` links the frozen
server against the current runtime and runs its official SDK client test.

## JSON-RPC errors

The shared SDK bridge installs receiving middleware that normalizes handler
failures into typed JSON-RPC errors. Invalid parameters, invalid retry input,
missing resources, and duplicate initialization return `-32602`. Internal and
unknown handler failures return `-32603`. The middleware hides private details
unless the service declares an explicit safe message. Errors that use official
SDK types pass through unchanged.

Public error codes, service-error flags, and recovery hints use Loom's
`ResolveErrorResponse` ownership rules. Ordinary wrappers and single-cause joins
retain the underlying response. Independent joined failures cannot borrow one
branch's name or remedy; an explicit outer named error or remedy can describe the
complete failure. An outer named error also prevents nested service-error flags
from leaking into its metadata. Generated owners that expose a matching
`LoomServiceError()` retain the temporary, timeout and fault flags. MCP omits
the service error instance ID. Public message selection continues to use Loom's
`ErrorSafeMessage` contract.

Regenerate adapters to adopt the shared runtime error formatting helpers. HTTP
status interfaces alone no longer infer MCP names such as `invalid_params` or
`not_found`; declare a Loom error name or remedy code instead. Unnamed tool
failures use `internal_error`, and resource/prompt handlers use their declared
fallback codes. Explicit SDK protocol and input-required control flow retain
their own contracts.


The official MCP Go SDK performs its pre-initialization method gate before
server receiving middleware. In SDK v1.8.0, that upstream-owned path
still serializes its untyped error with code `0`. The raw transport tests allow
only that known value or the expected future `-32602`, so an upstream correction
can land without weakening the generated adapter contract.

## SDKServerOptions

| Field            | Required | Description                                                                                                                                                            |
| ---------------- | -------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `PromptProvider` | yes      | Implementation that renders prompts declared with `StaticPrompt` and `DynamicPrompt`. Generated against the design.                                                    |
| `RequestContext` | no       | Hook for each JSON-RPC call and each non-POST transport request. Its returned context reaches generated handlers. |
| `RequestStateKey` | for elicitation | Stable 32-byte key used to AES-GCM encrypt and authenticate multi-round-trip `requestState`. All replicas serving an endpoint must share it. |
| `TransportObserver` | no    | Loom transport observer installed outside origin validation. It starts with the ingress context. Rejected origins and SDK requests emit request lifecycle events. |
| `RuntimeCORS` | no | Optional Loom runtime CORS response policy. It is separate from request origin validation. |
| `OriginProtection` | no | Bridge-owned `*sdkbridge.OriginProtection` settings. The settings contain trusted origins and an optional deny handler. The bridge creates the safe default when nil. |
| `StreamableHTTP` | no | Bridge-owned `*sdkbridge.StreamableHTTPOptions` containing supported official SDK transport settings. The type excludes the deprecated SDK origin field. |
| `Server` | no | `*mcpsdk.ServerOptions` passed to the official SDK. Loom installs its generated completion handler when required; the SDK infers registered capabilities. |
| `Tasks` | for `TaskRequired` tools | `*mcptasks.Options` from `runtime/mcp/tasks`. It enables the MCP Tasks extension for `ToolTask` tools. Generated only for services with `ToolTask` tools. See [Tasks extension](#tasks-extension). |

### Streamable HTTP options

| Field | Zero value | Contract |
| --- | --- | --- |
| `Stateless` | Stateful sessions | Disables sessions, GET, and DELETE. The SDK uses a temporary session for each request. Server-to-client requests are unavailable. Notifications work only during the incoming request. |
| `JSONResponse` | SSE POST responses | Makes HTTP POST return `application/json` instead of an SSE stream. |
| `Logger` | SDK logs disabled | Receives logs from the official SDK transport. |
| `EventStore` | Stream resumption disabled | Stores events so clients can resume interrupted streams. |
| `SessionTimeout` | Idle sessions remain open | Closes an idle session after the configured duration. |
| `DisableLocalhostProtection` | Protection enabled | Disables the SDK's DNS-rebinding protection for localhost servers. Use this only when another trusted layer validates the host. |
| `MaxRequestBodyBytes` | Official SDK default | Sets the request-body limit. A negative value disables the limit and is unsafe for exposed servers. |
| `PropagateRequestCancellation` | Disabled | Propagates cancellation from the originating HTTP request to its handler context for protocol version `2026-07-28` and later. |

`OriginProtection` is separate and bridge-owned. It validates every HTTP method, not only SDK POST requests.

## Design-Declared Skills

Services that declare `SkillDirectory(root)` implement the
[MCP Skills extension](https://modelcontextprotocol.io/extensions/skills/overview)
(`io.modelcontextprotocol/skills`, SEP-2640). `runtime/mcp/sdkbridge` owns the
wire contract; the generated server passes its skill roots, resource policy, and
resource handler in `sdkbridge.Config.Skills`.

Each child directory of the root with a `SKILL.md` file is a skill. The file
must use the [Agent Skills format](https://agentskills.io/specification), and
its `name` must equal the directory name (see
[Skill-Backed Toolsets](dsl.md#skill-backed-toolsets)). A non-conforming skill,
a duplicate name, or a skill with more than 512 files or 16 MiB (16,777,216
bytes) is a discovery error. Discovery checks the limits from file sizes before
it reads any file. `NewSDKServer` returns the error; if a skill becomes invalid
while the server runs, skill requests fail with JSON-RPC Internal error
(`-32603`) and the cause is logged through the adapter logger.

| Surface | Behavior |
| --- | --- |
| Capabilities | `initialize` and `server/discover` declare `capabilities.extensions["io.modelcontextprotocol/skills"]` with `{"directoryRead": true}`, together with the `resources` capability. Caller-supplied `ServerOptions.Capabilities` are copied, not modified. |
| `skills/list` | Returns one entry per skill, sorted by URI. Only the entries of the requested page are read and hashed. An entry has `uri` (`skill://<name>/SKILL.md`), `frontmatter` (the YAML frontmatter rendered verbatim as JSON), and `resources`: every regular file of the skill as `{uri, digest: "sha256:<hex>", size}`, with `SKILL.md` first and the rest sorted by URI. Symbolic links are not skill files. Pages hold `ServerOptions.PageSize` entries (SDK default 1,000) and carry an opaque `nextCursor`. |
| `skills/get` | Takes `{uri}` and returns `{skill}` with the same entry that `skills/list` returns. |
| `resources/read` | Each `SKILL.md` is a listed resource with `mimeType: "text/markdown"` and the frontmatter name and description. Every skill file is readable through the `skill://{+path}` resource template. UTF-8 files return text; other files return base64 blob content. |
| `resources/directory/read` | Takes `{uri, cursor}` for the skill root (`skill://<name>`) or a subdirectory, without a trailing slash, and returns its direct children, sorted by URI. Subdirectories have `mimeType: "inode/directory"`. |
| Results | Extension results carry `resultType: "complete"`, `ttlMs: 0`, and `cacheScope: "private"`. Content is read from disk for each request, and resource policies can narrow a response per request. |
| Errors | An unknown or non-canonical skill URI, a URI that is not a `SKILL.md`, an unknown file, a URI that is not a directory, and an invalid cursor return Invalid params (`-32602`). Skill URIs are canonical: no trailing slash, dot segment, query, fragment, or alternative percent-encoding. |

The extension entry is the skill's digest manifest. Loom's former
`skill://<skill>/_manifest` resource is removed: a host acting on a skill must
treat any file not listed in the entry as a verification failure, and the
manifest is not a file of the skill. Resource `_meta.skill` metadata is also
removed, because the entry carries the complete frontmatter.

Every SEP-2640 method works with both `2025-11-25` sessions and `2026-07-28`
stateless sessions. `NewSDKServer` registers the `SKILL.md` resources that
`resources/list` returns. The extension methods and file reads scan the skill
roots for each request, so `skills/list` and `skills/get` always report current
digests.

### Migrating skill directories

Regenerate services that declare `SkillDirectory`; their generated code no
longer references the removed `skills.MetadataMeta` helper or resource
metadata. Then make each `SKILL.md` conform:

1. Add frontmatter with `name` equal to the directory name and a `description`.
2. Replace `id` by renaming the directory, and `allowed_tools` with the
   space-separated `allowed-tools` field.
3. Remove `preload` and `reload`; configure them on `FromSkills` instead.
4. Read file digests from `skills/list` or `skills/get` instead of
   `_manifest`.

## Tool results across protocol revisions

Tool results retain their complete text content across protocol revisions.
For clients before `2026-07-28`, the SDK bridge includes `structuredContent`
only when it is a JSON object. Arrays and other JSON values remain available in
text content. Modern clients retain the original structured JSON value.

## Optional tool arguments

Regenerated service-backed tool adapters validate the original arguments against
their advertised input schema before invoking the service. This enforces numeric
minimum/maximum and exclusive bounds without rounding 64-bit integer values.
Invalid arguments return a tool error with `invalid_params` and a recovery hint;
the service is not called. No application validation interceptor is required.
No-argument tools, including `Payload(func() {})`, advertise a closed empty
object schema and reject unexpected keys before dispatch. Omitted arguments
and `{}` remain valid calls.

Regenerated adapters decode into private transport types that retain field
presence, validate the original arguments, and use Loom's generated conversion
into service payloads. Defaults apply recursively to supplied nested objects,
array elements, map values, and selected union branches, including floats and
named or custom Go representations. An omitted optional object stays absent;
its child defaults do not create that object. Required fields must still be
supplied, even when they declare defaults. Tagged and untagged union matching
uses Loom's shared codec generator. A non-nullable branch value cannot be
missing or `null`; discriminator errors retain Loom's structured error details.

A top-level `Payload(OneOf(ReadInput, WriteInput), Untagged)` can expose flat
action objects. Each branch can declare its own action enum, required fields,
and allowed properties. When every branch is a non-nullable object, discovery
advertises `type: object` with typed top-level properties and retains the original
`oneOf` branches for admission. The generated input aliases its transport union
so decoding and conversion retain the branch methods. Recovery examples use the
flat branch object and can be resubmitted without adding a union wrapper.
Branches can reuse a named nested object. Its transport validator is emitted
once per union and applies to every occurrence of that object.

An omitted field still receives its DSL default. Explicit zero remains zero and
must satisfy the schema. Explicit `null` is accepted only when the field is
nullable, independently of whether the field is optional. For a limit with
`Default(50)`, `Minimum(1)`, and `Maximum(200)`, omission dispatches 50, values 1
and 200 dispatch unchanged, and 0, -1, 201, and `null` are rejected.

For fully tagged structs that use the direct JSON v2 encoding path,
`MarshalCanonicalJSON` preserves zero numbers and `false` with `omitempty`,
even when a map or an untagged envelope contains the struct. Use `omitzero`
to omit those values.

Recovery examples prefer valid authored examples and defaults. UUID fields can
use a deterministic valid UUID. Every supplied example must pass the complete
input schema, including string formats and patterns. If synthesis cannot satisfy
those constraints, the recovery message omits the example. This also applies to
examples selected for individual union branches.

MCP clients may omit `tools/call.arguments` or send JSON `null`. Generated
adapters normalize either form, as well as a whitespace-only value, to `{}`
before decoding a real tool payload.
Tools with all-optional payloads therefore execute normally, while tools with
required fields return the generated missing-field validation error and repair
hint.

Generated required-field validation checks member presence for every top-level
JSON type. A present empty string satisfies `required`. A required field accepts
JSON `null` only when its schema permits null.

Generated MCP service types use these mappings for arbitrary JSON:

- `Any` becomes `loom.JSONValue`.
- `MapOf(String, Any)` becomes `map[string]loom.JSONValue`.
- Explicitly nullable `Any` becomes `loom.Nullable[loom.JSONValue]`.

Optional and nullable are different contracts. Optional permits omission.
Nullable permits an explicit JSON `null`. SDK and dispatch boundaries preserve
`jsontext.Value` and `loom.JSONValue` without decoding through `any`.

Loom streaming service methods remain valid tool and resource sources. The
adapter collects their results and returns one standard MCP result.

Use `mcpruntime.ReportProgress` for intermediate progress. The official SDK
sends `notifications/progress` with the client progress token.

## Request Context Callback

`RequestContext` propagates transport information into generated tool,
resource, and prompt handlers. This information can include authentication
tokens, correlation IDs, resource policies, and tenant IDs.

The shared SDK bridge calls the hook once for each JSON-RPC call. The hook
receives a synthetic POST request with the live headers from the official SDK
`RequestExtra.Header` value. The bridge also stores these headers through
`mcpruntime.WithRequestHeaders`. The returned context continues through the
official SDK middleware and reaches the generated handler.

For streamable GET and DELETE requests, the hook receives the real inbound
request. The transport observer starts before this hook. Thus, transport
observations use the ingress context, while application handlers use the
returned context.

Two regression tests define this contract:

- `TestRequestContextSeesPerCallHeaders` uses a real generated server. It makes
  sure that `tools/call` sees its own `X-Request-ID` value.
- `TestRequestContextMiddlewarePropagatesReturnedContextOnce` makes sure that
  the hook runs once and that the returned context reaches the SDK handler.

### Example

```go
RequestContext: func(ctx context.Context, r *http.Request) context.Context {
    if r == nil {
        return ctx
    }
    if rid := r.Header.Get("X-Request-ID"); rid != "" {
        ctx = context.WithValue(ctx, requestIDKey{}, rid)
    }
    if allow := r.Header.Get("X-Mcp-Allow-Names"); allow != "" {
        ctx = mcpruntime.WithAllowedResourceNames(ctx, allow)
    }
    return ctx
}
```

Treat inbound allow and deny headers as untrusted request input. An allow
header is not an authentication or grant mechanism. Derive grants from verified
credentials in application middleware. Use request values only to narrow a
trusted maximum grant.

`SDKServerOptions.Adapter.ToolSearch` passes through to the generated MCP
adapter. When set, SDK-backed servers use the same compact public discovery
surface as the local adapter: SDK `tools/list` registers synthetic
`search_tools` and `call_tool` entries plus real tools pinned in
`ToolSearchOptions.AlwaysVisible`. Hidden real tools are not registered directly;
clients discover them through `search_tools` and invoke them through `call_tool`.
Search ranking uses the same generated DSL defaults and runtime
`ToolSearchOptions` knobs as the JSON-RPC adapter, including exact-match
narrowing, fuzzy name/title matching, broad fallback control, score cutoff, and
field weights.

Method-backed toolset tools projected into MCP with
`Expose(AgentRuntime, MCPSurface)` and `MCPPlacement(...)` are included in the
same generated adapter catalog as method-level MCP tools. SDK `ListTools`
advertises their `ToolInfo` schemas from generated toolset specs, compact mode
can pin them with `AlwaysVisible`, and SDK `call_tool` invokes them through the
generated MCP adapter so execution still uses the shared method-backed
dispatcher.

Rich projected tools use the following MCP contracts:

| Tool feature | MCP contract |
| --- | --- |
| `Inject(...)` | The application supplies `ToolCallMeta` from verified request context. Injected fields stay out of `inputSchema`. |
| `BoundedResult(...)` | The server returns canonical bounds in `structuredContent` and in the JSON text content. |
| `ResultReminder(...)` | The reminder stays in the agent runtime and does not enter MCP content. |
| `Confirmation(...)` | Design validation rejects the projection. Elicitation cannot replace authorization evidence. |
| `ServerData(...)` | Design validation rejects the projection. MCP metadata cannot guarantee model exclusion. |

Install injected values in `SDKServerOptions.RequestContext` after the
application verifies the request identity:

```go
RequestContext: func(ctx context.Context, r *http.Request) context.Context {
    meta := agentruntime.ToolCallMeta{SessionID: verifiedSessionID(r)}
    return mcpruntime.WithProjectedToolCallMeta(ctx, meta)
},
```

Do not copy unverified client headers into this metadata. A projected tool with
`Inject(...)` returns a tool error if the metadata is absent. These mappings
do not require an MCP client capability. Clients without structured-result
support can use the matching JSON text content.

The same generated adapter can be registered with an in-process agent runtime
through `New<Service><MCP>LocalToolsetRegistration(adapter)`. This local path
uses the adapter's compact catalog, search ranking, synthetic names, visibility
rules, interceptors, and real-tool dispatch directly. It does not use the SDK
server, HTTP, JSON-RPC, initialization, or MCP sessions.

### Resource access policies include skills

`MCPAdapterOptions.AllowedResourceURIs`, `DeniedResourceURIs`,
`AllowedResourceNames`, and `DeniedResourceNames` apply to both DSL resources
and `skill://` resources. URI entries are exact unless they end in `/`; a
trailing slash authorizes or denies the full prefix, such as
`skill://code-review/`. A skill's main resource name also maps to that prefix,
so allowing or denying `code-review` covers `SKILL.md` and its supporting
files. A skill is served only when the policy allows its `SKILL.md` and every
one of its files, so an entry's `resources` manifest is always complete and
never names a denied file. Denying any file of a skill denies the whole skill:
`skills/list` omits it, and `skills/get`, `resources/directory/read`, and
`resources/read` answer with the same Invalid params error that they give for a
skill the server does not serve. Policies apply to files: every directory
of a served skill is readable with `resources/directory/read`, and an empty
directory, which has no files, cannot be hidden by a deny rule. The `SKILL.md` resources that `NewSDKServer`
registers still appear in `resources/list`, because `resources/list` does not
apply resource policies to any resource. Request-scoped `x-mcp-allow-names` and
`x-mcp-deny-names` values use the same matching rules. SDK applications must
derive trusted narrowing in their
`RequestContext` callback and install it with
`mcpruntime.WithAllowedResourceNames` and
`mcpruntime.WithDeniedResourceNames`; the SDK handler intentionally does not
treat raw client-chosen headers as authorization input. Server allow policies
and request allow policies are independent constraints: when both are present,
the requested resource must match both. A request allow can therefore narrow
`MCPAdapterOptions`, but cannot add a resource outside the server's maximum
grant. Server and request denies are additive and always take precedence.

If the server has no configured allow policy, its maximum is unrestricted and
a request allow still narrows that surface. Do not mistake this narrowing for
authorization: a client can choose its own raw header. Install authentication
and authorization before the generated handler, and configure
`MCPAdapterOptions` from trusted deployment policy.

### Ctx-Cached Values Can Be Stale — Read `r.Header` First

The supplied `*http.Request` carries fresh per-call values. The supplied
`ctx`, however, can carry stale values: the upstream MCP SDK threads a
session-scoped context through tool dispatches, so values written into
ctx during the `initialize` call (for example, by an HTTP middleware that
populated a request-id key on the inbound request's context) are visible
on later tool invocations.

The framework cannot strip those values without a broader behavior change
to the SDK. The rule for application callbacks is therefore:

- Read `r.Header` first and treat that as authoritative.
- Fall back to ctx-derived values only when the header is absent.
- Don't derive a "current request id" by reading ctx first and writing it
  back to ctx on cache miss — that pattern silently propagates the
  initialize-time value forward.

A callback that always reads `r.Header` (as in the example above) is
already correct. A callback that wants compatibility with both
header-bearing and header-less callers should explicitly prefer the
header:

```go
RequestContext: func(ctx context.Context, r *http.Request) context.Context {
    rid := ""
    if r != nil {
        rid = r.Header.Get("X-Request-ID")
    }
    if rid == "" {
        rid = correlationIDFromCtx(ctx) // optional, header-absent fallback
    }
    if rid != "" {
        ctx = withCorrelationID(ctx, rid)
    }
    return ctx
}
```

## Resource Subscriptions

Declare a resource with `WatchableResource` to enable standard MCP
subscriptions. The generated server advertises `resources.subscribe: true`
during initialization, and it rejects unknown resource URIs.

Call `server.ResourceUpdated(ctx, uri)` after the resource changes. The SDK
sends `notifications/resources/updated` to subscribed clients.

Watchable resources require persistent Streamable HTTP sessions.
`NewSDKServer` rejects a stateless configuration when the design contains a
watchable resource.

## Elicitation

Generated SDK servers place an MCP elicitor in the context passed to tool,
resource, and prompt implementations. Service code can request client-side
form input with the runtime API:

```go
result, err := mcpruntime.Elicit(ctx, mcpruntime.ElicitRequest{
    Mode:    "form",
    Message: "Provide the missing summary.",
    RequestedSchema: map[string]any{
        "type": "object",
        "properties": map[string]any{
            "summary": map[string]any{"type": "string"},
        },
        "required": []any{"summary"},
    },
})
```

The generated handler adapts that call to the official multi-round-trip request
contract. It returns an `InputRequiredResult` whose `inputRequests` map contains
`elicitation/create`. The client fulfills the request and retries the original
tool, prompt, or resource call with `inputResponses`; Loom then re-enters the
service implementation and returns the elicitation result at the same runtime
call site.

This means implementation code before `mcpruntime.Elicit` can run more than
once. Keep that prefix retry-safe and protect non-idempotent effects with stable
idempotency keys. Loom carries earlier responses between multi-step retries in a
bounded, versioned opaque `requestState`. Every elicitation round, including the
first, returns AES-GCM encrypted and authenticated state bound to the original
MCP method and logical parameters. Configure a stable 32-byte
`SDKServerOptions.RequestStateKey`; all replicas serving the endpoint must share
it so retries survive restarts and load balancing. Rotating the key invalidates
in-flight retries. Responses without valid server-issued state, modified state,
state replayed against another operation or payload, and response IDs or
elicitation contracts not issued in the pending round are rejected as protocol
errors rather than tool-level `isError` results.

The protected state contains client-supplied elicitation responses. Protection
prevents disclosure and undetected modification while the state is in transit,
but those responses remain client assertions and must never be used as
authorization evidence or server-owned state.

Each `mcpruntime.Elicit` call yields one input request, so N sequential
elicitations require N protocol round trips. The pinned SDK's legacy
compatibility middleware also supports sequential elicitation for
`2025-11-25` clients by re-entering the handler until it completes.
Under the official Go SDK, `2026-07-28` streamable HTTP runs
stateless: each retry is a separate POST and does not carry
`Mcp-Session-Id`. Stateful streamable HTTP negotiates the legacy protocol
instead.

Loom accepts only `ElicitResult` responses for its elicitation request IDs,
requires an `accept`, `decline`, or `cancel` action, rejects content on
non-accept actions, and bounds both carried response count and encoded state
size. If service code calls `mcpruntime.Elicit` outside an MCP SDK request
context, the runtime returns `mcpruntime.ErrElicitorUnavailable`.

MCP `2026-07-28` deprecates sampling and roots. Loom does not expose the
deprecation-window `sampling/createMessage` or `roots/list` compatibility APIs;
servers should call model providers directly and accept paths through tool
parameters, resource URIs, or configuration.

## Tasks extension

Loom implements the MCP Tasks extension (`io.modelcontextprotocol/tasks`,
SEP-2663, schema `2026-07-28`) for tools declared with `ToolTask()`. A task
lets a client start a long tool call, disconnect, and collect the result
later with `tasks/get`.

### Enable tasks

Declare the tool in the design:

```go
Method("export_report", func() {
    Payload(ExportRequest)
    Result(ExportResult)
    Tool("export_report", "Export a large report", ToolTask())
})
```

Then give the generated server a Selvedge application. Selvedge stores the
task state in SQLite or PostgreSQL and runs the tool attempts:

```go
app := selvedge.NewApp(selvedge.WithDatabase(databaseURL))
server, err := mcpjobs.NewSDKServer(service, &mcpjobs.SDKServerOptions{
    RequestStateKey: requestStateKey, // needed when task tools elicit input
    Tasks: &mcptasks.Options{
        App:          app,
        TTL:          24 * time.Hour,
        PollInterval: 2 * time.Second,
        AttemptContext: func(ctx context.Context, owner string) (context.Context, error) {
            return withUser(ctx, owner), nil
        },
    },
})
if err != nil {
    return err
}
if err := app.Start(ctx); err != nil {
    return err
}
```

`NewSDKServer` registers one Selvedge workflow and one activity named after
the MCP implementation name. The App can start before or after construction.
Replicas that serve one endpoint must use the same database, implementation
name and `RequestStateKey`; then any replica can answer for any task.

If `Tasks` is nil, the server does not advertise the extension and runs
`ToolTask()` tools synchronously. A design that uses `TaskRequired()` fails
construction without `Tasks`. Only services with `ToolTask` tools import
`runtime/mcp/tasks`; other generated servers do not link Selvedge.

### Wire behavior

- `server/discover` advertises `capabilities.extensions["io.modelcontextprotocol/tasks"]: {}`.
- A client opts in per request with
  `_meta["io.modelcontextprotocol/clientCapabilities"].extensions["io.modelcontextprotocol/tasks"]`.
  The extension applies only to protocol `2026-07-28` requests.
- Calls through the progressive-discovery `call_tool` proxy resolve to the
  proxied tool with the same rules as dispatch. A direct call to a tool that
  progressive discovery hides is rejected as unknown and never creates a task.
- `tools/call` for a `ToolTask` tool from an opted-in client returns
  `CreateTaskResult` (`resultType: "task"`) with `taskId`, `status: "working"`,
  `createdAt`, `lastUpdatedAt`, `ttlMs` and `pollIntervalMs`. The task is
  committed before the response is sent.
- A client that did not opt in receives a normal `CallToolResult`. For a
  `TaskRequired()` tool it receives JSON-RPC error `-32021` with
  `data.requiredCapabilities.extensions["io.modelcontextprotocol/tasks"] = {}`.
- Tools without `ToolTask()` never return tasks. A call that carries
  multi-round-trip retry fields (`inputResponses`, `requestState`) is a retry
  of a synchronous call and stays synchronous. For a `TaskRequired()` tool
  from an opted-in client it fails with `-32602`, because that tool never
  runs synchronously; without opt-in it fails with `-32021` as above.
- `tasks/get` returns the task with `resultType: "complete"`. A `completed`
  task carries `result` (the `CallToolResult`, including tool results with
  `isError: true`). A `failed` task carries `error` (a JSON-RPC error object)
  and `statusMessage`. An `input_required` task carries `inputRequests`.
- `tasks/update` delivers `inputResponses` for the outstanding requests and
  ignores other keys. A response with an invalid elicitation shape fails the
  `tasks/update` call with `-32602`; the task keeps waiting.
- `tasks/cancel` is cooperative. A waiting task is cancelled at once. A running
  attempt sees its context cancelled; if the attempt already stored its
  outcome, that outcome stays. A terminal task only acknowledges.
- Unknown, expired and other principals' task IDs return `-32602`. Requests
  to `tasks/*` without the extension declaration, or under a protocol older
  than `2026-07-28`, return `-32021`.
- `tasks/list` does not exist. The server does not send `notifications/tasks`
  yet: the pinned MCP Go SDK owns `subscriptions/listen`, drops the requested
  `taskIds`, and has no API to send a custom notification on a listen stream.
  Clients poll `tasks/get` at `pollIntervalMs`, which the extension allows.
  Upstream support is tracked in
  [modelcontextprotocol/go-sdk#1559](https://github.com/modelcontextprotocol/go-sdk/issues/1559).

### Execution semantics

A task runs the same generated dispatch as a synchronous call, including
tool call interceptors and argument validation. Attempts run on Selvedge
activity workers without the original HTTP request, so `RequestContext`
does not run for them. `AttemptContext` rebuilds the application context
from the owner principal. Set it whenever `SessionPrincipal`, `RequestContext`
or authentication middleware puts identity in the context: without it, the
tool runs with no identity. An error from `AttemptContext` fails the task. It
maps like a synchronous tool error: typed Loom errors keep their JSON-RPC
code, and other errors become `-32603`.

Elicitation inside a task uses the multi-round-trip contract described in
[Elicitation](#elicitation). Each `mcpruntime.Elicit` call that has no stored
answer moves the task to `input_required`. The answer from `tasks/update`
starts a new attempt that re-enters the implementation from the start, so
the same retry-safety rules apply. A worker crash or lost lease also re-runs
the current attempt. Protect non-idempotent effects with stable idempotency
keys.

The task owner is the session principal: `MCPAdapterOptions.SessionPrincipal`,
or the SDK bearer token user ID. Every `tasks/*` request is checked against
it. Without a principal, task IDs (128 random bits) act as bearer tokens.

`TTL` counts from creation. Zero means no expiry (`ttlMs: null`). After the
TTL, `tasks/*` report the task as not found and a task waiting for input
stops waiting. Selvedge keeps the workflow rows; remove them with your
Selvedge retention process. `PollInterval` defaults to one second.

Streaming tools cannot use `ToolTask()`: a task has no request stream for
intermediate results. The lifecycle rules are modelled in
[`docs/formal/MCPTasks.tla`](formal/MCPTasks.md).

## Progress Notifications

For generated SDK tool calls, the server preserves the request's MCP
`progressToken` in context. Service code can report progress without handling
the session or token directly:

```go
err := mcpruntime.ReportProgress(ctx, mcpruntime.ProgressUpdate{
    Progress: 2,
    Total:    3,
    Message:  "Processing",
})
```

The shared SDK adapter sends `notifications/progress` through the active
session with the original string or numeric token. `ReportProgress` returns
`ErrProgressReporterUnavailable` outside an MCP SDK request and
`ErrProgressTokenUnavailable` when the caller did not request progress.
Applications are responsible for increasing `Progress` monotonically and
stopping notifications when the operation completes.

## Session and Response Writer Helpers

The generated handler also exposes the MCP session id and the active HTTP
response writer through `mcpruntime` helpers usable from tool
implementations:

```go
sessionID := mcpruntime.SessionIDFromContext(ctx)
w := mcpruntime.ResponseWriterFromContext(ctx)
```

`SessionIDFromContext` returns the value of the `Mcp-Session-Id` header
captured at request entry. `ResponseWriterFromContext` returns the active
writer for the streamable-HTTP request; it is non-nil only while the
generated handler is still composing the response.

### Session principal binding

Authentication middleware must wrap the generated handler so verified identity
is present in the request context before MCP session handling. Generated SDK
servers resolve the stable session owner with
`MCPAdapterOptions.SessionPrincipal`; when that callback is nil, they use
`mcpauth.TokenInfoFromContext(ctx).UserID`. Configure the callback before
mounting the generated server when the application uses another stable
principal source.

When initialization returns a session ID, the transport binds that ID to the
resolved principal. Every subsequent POST, GET, and DELETE carrying the session
ID must resolve to the same principal. A mismatch, an absent principal for an
authenticated session, or an authenticated attempt to adopt a session issued
without a principal fails with HTTP 403. Unknown, expired, or terminated session
IDs remain HTTP 404; a required but missing session header remains HTTP 400.
A fresh `initialize` request must not carry `Mcp-Session-Id`; an unknown ID gets
HTTP 404 so the client restarts initialization without a session header. A
repeated initialize may carry its already-issued, owner-bound ID so the adapter
can return the protocol-level `Already initialized` error. Foreign IDs fail
ownership validation. This prevents caller-chosen IDs from consuming bounded
adapter session state before the transport issues them.

Session records are TTL-pruned after 24 hours and capped at 4096 entries.
Expiry or capacity eviction removes the principal binding with the session, so
a surviving upstream connection cannot fail open after its binding disappears.
DELETE validates ownership before termination; a rejected DELETE leaves the
rightful principal's session usable. Anonymous operation remains supported when
no principal resolver is configured and both initialization and later requests
resolve to an empty principal.

## Transport Observability

The generated handler emits classified request lifecycle events through the dependency-free
`github.com/CaliLuke/loom/observability/transport` contract from the
upstream Loom module for the streamable HTTP path.

Set `SDKServerOptions.TransportObserver` to receive these events directly.
Applications that need one observer across multiple handlers may instead wrap
the parent mux with `transport.HTTPMiddleware(observer)` and leave the option
unset. A missing observer is a cheap no-op. Generated code never
emits raw bodies, JSON-RPC params, MCP tool arguments, credentials, or
result payloads. Stable classifications such as `Reason` can be metric labels;
client-controlled method strings belong in logs, not metric labels. See the
`observability/transport` package documentation in the Loom module for
the complete `Reason` enumeration.

For a decoded single-message POST, the terminal event includes the JSON-RPC
method, the normalized call ID, and whether the message is a notification.
The bridge obtains these fields from the official SDK's parsed request summary;
it does not read, replace, retain, or decode the request body. The method is
client-controlled and should be treated as untrusted text in logs. Established
requests report their `Mcp-Session-Id`, while successful initialization reports
the session ID issued on the response. Streaming responses emit open, close, and
write-failure events with the same parsed fields once available.

Requests rejected before SDK parsing retain empty protocol fields.
[MCP removed JSON-RPC batching in the 2025-06-18 specification](https://modelcontextprotocol.io/specification/2025-06-18/changelog).
Loom-MCP exposes parsed request metadata for single messages only. The SDK owns
legacy batch handling and protocol-version rejection. Batch requests retain
empty protocol fields and a zero batch count in observer events. The outer
lifecycle observer still reports HTTP status, bytes, duration, and failure reason.

For example, the generated observer events support structured request logs
without middleware that reads the body:

```go
observer := transport.ObserverFunc(func(_ context.Context, event transport.Event) {
    if event.Kind != transport.EventKindRequestFinish && event.Kind != transport.EventKindRequestFailure {
        return
    }
    logger.Info("mcp request",
        "method", event.JSONRPCMethod,
        "request_id", event.JSONRPCID,
        "notification", event.Notification,
        "session_id", event.SessionID,
        "status", event.StatusCode,
        "bytes", event.BytesWritten,
        "duration", event.Duration,
        "reason", event.Reason,
    )
})
options.TransportObserver = observer
```

The observer integration is additive to the existing structured `adapter.log(...)`
calls; both channels remain present in generated SDK server output.

The generated `MCPAdapter` also exposes OpenTelemetry configuration through
`MCPAdapterOptions.TelemetryName`, `Tracer`, and `Meter`. Its stable metrics are:

| Metric | Unit | Meaning |
| --- | --- | --- |
| `loom_mcp.mcp.calls` | `{call}` | Total generated adapter calls |
| `loom_mcp.mcp.errors` | `{call}` | Calls that completed with an error |
| `loom_mcp.mcp.duration_ms` | `ms` | Generated adapter call duration |

Adapter spans and metrics describe MCP methods. `TransportObserver` describes
the lower-level HTTP request lifecycle; configuring one does not replace the
other.

## Cross-Origin Protection

The shared SDK bridge validates each present `Origin` header before MCP
processing. This validation applies to all HTTP methods, including the GET
connection for SSE. An invalid origin receives HTTP 403 Forbidden.

The bridge uses `net/http.NewCrossOriginProtection()` internally. Supply
`SDKServerOptions.OriginProtection` with `TrustedOrigins` when browser clients
use a different origin. `DenyHandler` optionally customizes rejected responses.
The bridge applies the policy to safe and unsafe HTTP methods before SDK handling.

The CORS policy and origin validation are separate. Configure
`SDKServerOptions.RuntimeCORS` when trusted browser clients require CORS
response headers.

## Module Dependency

`loom-mcp` pins `github.com/CaliLuke/loom v1.15.0-alpha.4`. See the
[`Any` import fix](dependencies.md#loom-v1150-alpha2-adoption) for regeneration
guidance. If you use durable tasks, follow the
[Selvedge migration instructions](dependencies.md#loom-v1150-alpha1-adoption).
MCP authorization remains application-owned.

Defaults must satisfy their effective constraints, including inherited bounds and enums. Alpha.3 rejects invalid defaults instead of allowing recovery-example generation to replace them.

Run `make loom-local` to use the sibling Loom checkout during development. Run `make loom-remote` before you commit or release changes.
