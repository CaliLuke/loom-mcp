package skillsextension

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	mcplibrary "example.com/assistant/skills_extension/gen/mcp_library"
	mcpruntime "github.com/CaliLuke/loom-mcp/v2/runtime/mcp"
	"github.com/CaliLuke/loom-mcp/v2/runtime/mcp/sdkbridge"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// These tests validate the generated MCP server against the MCP Skills
// extension (io.modelcontextprotocol/skills, SEP-2640) with the official MCP
// Go SDK client. Custom extension methods are decoded from the raw JSON result
// so SDK decoding cannot hide wire mismatches.

type (
	listSkillsParams struct {
		mcp.ParamsBase
		Cursor string `json:"cursor,omitempty"`
	}

	uriParams struct {
		mcp.ParamsBase
		URI    string `json:"uri,omitempty"`
		Cursor string `json:"cursor,omitempty"`
	}

	rawResult struct {
		mcp.ResultBase
		Raw []byte
	}

	wireSkillResource struct {
		URI    string `json:"uri"`
		Digest string `json:"digest"`
		Size   int64  `json:"size"`
	}

	wireSkill struct {
		URI         string         `json:"uri"`
		Frontmatter map[string]any `json:"frontmatter"`
		Resources   any            `json:"resources"`
	}

	wireDirectoryEntry struct {
		URI      string `json:"uri"`
		Name     string `json:"name"`
		MimeType string `json:"mimeType"`
	}
)

const (
	skillsExtension       = "io.modelcontextprotocol/skills"
	methodSkillsList      = "skills/list"
	methodSkillsGet       = "skills/get"
	methodDirectoryRead   = "resources/directory/read"
	protocolLegacy        = "2025-11-25"
	protocolStateless     = "2026-07-28"
	codeInvalidParams     = -32602
	pdfSkillURI           = "skill://pdf-processing/SKILL.md"
	pdfPrefixSkillURI     = "skill://pdf/SKILL.md"
	refundsSkillURI       = "skill://refunds/SKILL.md"
	directoryMimeType     = "inode/directory"
	skillMarkdownMimeType = "text/markdown"
)

var protocolVersions = []string{protocolLegacy, protocolStateless}

func (r *rawResult) UnmarshalJSON(data []byte) error {
	r.Raw = append([]byte(nil), data...)
	return nil
}

func TestSkillsExtensionCapabilityNegotiation(t *testing.T) {
	for _, version := range protocolVersions {
		t.Run(version, func(t *testing.T) {
			session := connect(t, version, nil)
			ctx := testContext(t)

			caps := session.InitializeResult().Capabilities
			require.NotNil(t, caps, "%s: server returned no capabilities", version)
			assert.NotNil(t, caps.Resources, "%s: a server declaring %s MUST also declare resources", version, skillsExtension)
			assert.Equal(t, map[string]any{"directoryRead": true}, caps.Extensions[skillsExtension],
				"%s: capabilities.extensions[%q] must advertise directoryRead because the server implements %s", version, skillsExtension, methodDirectoryRead)

			if version == protocolStateless {
				discovered, err := session.Discover(ctx, nil)
				require.NoError(t, err, "server/discover failed")
				require.NotNil(t, discovered.Capabilities)
				assert.Equal(t, map[string]any{"directoryRead": true}, discovered.Capabilities.Extensions[skillsExtension],
					"server/discover must advertise %s", skillsExtension)
			}
		})
	}
}

func TestSkillsListReturnsCompleteManifests(t *testing.T) {
	for _, version := range protocolVersions {
		t.Run(version, func(t *testing.T) {
			session := connect(t, version, nil)
			ctx := testContext(t)

			raw := callRaw(t, ctx, session, methodSkillsList, &uriParams{})
			result := decodeObject(t, raw)
			assertCacheableComplete(t, methodSkillsList, result)
			assert.NotContains(t, result, "nextCursor", "a single page must not carry nextCursor")

			skills := decodeSkills(t, result["skills"])
			require.Len(t, skills, 3, "skills/list must list exactly the three skill directories; got %s", raw)
			assert.Equal(t, []string{pdfSkillURI, pdfPrefixSkillURI, refundsSkillURI}, []string{skills[0].URI, skills[1].URI, skills[2].URI})
			assertPDFSkillEntry(t, skills[0])
			assertRefundsSkillEntry(t, skills[2])

			again := callRaw(t, ctx, session, methodSkillsList, &uriParams{})
			assert.JSONEq(t, string(raw), string(again), "skills/list must be deterministic")
		})
	}
}

