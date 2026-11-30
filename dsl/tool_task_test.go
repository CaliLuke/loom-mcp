package dsl_test

import (
	"testing"

	. "github.com/CaliLuke/loom-mcp/v2/dsl"
	mcpexpr "github.com/CaliLuke/loom-mcp/v2/expr/mcp"
	. "github.com/CaliLuke/loom/dsl"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMCPToolTaskOptions(t *testing.T) {
	cases := []struct {
		name string
		opts []func(*mcpexpr.ToolExpr)
		want *mcpexpr.ToolTaskExpr
	}{
		{name: "synchronous by default"},
		{name: "optional task", opts: []func(*mcpexpr.ToolExpr){ToolTask()}, want: &mcpexpr.ToolTaskExpr{}},
		{name: "required task", opts: []func(*mcpexpr.ToolExpr){ToolTask(TaskRequired())}, want: &mcpexpr.ToolTaskExpr{Required: true}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			runMCPDSL(t, func() {
				API("test", func() {})
				Service("jobs", func() {
					MCP("jobs", "1.0.0")
					Method("export", func() {
						Payload(func() {
							Attribute("id", String)
						})
						Result(String)
						args := []any{"Export a report"}
						for _, opt := range tc.opts {
							args = append(args, opt)
						}
						Tool("export", args...)
					})
				})
			})
			tools := mcpexpr.Root.MCPServers["jobs"].Tools
			require.Len(t, tools, 1)
			assert.Equal(t, tc.want, tools[0].Task)
		})
	}
}

func TestMCPToolTaskRejectsStreamingTools(t *testing.T) {
	message := runInvalidMCPDSL(t, func() {
		API("test", func() {})
		Service("jobs", func() {
			MCP("jobs", "1.0.0")
			Method("tail", func() {
				Payload(func() {
					Attribute("id", String)
				})
				StreamingResult(String)
				Tool("tail", "Tail a log", ToolTask())
			})
		})
	})
	assert.Contains(t, message, "ToolTask is invalid on streaming MCP tools")
}
