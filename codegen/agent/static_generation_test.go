package codegen_test

import (
	"go/parser"
	"go/token"
	"testing"

	"github.com/CaliLuke/loom-mcp/v2/codegen/testhelpers"
	. "github.com/CaliLuke/loom-mcp/v2/dsl"
	gcodegen "github.com/CaliLuke/loom/codegen"
	goadsl "github.com/CaliLuke/loom/dsl"
	"github.com/stretchr/testify/require"
)

// TestRegistryClientStaticURLPaths verifies that the generated registry client
// uses static URL path constants rather than runtime path joining.
func TestRegistryClientStaticURLPaths(t *testing.T) {
	design := func() {
		goadsl.API("static_url_test", func() {})

		testRegistry := Registry("test-registry", func() {
			goadsl.URL("https://registry.test.internal")
			APIVersion("v2")
		})

		registryTools := Toolset(FromRegistry(testRegistry, "test-tools"))

		goadsl.Service("static_url_test", func() {
			Agent("url-agent", "URL test agent", func() {
				Use(registryTools)
			})
		})
	}
	files := testhelpers.BuildAndGenerateWithPkg(t, "example.com/static_url", design)

	clientContent := testhelpers.FileContent(t, files, "gen/static_url_test/registry/test_registry/client.go")

	// Verify static URL path constants are generated with the correct API version
	require.Contains(t, clientContent, `pathToolsets = "/v2/toolsets"`,
		"pathToolsets should be a static constant with v2 API version")
	require.Contains(t, clientContent, `pathSearch = "/v2/search"`,
		"pathSearch should be a static constant with v2 API version")
	require.Contains(t, clientContent, `pathSemanticSearch = "/v2/search/semantic"`,
		"pathSemanticSearch should be a static constant with v2 API version")
	require.Contains(t, clientContent, `pathCapabilities = "/v2/capabilities"`,
		"pathCapabilities should be a static constant with v2 API version")

	// Verify methods use static path constants instead of url.JoinPath
	require.NotContains(t, clientContent, "url.JoinPath",
		"should not use url.JoinPath for static paths")

	// Verify methods use string concatenation with static paths
	require.Contains(t, clientContent, "c.endpoint + pathToolsets",
		"ListToolsets should use static path constant")
	require.Contains(t, clientContent, "c.endpoint + pathSearch",
		"Search should use static path constant")
}

// TestRegistryClientStaticEndpoint verifies that the registry endpoint is
// embedded as a static default value.
func TestRegistryClientStaticEndpoint(t *testing.T) {
	design := func() {
		goadsl.API("static_endpoint_test", func() {})

		corpRegistry := Registry("corp-registry", func() {
			goadsl.URL("https://registry.corp.internal")
		})

		registryTools := Toolset(FromRegistry(corpRegistry, "corp-tools"))

		goadsl.Service("static_endpoint_test", func() {
			Agent("endpoint-agent", "Endpoint test agent", func() {
				Use(registryTools)
			})
		})
	}
	files := testhelpers.BuildAndGenerateWithPkg(t, "example.com/static_endpoint", design)

	clientContent := testhelpers.FileContent(t, files, "gen/static_endpoint_test/registry/corp_registry/client.go")

	// Verify the endpoint is embedded as a static default in NewClient
	require.Contains(t, clientContent, `endpoint:   "https://registry.corp.internal"`,
		"endpoint should be a static default value")
}

func generateProviderDesign(t *testing.T) []*gcodegen.File {
	t.Helper()
	return generateCompileDesign(t, func() {
		goadsl.API("assistant", func() {})
		goadsl.Service("calc", func() {})
		search := func() {
			Tool("search", "Search for items", func() {
				Args(func() {
					goadsl.Attribute("query", goadsl.String)
					goadsl.Attribute("limit", goadsl.Int, func() { goadsl.Default(37) })
					goadsl.Required("query")
				})
				Return(goadsl.String)
			})
		}
		local := Toolset("query_tools", search)
		remote := Toolset(FromMCP("calc", "external"), search)
		goadsl.Service("assistant", func() {
			Agent("planner", "Search agent", func() {
				Use(local)
				Use(remote)
			})
		})
	})
}