func TestSkillsListPaginates(t *testing.T) {
	session := connect(t, protocolStateless, &mcplibrary.SDKServerOptions{Server: &mcp.ServerOptions{PageSize: 1}})
	ctx := testContext(t)

	// skill://pdf-processing/SKILL.md sorts before skill://pdf/SKILL.md, while
	// the skill names sort the other way: pages must follow URI order.
	var seen []string
	cursor := ""
	for range 4 {
		result := decodeObject(t, callRaw(t, ctx, session, methodSkillsList, &uriParams{Cursor: cursor}))
		assertCacheableComplete(t, methodSkillsList, result)
		page := decodeSkills(t, result["skills"])
		require.Len(t, page, 1, "page size 1 must return one skill per page")
		seen = append(seen, page[0].URI)
		if page[0].URI == pdfSkillURI {
			assertPDFSkillEntry(t, page[0])
		}
		next, ok := result["nextCursor"].(string)
		if !ok {
			break
		}
		cursor = next
	}
	assert.Equal(t, []string{pdfSkillURI, pdfPrefixSkillURI, refundsSkillURI}, seen, "pagination must visit every skill exactly once")

	assertInvalidParams(t, callErr(ctx, session, methodSkillsList, &uriParams{Cursor: "not-a-cursor"}), "skills/list with an invalid cursor")
}

func TestSkillsGetReturnsOneEntry(t *testing.T) {
	for _, version := range protocolVersions {
		t.Run(version, func(t *testing.T) {
			session := connect(t, version, nil)
			ctx := testContext(t)

			listed := decodeSkills(t, decodeObject(t, callRaw(t, ctx, session, methodSkillsList, &uriParams{}))["skills"])
			for _, skill := range listed {
				result := decodeObject(t, callRaw(t, ctx, session, methodSkillsGet, &uriParams{URI: skill.URI}))
				assertCacheableComplete(t, methodSkillsGet, result)
				assert.NotContains(t, result, "nextCursor", "skills/get carries no pagination cursor")
				got := decodeSkill(t, result["skill"])
				assert.Equal(t, skill, got, "skills/get must return the same entry as skills/list for %s", skill.URI)
			}

			for name, params := range map[string]*uriParams{
				"unknown skill":        {URI: "skill://chargebacks/SKILL.md"},
				"supporting file":      {URI: "skill://pdf-processing/templates/invoice.md"},
				"skill directory":      {URI: "skill://pdf-processing"},
				"missing uri":          {},
				"non-skill directory":  {URI: "skill://not-a-skill/SKILL.md"},
				"path traversal":       {URI: "skill://pdf-processing/../refunds/SKILL.md"},
				"non-skill uri scheme": {URI: "file:///etc/passwd"},
			} {
				assertInvalidParams(t, callErr(ctx, session, methodSkillsGet, params), "skills/get "+name)
			}
		})
	}
}

