package codegen_test

import (
	"encoding/json/v2"
	"strings"
	"testing"

	codegen "github.com/CaliLuke/loom-mcp/v2/codegen/agent"
	"github.com/CaliLuke/loom-mcp/v2/codegen/testhelpers"
	. "github.com/CaliLuke/loom-mcp/v2/dsl"
	agentsExpr "github.com/CaliLuke/loom-mcp/v2/expr/agent"
	goadsl "github.com/CaliLuke/loom/dsl"
	"github.com/CaliLuke/loom/eval"
	goaexpr "github.com/CaliLuke/loom/expr"
	"github.com/stretchr/testify/require"
)

func TestBuildToolSpecsData_DeterministicRefs(t *testing.T) {
	design := func() {
		goadsl.API("alpha", func() {})
		// Define a user type at API scope.
		var Doc = goadsl.Type("Doc", func() {
			goadsl.Attribute("id", goadsl.String, "ID")
			goadsl.Attribute("title", goadsl.String, "Title")
			goadsl.Required("id", "title")
		})

		goadsl.Service("alpha", func() {
			Agent("scribe", "Doc helper", func() {
				Use("summarize", func() {
					Tool("summarize_doc", "Summarize a document", func() {
						// Use the user type directly as top-level payload/result.
						Args(Doc)
						Return(Doc)
					})
				})
			})
		})
	}

	render := func() map[string]string {
		files := testhelpers.BuildAndGenerate(t, design)
		contents := make(map[string]string)
		for _, name := range []string{"types.go", "codecs.go", "specs.go"} {
			contents[name] = testhelpers.FileContent(t, files, "gen/alpha/toolsets/summarize/"+name)
		}
		return contents
	}
	first := render()
	require.Equal(t, first, render())
	require.Contains(t, first["types.go"], "SummarizeDocPayload = struct {")
	require.Contains(t, first["types.go"], "SummarizeDocResult = struct {")
	require.Contains(t, first["codecs.go"], "tools.TypedTool[*SummarizeDocPayload, *SummarizeDocResult]")
	specs := first["specs.go"]
	require.Contains(t, specs, `Payload: tools.TypeSpec{Name: "SummarizeDocPayload"`)
	require.Contains(t, specs, `Result: tools.TypeSpec{Name: "SummarizeDocResult"`)
}

// Extend fields in tool shapes must be materialized before type/spec generation.
func TestBuildToolSpecsData_ExtendFieldsMaterialized(t *testing.T) {
	testhelpers.SetupEvalRoots(t)

	design := func() {
		goadsl.API("alpha", func() {})

		var Base = goadsl.Type("Base", func() {
			goadsl.Attribute("from_base", goadsl.String, "Inherited field")
			goadsl.Required("from_base")
		})

		var Extended = goadsl.Type("Extended", func() {
			goadsl.Extend(Base)
			goadsl.Attribute("own", goadsl.String, "Extended field")
			goadsl.Required("own")
		})

		goadsl.Service("alpha", func() {
			Agent("scribe", "Extend regression checker", func() {
				Use("docs", func() {
					Tool("emit", "Emit an extended type", func() {
						Args(goadsl.String)
						Return(Extended)
					})
				})
			})
		})
	}
	require.True(t, eval.Execute(design, nil), eval.Context.Error())
	require.NoError(t, eval.RunDSL())

	data, err := codegen.BuildDataForTest("github.com/CaliLuke/loom-mcp/v2", []eval.Root{goaexpr.Root, agentsExpr.Root})
	require.NoError(t, err)
	require.NotNil(t, data)
	require.Len(t, data.Services, 1)

	ag := data.Services[0].Agents[0]
	specs, err := codegen.BuildToolSpecsDataForTest(ag)
	require.NoError(t, err)
	require.NotNil(t, specs)

	schemas := codegen.CollectTypeSchemasForTest(specs)
	var resultSchema []byte
	for name, schema := range schemas {
		if strings.HasSuffix(name, "EmitResult") {
			resultSchema = schema
			break
		}
	}
	require.NotEmpty(t, resultSchema, "expected generated emit result schema")

	var decoded map[string]any
	require.NoError(t, json.Unmarshal(resultSchema, &decoded))
	props, ok := decoded["properties"].(map[string]any)
	require.True(t, ok, "result schema must define properties")
	require.Contains(t, props, "from_base", "extended base field must be present in schema")
	require.Contains(t, props, "own", "direct field must be present in schema")

	required, ok := decoded["required"].([]any)
	require.True(t, ok, "result schema must define required fields")
	require.Contains(t, required, "from_base", "extended base field must be required")
	require.Contains(t, required, "own", "direct field must be required")
}
