package codegen_test

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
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

// TestToolSchemasJSONEmitted verifies that tool_schemas.json is emitted for
// agents and that its structure matches the documented format.
func TestToolSchemasJSONEmitted(t *testing.T) {
	testhelpers.SetupEvalRoots(t)

	design := func() {
		goadsl.API("orchestrator", func() {})
		var Ask = goadsl.Type("Ask", func() {
			goadsl.Attribute("question", goadsl.String, "Question")
			goadsl.Required("question")
		})
		var Answer = goadsl.Type("Answer", func() {
			goadsl.Attribute("text", goadsl.String, "Answer text")
			goadsl.Required("text")
		})

		goadsl.Service("orchestrator", func() {
			Agent("chat", "Friendly Q&A agent", func() {
				Use("helpers", func() {
					Tool("answer", "Answer a simple question", func() {
						Args(Ask)
						Return(Answer)
					})
				})
			})
		})
	}
	require.True(t, eval.Execute(design, nil), eval.Context.Error())
	require.NoError(t, eval.RunDSL())

	files, err := codegen.Generate("example.com/assistant", []eval.Root{goaexpr.Root, agentsExpr.Root}, nil)
	require.NoError(t, err)

	payload := testhelpers.FileContent(t, files, "gen/orchestrator/agents/chat/specs/tool_schemas.json")

	var doc struct {
		Tools []struct {
			ID      string `json:"id"`
			Service string `json:"service"`
			Toolset string `json:"toolset"`
			Title   string `json:"title"`
			Payload *struct {
				Name   string         `json:"name"`
				Schema jsontext.Value `json:"schema"`
			} `json:"payload"`
			Result *struct {
				Name   string         `json:"name"`
				Schema jsontext.Value `json:"schema"`
			} `json:"result"`
		} `json:"tools"`
	}
	require.NoError(t, json.Unmarshal([]byte(payload), &doc))
	require.Len(t, doc.Tools, 1)

	tool := doc.Tools[0]
	require.Equal(t, "helpers.answer", tool.ID)
	require.Equal(t, "orchestrator", tool.Service)
	require.Equal(t, "orchestrator.helpers", tool.Toolset)
	require.Equal(t, "Answer", tool.Title)
	require.NotNil(t, tool.Payload)
	require.NotNil(t, tool.Result)
	require.NotEmpty(t, tool.Payload.Name)
	require.NotEmpty(t, tool.Result.Name)
	require.NotEmpty(t, tool.Payload.Schema)
	require.NotEmpty(t, tool.Result.Schema)
}

// TestServiceToolsetCrossServiceBindTo verifies cross-service BindTo uses the
// target service package for method payload/result references in generator data
// (used by executor-first registrations and transforms).
func TestServiceToolsetCrossServiceBindTo(t *testing.T) {
	testhelpers.SetupEvalRoots(t)

	design := func() {
		goadsl.API("multi", func() {})
		// Service B provides the bound method.
		goadsl.Service("bravo", func() {
			goadsl.Method("Lookup", func() {
				goadsl.Payload(func() {
					goadsl.Attribute("id", goadsl.String, "Identifier")
					goadsl.Required("id")
				})
				goadsl.Result(func() {
					goadsl.Attribute("ok", goadsl.Boolean, "OK")
					goadsl.Required("ok")
				})
			})
		})

		// Service A hosts the agent that binds to bravo.Lookup.
		goadsl.Service("alpha", func() {
			Agent("scribe", "Doc helper", func() {
				Use("lookup", func() {
					Tool("by_id", "Lookup by ID", func() {
						Args(goadsl.String)
						Return(goadsl.Boolean)
						BindTo("bravo", "Lookup")
					})
				})
			})
		})
	}
	require.True(t, eval.Execute(design, nil), eval.Context.Error())
	require.NoError(t, eval.RunDSL())

	// Verify generator data marks SourceService correctly for cross-service binding.
	data, err := codegen.BuildDataForTest("github.com/CaliLuke/loom-mcp/v2", []eval.Root{goaexpr.Root, agentsExpr.Root})
	require.NoError(t, err)
	require.NotNil(t, data)

	// Find the alpha.scribe agent and its toolset.
	var alphaSvc *codegen.ServiceAgentsData
	for _, s := range data.Services {
		if s.Service.Name == alphaServiceName {
			alphaSvc = s
			break
		}
	}
	require.NotNil(t, alphaSvc)
	require.NotEmpty(t, alphaSvc.Agents)
	ts := alphaSvc.Agents[0].UsedToolsets[0]
	require.Equal(t, "lookup", ts.Name)
	require.Equal(t, "bravo", ts.SourceService.PkgName, "cross-service binding should reference target service package")
}