func TestSkillFilesReadThroughResourcesRead(t *testing.T) {
	for _, version := range protocolVersions {
		t.Run(version, func(t *testing.T) {
			session := connect(t, version, nil)
			ctx := testContext(t)

			listed := decodeSkills(t, decodeObject(t, callRaw(t, ctx, session, methodSkillsList, &uriParams{}))["skills"])
			for _, skill := range listed {
				for _, resource := range skillResources(t, skill) {
					read, err := session.ReadResource(ctx, &mcp.ReadResourceParams{URI: resource.URI})
					require.NoError(t, err, "resources/read must serve listed skill file %s", resource.URI)
					require.Len(t, read.Contents, 1, "resources/read %s", resource.URI)
					content := read.Contents[0]
					assert.Equal(t, resource.URI, content.URI)
					data := []byte(content.Text)
					if content.Blob != nil {
						data = content.Blob
					}
					assert.Equal(t, resource.Size, int64(len(data)), "resources/read %s returned bytes whose size differs from the manifest", resource.URI)
					assert.Equal(t, resource.Digest, digest(data), "resources/read %s returned bytes whose digest differs from the manifest", resource.URI)
					if strings.HasSuffix(resource.URI, "/SKILL.md") {
						assert.Equal(t, skillMarkdownMimeType, content.MIMEType, "SKILL.md mimeType SHOULD be text/markdown")
					}
				}
			}

			stamp, err := session.ReadResource(ctx, &mcp.ReadResourceParams{URI: "skill://refunds/examples/stamp.png"})
			require.NoError(t, err)
			assert.Equal(t, "image/png", stamp.Contents[0].MIMEType)
			assert.NotNil(t, stamp.Contents[0].Blob, "binary skill files must be returned as blob content")

			for _, uri := range []string{
				"skill://pdf-processing/missing.md",
				"skill://pdf-processing/_manifest",
				"skill://pdf-processing/templates",
				"skill://pdf-processing/SKILL.md/x",
				"skill://pdf-processing/SKILL.md?x=1",
				"skill://chargebacks/SKILL.md",
			} {
				_, err := session.ReadResource(ctx, &mcp.ReadResourceParams{URI: uri})
				assertInvalidParams(t, err, "resources/read "+uri)
			}
		})
	}
}

func TestSkillResourcesList(t *testing.T) {
	session := connect(t, protocolStateless, nil)
	ctx := testContext(t)

	listed, err := session.ListResources(ctx, nil)
	require.NoError(t, err)
	byURI := make(map[string]*mcp.Resource, len(listed.Resources))
	for _, resource := range listed.Resources {
		byURI[resource.URI] = resource
		assert.False(t, strings.HasSuffix(resource.URI, "/_manifest"), "resources/list must not publish the removed _manifest resource %s", resource.URI)
	}
	pdf := byURI[pdfSkillURI]
	require.NotNil(t, pdf, "resources/list must include %s", pdfSkillURI)
	assert.Equal(t, "pdf-processing", pdf.Name, "SKILL.md resource name SHOULD be the frontmatter name")
	assert.Equal(t, "Extract, fill, and assemble PDF documents", pdf.Description, "SKILL.md resource description SHOULD be the frontmatter description")
	assert.Equal(t, skillMarkdownMimeType, pdf.MIMEType)
	require.NotNil(t, byURI[refundsSkillURI])
}

func TestResourcesDirectoryRead(t *testing.T) {
	for _, version := range protocolVersions {
		t.Run(version, func(t *testing.T) {
			session := connect(t, version, nil)
			ctx := testContext(t)

			cases := map[string][]wireDirectoryEntry{
				"skill://pdf-processing": {
					{URI: pdfSkillURI, Name: "SKILL.md", MimeType: skillMarkdownMimeType},
					{URI: "skill://pdf-processing/templates", Name: "templates", MimeType: directoryMimeType},
				},
				"skill://pdf-processing/templates": {
					{URI: "skill://pdf-processing/templates/%C3%A9t%C3%A9.md", Name: "été.md", MimeType: skillMarkdownMimeType},
					{URI: "skill://pdf-processing/templates/invoice.md", Name: "invoice.md", MimeType: skillMarkdownMimeType},
					{URI: "skill://pdf-processing/templates/purchase-order.md", Name: "purchase-order.md", MimeType: skillMarkdownMimeType},
					{URI: "skill://pdf-processing/templates/regional", Name: "regional", MimeType: directoryMimeType},
				},
				"skill://pdf-processing/templates/regional": {
					{URI: "skill://pdf-processing/templates/regional/eu.md", Name: "eu.md", MimeType: skillMarkdownMimeType},
				},
				"skill://refunds/examples": {
					{URI: "skill://refunds/examples/email.md", Name: "email.md", MimeType: skillMarkdownMimeType},
					{URI: "skill://refunds/examples/stamp.png", Name: "stamp.png", MimeType: "image/png"},
				},
			}
			for uri, want := range cases {
				result := decodeObject(t, callRaw(t, ctx, session, methodDirectoryRead, &uriParams{URI: uri}))
				assertCacheableComplete(t, methodDirectoryRead, result)
				assert.NotContains(t, result, "nextCursor")
				assert.ElementsMatch(t, want, decodeDirectory(t, result["resources"]), "%s %s must list exactly its direct children", methodDirectoryRead, uri)
			}

			for _, uri := range []string{
				pdfSkillURI,
				"skill://pdf-processing/SKILL.md/x",
				"skill://pdf-processing/missing",
				"skill://pdf-processing/templates/",
				"skill://not-a-skill",
				"skill://chargebacks",
				"skill://pdf-processing/../refunds",
			} {
				assertInvalidParams(t, callErr(ctx, session, methodDirectoryRead, &uriParams{URI: uri}), methodDirectoryRead+" "+uri)
			}
		})
	}
}

