# Dependency baseline

The supported baseline is the latest stable Go toolchain, maintained libraries,
and MongoDB and Redis server releases. Resolve versions from module metadata,
upstream release tags, and the Docker official-images manifests. Pin concrete
versions and verify upgrades with the full framework and Docker test suites.

Dependency baseline as of 2026-12-15

| Dependency | Version |
| --- | --- |
| Go | 1.27.5 |
| Selvedge | v0.9.0 |
| Loom | v1.15.0-alpha.4 |
| MCP Go SDK | v1.9.1 |
| MongoDB server / Go driver | 9.0.9-resolute / v2.11.0 |
| Redis server / Go client | 8.12.2 / github.com/redis/go-redis/v9 v9.24.1 |
| OpenAI Go SDK | v3.111.0 |
| Anthropic Go SDK | v1.84.0 |
| Google GenAI | v1.82.0 |
| Bedrock Runtime / AWS core / Smithy | v1.65.0 / v1.49.1 / v1.30.0 |
| Google auth / OAuth2 | v0.24.6 / v0.38.0 |
| OpenTelemetry / HTTP instrumentation | v1.48.0 / v0.73.0 |
| golangci-lint | v2.16.0 |
| Staticcheck / x/tools | v0.8.2 / v0.54.0 |
| protoc / Go protobuf plugin / Go gRPC plugin | 37.0 / v1.36.12 / v1.6.2 |
| Temporal SDK / API / test CLI | v1.53.0 / v1.64.5 / v1.10.2 |
| SQLite / libc | v1.64.0 / v1.83.2 |
| Testcontainers | v0.45.0 |
| PostgreSQL conformance image / pgx | 19.0-alpine / v5.13.0 |

The OpenAI provider's `ResponseClient` interface now uses types from
`github.com/openai/openai-go/v3`. Applications providing their own client must
update imports and client construction together. Skill frontmatter uses the
maintained `go.yaml.in/yaml/v3` package.

