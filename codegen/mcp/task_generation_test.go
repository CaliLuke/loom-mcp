package codegen

import (
	"testing"

	mcpexpr "github.com/CaliLuke/loom-mcp/v2/expr/mcp"
	"github.com/CaliLuke/loom/eval"
	"github.com/CaliLuke/loom/expr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGenerateTaskBindingForToolTaskTools(t *testing.T) {
	restore := resetMCPCodegenState(t)
	defer restore()
	svc, methods := testService("jobs", "echo", "export", "archive")
	for _, method := range methods {
		method.Prepare()
		method.StreamingResult = nil
	}
	mcpexpr.Root.RegisterMCP(svc, &mcpexpr.MCPExpr{Name: "jobs", Version: "1.0.0", Tools: []*mcpexpr.ToolExpr{
		{Name: "echo", Description: "Echo", Method: methods["echo"]},
		{Name: "export", Description: "Export", Method: methods["export"], Task: &mcpexpr.ToolTaskExpr{}},
		{Name: "archive", Description: "Archive", Method: methods["archive"], Task: &mcpexpr.ToolTaskExpr{Required: true}},
	}})
	root := testRootExpr([]*expr.ServiceExpr{svc}, nil)
	files, err := Generate("example.com/jobs/gen", []eval.Root{root}, nil)
	require.NoError(t, err)
	sdk := renderGeneratedFile(t, findGeneratedFile(t, files, "gen/mcp_jobs/sdk_server.go"))
	compileMetadataModule(t, "example.com/jobs", root, files)

	assert.Contains(t, sdk, `Tasks *mcptasks.Options`)
	assert.Regexp(t, `bridgeOptions\.Tasks = opts\.Tasks\.Engine`, sdk, "the generated option reaches the bridge")
	assert.Regexp(t, `HasRequired:\s+true`, sdk)
	assert.Regexp(t, `Mode:\s+adapter\.sdkTaskMode`, sdk)
	assert.Regexp(t, `case "export":\s+return sdkbridge\.TaskModeOptional`, sdk)
	assert.Regexp(t, `case "archive":\s+return sdkbridge\.TaskModeRequired`, sdk)
	assert.NotRegexp(t, `case "echo"`, sdk, "synchronous tools resolve to TaskModeNone")
	assert.Contains(t, sdk, `a.callToolProxyTarget(arguments)`, "proxy calls resolve through the dispatch helper")
	assert.Contains(t, sdk, `a.isHiddenDirectToolName(name)`, "hidden direct calls resolve like dispatch")
}

func TestGenerateOmitsTaskBindingWithoutToolTaskTools(t *testing.T) {
	restore := resetMCPCodegenState(t)
	defer restore()
	svc, methods := testService("plain", "echo")
	methods["echo"].Prepare()
	methods["echo"].StreamingResult = nil
	mcpexpr.Root.RegisterMCP(svc, &mcpexpr.MCPExpr{Name: "plain", Version: "1.0.0", Tools: []*mcpexpr.ToolExpr{
		{Name: "echo", Description: "Echo", Method: methods["echo"]},
	}})
	root := testRootExpr([]*expr.ServiceExpr{svc}, nil)
	files, err := Generate("example.com/plain/gen", []eval.Root{root}, nil)
	require.NoError(t, err)
	sdk := renderGeneratedFile(t, findGeneratedFile(t, files, "gen/mcp_plain/sdk_server.go"))

	assert.NotContains(t, sdk, "mcptasks")
	assert.NotContains(t, sdk, "sdkTaskMode")
	assert.NotContains(t, sdk, "TaskBinding")
	assert.Contains(t, sdk, "func (a *MCPAdapter) sdkToolCall() sdkbridge.ToolCall")
}