func TestResourcesDirectoryReadPaginates(t *testing.T) {
	session := connect(t, protocolStateless, &mcplibrary.SDKServerOptions{Server: &mcp.ServerOptions{PageSize: 1}})
	ctx := testContext(t)

	var seen []wireDirectoryEntry
	cursor := ""
	for range 5 {
		result := decodeObject(t, callRaw(t, ctx, session, methodDirectoryRead, &uriParams{URI: "skill://pdf-processing/templates", Cursor: cursor}))
		page := decodeDirectory(t, result["resources"])
		require.Len(t, page, 1, "page size 1 must return one child per page")
		seen = append(seen, page...)
		next, ok := result["nextCursor"].(string)
		if !ok {
			break
		}
		cursor = next
	}
	assert.Len(t, seen, 4, "pagination must visit every child exactly once")
	assert.Equal(t, "skill://pdf-processing/templates/%C3%A9t%C3%A9.md", seen[0].URI, "children page in URI order")
	assertInvalidParams(t, callErr(ctx, session, methodDirectoryRead, &uriParams{URI: "skill://pdf-processing/templates", Cursor: "not-a-cursor"}), "directory read with an invalid cursor")
}

func TestSkillsExtensionHonorsResourcePolicy(t *testing.T) {
	cases := map[string]*mcplibrary.SDKServerOptions{
		"server name deny": {Adapter: &mcplibrary.MCPAdapterOptions{DeniedResourceNames: []string{"refunds"}}},
		// Denying one directory of a skill hides the whole skill, so its
		// manifest never discloses denied files.
		"server file URI deny": {Adapter: &mcplibrary.MCPAdapterOptions{DeniedResourceURIs: []string{"skill://refunds/examples/"}}},
		"request name deny": {RequestContext: func(ctx context.Context, _ *http.Request) context.Context {
			return mcpruntime.WithDeniedResourceNames(ctx, "refunds")
		}},
	}
	for name, opts := range cases {
		t.Run(name, func(t *testing.T) {
			session := connect(t, protocolStateless, opts)
			ctx := testContext(t)

			skills := decodeSkills(t, decodeObject(t, callRaw(t, ctx, session, methodSkillsList, &uriParams{}))["skills"])
			uris := make([]string, 0, len(skills))
			for _, skill := range skills {
				uris = append(uris, skill.URI)
			}
			assert.Equal(t, []string{pdfSkillURI, pdfPrefixSkillURI}, uris, "a denied skill must not be listed")

			assertSameRejection(t, "skills/get",
				callErr(ctx, session, methodSkillsGet, &uriParams{URI: refundsSkillURI}),
				callErr(ctx, session, methodSkillsGet, &uriParams{URI: "skill://chargebacks/SKILL.md"}),
				strings.NewReplacer(refundsSkillURI, "<uri>"), strings.NewReplacer("skill://chargebacks/SKILL.md", "<uri>"))
			assertSameRejection(t, methodDirectoryRead,
				callErr(ctx, session, methodDirectoryRead, &uriParams{URI: "skill://refunds/examples"}),
				callErr(ctx, session, methodDirectoryRead, &uriParams{URI: "skill://chargebacks/examples"}),
				strings.NewReplacer("skill://refunds/examples", "<uri>"), strings.NewReplacer("skill://chargebacks/examples", "<uri>"))
			_, denied := session.ReadResource(ctx, &mcp.ReadResourceParams{URI: "skill://refunds/examples/email.md"})
			_, unknown := session.ReadResource(ctx, &mcp.ReadResourceParams{URI: "skill://chargebacks/examples/email.md"})
			assertSameRejection(t, "resources/read", denied, unknown,
				strings.NewReplacer("skill://refunds/examples/email.md", "<uri>"), strings.NewReplacer("skill://chargebacks/examples/email.md", "<uri>"))
		})
	}
}