The Google GenAI SDK now defaults the Gemini Developer API to `v1`.
`gemini.NewFromAPIKey` selects `v1beta` so beta-only model names still work.
If you supply your own SDK client, set its `HTTPOptions.APIVersion` for the
models you use. See the [SDK API version change](https://github.com/googleapis/go-genai/releases/tag/v1.78.0).

Regenerate code when adopting Loom alpha.10. Protobuf scalar presence is
represented by pointer fields; handwritten protobuf request construction must
set those fields explicitly (for example with `proto.String`). Tool union codecs
use Loom's shared union generator and JSON branch analysis. Loom-MCP supplies
transport-local types and validators to that shared implementation.

The MCP Go SDK uses the tagged v1.9.1 release, which contains the request-summary
API required by the SDK bridge. It restores integer tool argument decoding when
clients send exact integers as decimals or in scientific notation. The v1.9
series also adds `ServerSession.NotifyResourceUpdated`, caps client caches,
ignores session IDs on `server/discover` responses, and removes the seven
`MCPGODEBUG` opt-outs added in v1.7.0. See the
[v1.9.1](https://github.com/modelcontextprotocol/go-sdk/releases/tag/v1.9.1) and
[v1.9.0](https://github.com/modelcontextprotocol/go-sdk/releases/tag/v1.9.0)
release notes.
Keep the root, fixtures and quickstart aligned with
`make update-mcp-go-sdk`. The runtime callers expose elicitation callbacks and
stdio frame limits; generated servers support sequential elicitation with legacy
clients. Requests before initialization report JSON-RPC Invalid Request
(`-32600`).

Explicit exceptions:

- SSE support now uses upstream `github.com/tmaxmax/go-sse v0.12.0`, as
  selected by Loom; the former fork dependency is removed.
- Some indirect modules, including Google's generated API definitions and
  platform support packages, publish only commit-based Go versions. Those are
  recorded in the module files; a pseudo-version alone does not identify an
  obsolete dependency.

Container tests use `mongo:9.0.9-resolute` and `redis:8.12.2-alpine`. The MongoDB
tests require a replica set for transactional behavior.

MongoDB server 9.0.4 was re-verified on 2026-10-19. It includes the upstream
[Ubuntu kernel compatibility fix](https://jira.mongodb.org/browse/SERVER-131779)
for the startup refusal observed with 9.0.2 on the hosted Docker runner.

Staticcheck v0.8.2 is built with the stable `golang.org/x/tools v0.54.0` importer
for Go 1.27.5 export-data support. `make tools` verifies both versions.

## Loom v1.15.0-alpha.4 adoption

[Loom v1.15.0-alpha.4](https://github.com/CaliLuke/loom/releases/tag/v1.15.0-alpha.4)
preserves numeric map keys in CLI examples and distinguishes adjacent large
integers when checking OpenAPI examples against enums. Use the matching CLI
to regenerate affected examples. If you submit URL-encoded forms to an
integer-keyed map, send one spelling per key. A request containing both
`1` and `01` now fails decoding.

## Loom v1.15.0-alpha.3 adoption

[Loom v1.15.0-alpha.3](https://github.com/CaliLuke/loom/releases/tag/v1.15.0-alpha.3)
keeps nested fields marked with `openapi:example=false` out of parent OpenAPI
examples. Use the matching CLI when regenerating and review the example changes
if your design suppresses examples on nested fields.

## Loom v1.15.0-alpha.2 adoption

[Loom v1.15.0-alpha.2](https://github.com/CaliLuke/loom/releases/tag/v1.15.0-alpha.2)
collects the runtime import when an `Any` value renders as `loom.JSONValue`.
Regenerate affected tool packages with the matching CLI if they have missing
or unused imports. Loom-MCP now uses the collector directly.

## Loom v1.15.0-alpha.1 adoption

This [Loom prerelease](https://github.com/CaliLuke/loom/releases/tag/v1.15.0-alpha.1)
upgrades Selvedge to v0.9.0. Applications moving from Loom v1.14.0 can keep
their existing designs and generated code.

Selvedge applies migration `20261214000000` to SQLite and PostgreSQL at startup
by default. Allow time for a one-time count of existing workflow history.
If you manage migrations externally, apply the
[SQL migrations for your database](https://github.com/CaliLuke/selvedge/tree/v0.9.0/internal/migrations/sql)
in order through `20261214000000` before starting the upgraded application.

## Loom v1.14.0 adoption

Regenerate with the v1.14.0 CLI. Use protoc 37.0 for gRPC generation and Redis
8.12.2 with Pulse. If your application uses Loom's HTTP or gRPC telemetry, check
span names, metric names and units, and OTLP endpoint settings against the
[Loom v1.14.0 release notes](https://github.com/CaliLuke/loom/releases/tag/v1.14.0).

## Loom v1.13.0 adoption

Pulse and the registry use the upstream Redis client. Update client construction,
custom hooks and any code that passes Redis types to Pulse or the registry to
import `github.com/redis/go-redis/v9`. Upgrade Loom and those imports together,
then run `go mod tidy` and regenerate. The upstream release includes the
[`WithTimeout` hook inheritance fix](https://github.com/redis/go-redis/issues/4094)
that the fork supplied. See the
[Loom v1.13.0 release](https://github.com/CaliLuke/loom/releases/tag/v1.13.0).

## Loom alpha.10 migration

Regenerate service, client, and server code together. Custom String conversions
can return errors, and generated defaults now distinguish absent values from
explicit zero and empty values. Tool adapter transforms that can fail now return
`(value, error)`; callers must handle that error. Infallible transform signatures
remain unchanged. Generated providers reject failed payload conversions before
calling the service and reject failed result or server-data conversions before
publication. Nested validation retains the full field path.

This historical release moved Pulse client and registry APIs to
`github.com/CaliLuke/go-redis/v9`. Loom v1.13.0 returns them to the upstream module.

Pulse sink-group filters and pool protocol 4 require coordinated migration of
existing deployments. Follow the [Pulse migration guide](https://github.com/CaliLuke/loom/blob/v1.10.0-alpha.10/docs/pulse.md)
before changing Redis state or mixing participants from different versions.

Close active Pulse sinks before intentionally destroying shared streams; active
sinks repair missing consumer groups. Transport validation messages are sanitized;
inspect the typed error name and status instead of parsing diagnostic text.

Authored MCP SDK retry-validation errors explicitly own their public repair messages under
Loom's error contract. Custom invalid-input errors need `LoomErrorName` or a safe
error remedy to expose repair text; the marker alone does not publish diagnostics.
Wrapped serialization failures retain private diagnostics only in the original error.

## Loom alpha.12 Pulse membership migration

Pulse sink membership version 2 records consumer keepalive state atomically with
membership. It rejects persisted version 1 membership records because they
cannot safely bind freshness to cleanup. Restarting with alpha.12 does not
migrate those records.

Before upgrading any process that reads or writes affected Pulse streams, stop
all older processes. To preserve stream entries, copy them to a fresh stream and
create new sink groups there. Consumer groups, cursors, and pending-entry
ownership are not copied, so new groups may redeliver copied entries; preserve
required progress with application checkpoints or idempotent processing. For an
intentional destructive reset, use `Stream.Destroy` before recreating the stream.
Do not mix old and new binaries. See the [alpha.12 Pulse migration guidance](https://github.com/CaliLuke/loom/blob/v1.10.0-alpha.12/docs/pulse.md#streams-readers-and-sinks).

## Loom alpha.13 adoption

Regenerate service, client, and server code together. This release fixes HTTP
response validator discovery for untagged unions. Status-derived custom error
names require explicit `ErrorNameFromStatus()` in the HTTP error response DSL;
existing designs retain their authored error identity and required-header rules.

## Loom alpha.14 shared payload codecs

Regenerate MCP adapters and agent tool codecs together. MCP arguments now use
Loom transport types and conversion plans, so nested defaults apply only to
absent values. Supplied zero, false, empty collections and allowed nulls retain
their meaning. Required fields remain required even when they declare defaults.
Tagged and untagged tool unions use Loom’s shared JSON codecs and branch
validation; ambiguous or unmatched untagged values are rejected.

## Loom alpha.15 typed activities

The engine activity types now use Loom's shared `execution` contracts. Agent
activity defaults remain in this module; workflow orchestration and backend
lifecycles retain their existing owners. See the [runtime activity API](runtime.md)
for typed registration and execution. The release also selects pgx v5.11.0.

## Loom alpha.16 compiler improvements

Regenerate service, client, and server code together. This release reuses
immutable compiler analysis and bounds concurrent file rendering. Existing
consumer APIs remain unchanged. See the [alpha.16 release notes](https://github.com/CaliLuke/loom/releases/tag/v1.10.0-alpha.16).

## Loom v1.12.0 stable adoption

The previous baseline was `v1.12.0` (commit `bd761923c`). Generated loom-mcp
code is unchanged apart from the recorded Loom version; regenerate to refresh
`gen/loom.json`. Since v1.10.0, Loom adds the `slogbridge` OpenTelemetry handler
and removes `logrusbridge` (v1.11.0), fixes `loom vet` HTTP error-contract false
positives (v1.10.1), and adds `admission.KeyedRate`, custom `RateLimit`
rejection responders, and OTLP gRPC and endpoint-URL options in
`observability/otel.New` (v1.12.0). Loom-MCP itself uses none of these
packages. Applications that import them directly must review the breaking
changes: `logrusbridge` and the `server-error-fault` vet rule are removed, nil
`Propagators` now means the global propagator rather than W3C TraceContext,
`loomotel.New` always sets the global propagator and rejects endpoints with a
scheme or path, and named HTTP client spans are renamed. See the
[v1.10.1](https://github.com/CaliLuke/loom/releases/tag/v1.10.1),
[v1.11.0](https://github.com/CaliLuke/loom/releases/tag/v1.11.0), and
[v1.12.0](https://github.com/CaliLuke/loom/releases/tag/v1.12.0) release notes.

## Loom v1.10.0 stable adoption

The previous baseline was `v1.10.0` (commit `71810f706`). Regenerate services,
clients, and servers together. Since alpha.30, Loom reduces generator memory
costs and refreshes its dependencies, including pgx v5.13.0 and the corrected
libopenapi header-example API. See the
[stable release notes](https://github.com/CaliLuke/loom/releases/tag/v1.10.0).

The framework refresh also updates OpenAI, AWS Bedrock, Temporal, Google auth,
OAuth2, Go support libraries, and Docker client dependencies. The MCP SDK snapshot
adds session-specific list-change notifications and tightens MCP parameter-header
validation. Temporal status queries use the supported `DescribeWorkflow` API
and map its raw response through the existing lifecycle rules. Existing runtime
contracts remain unchanged.

The progressive-discovery benchmark's Python and SchemaRouter lock remains
frozen with its recorded comparison results. It is an experiment reproduction
environment, not a runtime dependency. The MCP specification submodule likewise
remains the reference snapshot for implemented protocol behavior.

## Loom alpha.30 adoption

The previous baseline was `v1.10.0-alpha.30` (commit `453ea0b5`). Regenerate
service, client, and server code together. Since alpha.28, Loom preserves inherited
required fields in OpenAPI projections, completes result declarations before
localization, retains object openness in result views, and validates declaration
metadata and examples independently of their use. Applied OpenAPI view selections
are consumed so they cannot trigger recursive projection. See the
[release comparison](https://github.com/CaliLuke/loom/compare/v1.10.0-alpha.28...v1.10.0-alpha.30).

The dependency refresh also adopts OpenAI Go v3.97.0 and its current JSON helper
dependencies. Its new scheduling APIs do not change the existing Responses
provider integration. Other active dependency and tool pins were rechecked
against published module versions, upstream releases, and official image manifests.

## Loom alpha.28 adoption

The previous baseline was `v1.10.0-alpha.28` (commit `f6c17e1f`). Regenerate
service, client, and server code together. This release adds status-selected
HTTP responses and SSE handshake metadata, expands OpenAPI imports, and corrects
response presence and integer storage conversions. Review generated client
signatures when upgrading. Custom union renderer integrations must supply branch
method and field names from `unionnames.Resolve`; the MCP adapter follows this
contract. Tool `Args` and `Return` customization callbacks execute once and
materialize occurrence-local `Required` fields on their private named type,
without changing the shared type used by other tools or results. Its module
graph also selects Selvedge v0.8.1,
pgx v5.12.0, gRPC v1.85.0, SQLite v1.61.1, and upstream go-sse v0.12.0. See the
[release notes](https://github.com/CaliLuke/loom/releases/tag/v1.10.0-alpha.28).

The new Loom `execution/selvedge` producer and worker roles provide typed job
submission and lookup, but do not expose signals, queries, cancellation, child
workflows, or application transactions. The agent engine retains its native App
integration because it requires those facilities. New HTTP response selectors,
SSE handshake metadata, and OpenAPI import APIs are available through the pinned
Loom release; they do not require new MCP protocol surfaces.

The frozen discovery comparison under `integration_tests/fixtures/assistant/discoverybench`
retains its original Python lockfile and competitor revision so recorded results
remain reproducible. Go, Protobuf tools, and the current GitHub Actions major
references were checked and already select current releases.

## Loom alpha.22 adoption

The previous baseline was `v1.10.0-alpha.22` (commit `6a1229f9`). Regenerate
service, client, and server code together. This release preserves distinct HTTP
media contracts with typed variants and ordered OpenAPI schema examples. See the
[release comparison](https://github.com/CaliLuke/loom/compare/v1.10.0-alpha.21...v1.10.0-alpha.22).

## Loom alpha.21 adoption

The previous baseline was `v1.10.0-alpha.21` (commit `73762ebc`). Regenerate
service, client, and server code together. Since alpha.16, Loom has corrected
optional collection and nullable enum validation, expanded untagged union
support, and preserved independent security scope contracts. The upgrade also
updates the indirect libopenapi dependency. See the
[release comparison](https://github.com/CaliLuke/loom/compare/v1.10.0-alpha.16...v1.10.0-alpha.21).

## Selvedge v0.7.0 adoption

Selvedge now uses the published v0.7.0 release instead of a development commit.
It requires Go 1.27.3 and a fresh database; earlier development schemas have no
automatic migration. Finish existing runs before switching databases. See the
[Selvedge runtime notes](runtime.md) for tracing and
history compatibility details.

## Model-provider SDK update set

The 2026-10-20 update covers every model-provider SDK imported by this module:
OpenAI, Anthropic, Google GenAI (Gemini and Vertex), and Bedrock with its AWS core
and Smithy dependencies. Root, fixture, longrun, and quickstart module pins move
together. Codex, Ollama, and the model gateway use direct transports rather than
separate provider SDKs; their contract tests remain part of the same provider run.
Google auth and OAuth2 were checked and already use their latest releases.
A final check on 2026-10-21 picked up OpenAI v3.84.0, published during verification;
all other provider versions remained current.

Release sources: [OpenAI v3.84.0](https://github.com/openai/openai-go/releases/tag/v3.84.0),
[Anthropic v1.84.0](https://github.com/anthropics/anthropic-sdk-go/releases/tag/v1.84.0),
[Google GenAI v1.75.0](https://github.com/googleapis/go-genai/releases/tag/v1.75.0),
and [AWS releases](https://github.com/aws/aws-sdk-go-v2/releases).
Individual AWS module versions are resolved from published Go module metadata.

Google GenAI 1.75 enables automatic continuation by default. The adapter disables
that SDK loop for both Gemini and Vertex so its existing request budget, output
validation, and per-hop usage accounting remain authoritative. Transport-level
regressions exercise limits zero, one, and three with the real SDK. This adopts
the fix reviewed in [PR #370](https://github.com/CaliLuke/loom-mcp/pull/370).