func verifyStaticToolsets(t *testing.T, files []*gcodegen.File) {
	t.Helper()
	for _, dir := range []string{"gen/assistant/toolsets/query_tools/", "gen/calc/toolsets/external/"} {
		for _, name := range []string{"specs.go", "types.go", "codecs.go", "http/types.go", "http/validate.go"} {
			path := dir + name
			code := testhelpers.FileContent(t, files, path)
			file, err := parser.ParseFile(token.NewFileSet(), path, code, parser.ImportsOnly)
			require.NoError(t, err)
			for _, imp := range file.Imports {
				require.NotEqual(t, `"reflect"`, imp.Path.Value, path)
			}
		}
	}
}

const staticProviderRuntimeTest = `package fmcp_test

import (
	"encoding/json/v2"
	"testing"

	local "example.com/fmcp/gen/assistant/toolsets/query_tools"
	remote "example.com/fmcp/gen/calc/toolsets/external"
	"github.com/CaliLuke/loom-mcp/v2/runtime/agent/tools"
	"github.com/stretchr/testify/require"
)

func TestStaticProviders(t *testing.T) {
	a, ok := local.Spec(local.Search)
	require.True(t, ok)
	b, ok := remote.Spec(remote.Search)
	require.True(t, ok)
	require.Equal(t, "assistant", a.Service)
	require.Equal(t, "calc", b.Service)
	require.NotEqual(t, a.Name, b.Name)
	require.JSONEq(t, string(a.Payload.Schema), string(b.Payload.Schema))
	require.JSONEq(t, string(a.Result.Schema), string(b.Result.Schema))
	for _, spec := range []*tools.ToolSpec{a, b} {
		t.Run(string(spec.Name), func(t *testing.T) {
			_, err := spec.Payload.Codec.FromJSON([]byte("{}"))
			var validation interface{ Issues() []*tools.FieldIssue }
			require.ErrorAs(t, err, &validation)
			require.Len(t, validation.Issues(), 1)
			require.Equal(t, "query", validation.Issues()[0].Field)
			for _, tc := range []struct {
				in    string
				limit int
			}{
				{"{\"query\":\"abc\"}", 37},
				{"{\"query\":\"abc\",\"limit\":0}", 0},
			} {
				payload, err := spec.Payload.Codec.FromJSON([]byte(tc.in))
				require.NoError(t, err)
				encoded, err := spec.Payload.Codec.ToJSON(payload)
				require.NoError(t, err)
				var decoded map[string]any
				require.NoError(t, json.Unmarshal(encoded, &decoded))
				require.Equal(t, "abc", decoded["query"])
				require.Equal(t, float64(tc.limit), decoded["limit"])
			}
			result, err := spec.Result.Codec.FromJSON([]byte("\"ok\""))
			require.NoError(t, err)
			require.Equal(t, "ok", result)
		})
	}
}
`

const registryProviderRuntimeTest = `package fmcp_test

import (
	"context"
	"testing"

	registry "example.com/fmcp/gen/assistant/toolsets/data_tools"
	"github.com/stretchr/testify/require"
)

type discoveryClient struct{ t *testing.T }

func (c discoveryClient) GetToolset(_ context.Context, name string) (*registry.ToolsetSchema, error) {
	require.Equal(c.t, "data-tools", name)
	return &registry.ToolsetSchema{Name: name, Tools: []registry.ToolSchema{{
		Name: "search", Description: "Search for items",
		PayloadSchema: []byte("{\"type\":\"integer\"}"),
		ResultSchema:  []byte("{\"type\":\"string\"}"),
	}}}, nil
}

func TestDiscovery(t *testing.T) {
	_, err := registry.FreezeSpecs()
	require.Error(t, err)
	client := discoveryClient{t}
	require.NoError(t, registry.DiscoverAndPopulate(t.Context(), client))
	specs, err := registry.FreezeSpecs()
	require.NoError(t, err)
	require.Len(t, specs, 1)
	spec, ok := registry.Spec("search")
	require.True(t, ok)
	require.Equal(t, "Search for items", spec.Description)
	require.Equal(t, specs[0].Name, spec.Name)
	require.NoError(t, registry.ValidatePayload("search", float64(2)))
	require.Error(t, registry.ValidatePayload("search", "2"))
	require.NoError(t, registry.ValidateResult("search", "ok"))
	require.Error(t, registry.ValidateResult("search", float64(2)))
	require.Error(t, registry.DiscoverAndPopulate(t.Context(), client))
}
`