// assertSameRejection checks that a denied and an unknown target fail with
// -32602 and the same message, apart from the URI each names.
func assertSameRejection(t *testing.T, operation string, denied, unknown error, deniedURI, unknownURI *strings.Replacer) {
	t.Helper()
	assertInvalidParams(t, denied, operation+" of a denied skill")
	assertInvalidParams(t, unknown, operation+" of an unknown skill")
	if denied != nil && unknown != nil {
		assert.Equal(t, unknownURI.Replace(unknown.Error()), deniedURI.Replace(denied.Error()), "%s must not reveal that a denied skill exists", operation)
	}
}

func assertPDFSkillEntry(t *testing.T, skill wireSkill) {
	t.Helper()
	assert.Equal(t, map[string]any{
		"name":        "pdf-processing",
		"description": "Extract, fill, and assemble PDF documents",
	}, skill.Frontmatter, "frontmatter must be the SKILL.md YAML frontmatter verbatim")
	// Digests and sizes are the published values from the SEP-2640 example.
	assert.ElementsMatch(t, []wireSkillResource{
		{URI: pdfSkillURI, Digest: "sha256:99b737495721155ece826d57521e2d66141ebdc1344a400487481ea2642ab19e", Size: 151},
		{URI: "skill://pdf-processing/templates/invoice.md", Digest: "sha256:61f4ea6d2c75fde1b4977219e7e3107d491c3c26aefb6686e84d6281c088d9ee", Size: 29},
		{URI: "skill://pdf-processing/templates/purchase-order.md", Digest: "sha256:f2ff774b1737ff3dec81c47946f9976f18a1a9f69dda0a81f22eabd95173c158", Size: 35},
		fileResource(t, "skill://pdf-processing/templates/regional/eu.md", "skills/pdf-processing/templates/regional/eu.md"),
		fileResource(t, "skill://pdf-processing/templates/%C3%A9t%C3%A9.md", "skills/pdf-processing/templates/été.md"),
	}, skillResources(t, skill), "resources must enumerate every skill file exactly once with its digest and size")
}

func assertRefundsSkillEntry(t *testing.T, skill wireSkill) {
	t.Helper()
	assert.Equal(t, map[string]any{
		"name":          "refunds",
		"description":   "Process customer refund requests per company policy",
		"license":       "Apache-2.0",
		"compatibility": "Requires access to the billing system",
		"allowed-tools": "billing_lookup billing_refund",
		"metadata":      map[string]any{"author": "example-org", "version": "1.0"},
	}, skill.Frontmatter, "frontmatter must pass every authored field through unchanged")
	assert.ElementsMatch(t, []wireSkillResource{
		fileResource(t, refundsSkillURI, "skills/refunds/SKILL.md"),
		fileResource(t, "skill://refunds/examples/email.md", "skills/refunds/examples/email.md"),
		fileResource(t, "skill://refunds/examples/stamp.png", "skills/refunds/examples/stamp.png"),
	}, skillResources(t, skill))
}

func assertCacheableComplete(t *testing.T, method string, result map[string]any) {
	t.Helper()
	assert.Equal(t, "complete", result["resultType"], "%s result must set resultType to complete", method)
	ttl, ok := result["ttlMs"].(float64)
	assert.True(t, ok && ttl >= 0, "%s result must carry a non-negative ttlMs; got %v", method, result["ttlMs"])
	assert.Contains(t, []any{"public", "private"}, result["cacheScope"], "%s result must carry cacheScope", method)
}

func assertInvalidParams(t *testing.T, err error, operation string) {
	t.Helper()
	var wireErr *jsonrpc.Error
	if !assert.True(t, errors.As(err, &wireErr), "%s must fail with a JSON-RPC error; got %v", operation, err) {
		return
	}
	assert.Equal(t, int64(codeInvalidParams), wireErr.Code, "%s must fail with -32602 (Invalid params); got %v", operation, err)
}

func connect(t *testing.T, protocolVersion string, opts *mcplibrary.SDKServerOptions) *mcp.ClientSession {
	t.Helper()
	if protocolVersion >= protocolStateless {
		// 2026-07-28 streamable HTTP is sessionless; the SDK negotiates it
		// only with a stateless server.
		if opts == nil {
			opts = &mcplibrary.SDKServerOptions{}
		}
		opts.StreamableHTTP = &sdkbridge.StreamableHTTPOptions{Stateless: true}
	}
	server, err := mcplibrary.NewSDKServer(struct{}{}, opts)
	require.NoError(t, err)
	httpServer := httptest.NewServer(server.Handler)
	t.Cleanup(httpServer.Close)

	client := mcp.NewClient(&mcp.Implementation{Name: "skills-extension-conformance", Version: "1.0.0"}, nil)
	require.NoError(t, mcp.AddSendingCustomMethod[*listSkillsParams, *rawResult](client, methodSkillsList))
	require.NoError(t, mcp.AddSendingCustomMethod[*uriParams, *rawResult](client, methodSkillsGet))
	require.NoError(t, mcp.AddSendingCustomMethod[*uriParams, *rawResult](client, methodDirectoryRead))
	session, err := client.Connect(testContext(t), &mcp.StreamableClientTransport{Endpoint: httpServer.URL}, &mcp.ClientSessionOptions{ProtocolVersion: protocolVersion})
	require.NoError(t, err)
	t.Cleanup(func() {
		assert.NoError(t, session.Close())
	})
	require.Equal(t, protocolVersion, session.InitializeResult().ProtocolVersion)
	return session
}

func callRaw(t *testing.T, ctx context.Context, session *mcp.ClientSession, method string, params *uriParams) []byte {
	t.Helper()
	result, err := call(ctx, session, method, params)
	require.NoError(t, err, "%s must succeed", method)
	return result.Raw
}

func callErr(ctx context.Context, session *mcp.ClientSession, method string, params *uriParams) error {
	_, err := call(ctx, session, method, params)
	return err
}

func call(ctx context.Context, session *mcp.ClientSession, method string, params *uriParams) (*rawResult, error) {
	if method == methodSkillsList {
		return mcp.CallCustomMethod[*listSkillsParams, *rawResult](ctx, session, method, &listSkillsParams{Cursor: params.Cursor})
	}
	return mcp.CallCustomMethod[*uriParams, *rawResult](ctx, session, method, params)
}

func decodeObject(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	var out map[string]any
	require.NoError(t, json.Unmarshal(raw, &out), "result must be a JSON object: %s", raw)
	return out
}

func decodeSkills(t *testing.T, value any) []wireSkill {
	t.Helper()
	var skills []wireSkill
	remarshal(t, value, &skills)
	return skills
}

func decodeSkill(t *testing.T, value any) wireSkill {
	t.Helper()
	var skill wireSkill
	remarshal(t, value, &skill)
	return skill
}

func decodeDirectory(t *testing.T, value any) []wireDirectoryEntry {
	t.Helper()
	require.NotNil(t, value, "directory result must carry a resources array")
	var entries []wireDirectoryEntry
	remarshal(t, value, &entries)
	return entries
}

func skillResources(t *testing.T, skill wireSkill) []wireSkillResource {
	t.Helper()
	_, isList := skill.Resources.([]any)
	require.True(t, isList, "%s resources must be a manifest array for a static skill; got %v", skill.URI, skill.Resources)
	var resources []wireSkillResource
	remarshal(t, skill.Resources, &resources)
	return resources
}

func remarshal(t *testing.T, value any, target any) {
	t.Helper()
	data, err := json.Marshal(value)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(data, target), "unexpected wire shape: %s", data)
}

func fileResource(t *testing.T, uri, path string) wireSkillResource {
	t.Helper()
	data, err := os.ReadFile(filepath.FromSlash(path))
	require.NoError(t, err)
	return wireSkillResource{URI: uri, Digest: digest(data), Size: int64(len(data))}
}

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func testContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	return ctx
}
