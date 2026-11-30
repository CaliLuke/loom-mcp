package tasksfixture

import (
	"testing"
	"time"

	mcpjobs "example.com/assistant/tasks/gen/mcp_jobs"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestTaskMethodsRequireDeclaration checks -32021 on every tasks/* method.
func TestTaskMethodsRequireDeclaration(t *testing.T) {
	server := newTaskServer(t, newTaskDatabase(t), time.Hour)
	resp := server.client(t, ownerAlice, true).callTool("sum", map[string]any{"values": []int{1}})
	require.Nil(t, resp.Error)
	taskID := decodeTask(t, resp.Result).TaskID
	undeclared := server.client(t, ownerAlice, false)
	for _, method := range []string{"tasks/get", "tasks/update", "tasks/cancel"} {
		params := map[string]any{}
		if method == "tasks/update" {
			params["inputResponses"] = map[string]any{}
		}
		denied := undeclared.taskMethod(method, taskID, params)
		require.NotNilf(t, denied.Error, "%s without the extension declaration must fail", method)
		assert.Equalf(t, codeMissingRequiredCapacity, denied.Error.Code, "%s without the extension declaration", method)
	}
}

// TestTaskCancelWhileWaitingForInput checks that a waiting task cancels at once.
func TestTaskCancelWhileWaitingForInput(t *testing.T) {
	server := newTaskServer(t, newTaskDatabase(t), time.Hour)
	client := server.client(t, ownerAlice, true)
	resp := client.callTool("approve", map[string]any{"item": "draft"})
	require.Nil(t, resp.Error)
	taskID := decodeTask(t, resp.Result).TaskID
	client.waitStatus(taskID, "input_required")
	require.Nil(t, client.taskMethod("tasks/cancel", taskID, nil).Error)
	cancelled := client.getTask(taskID)
	assert.Equal(t, "cancelled", cancelled.Status, "a waiting task has no attempt to finish")
	assert.Empty(t, cancelled.InputRequests)
	client.waitStatus(taskID, "cancelled")
}

// TestTaskUpdateRejectsInvalidElicitationResponse checks -32602 and that the
// task keeps waiting.
func TestTaskUpdateRejectsInvalidElicitationResponse(t *testing.T) {
	server := newTaskServer(t, newTaskDatabase(t), time.Hour)
	client := server.client(t, ownerAlice, true)
	resp := client.callTool("approve", map[string]any{"item": "draft"})
	require.Nil(t, resp.Error)
	taskID := decodeTask(t, resp.Result).TaskID
	waiting := client.waitStatus(taskID, "input_required")
	var key string
	for k := range waiting.InputRequests {
		key = k
	}
	rejected := client.taskMethod("tasks/update", taskID, map[string]any{
		"inputResponses": map[string]any{key: map[string]any{"action": "maybe"}},
	})
	require.NotNil(t, rejected.Error, "an invalid elicitation action must fail tasks/update")
	assert.Equal(t, codeInvalidParams, rejected.Error.Code)
	assert.Equal(t, "input_required", client.getTask(taskID).Status)
}

// TestTaskToolWithRetryState checks that multi-round-trip retry fields keep a
// call synchronous, and that a TaskRequired tool never runs synchronously.
func TestTaskToolWithRetryState(t *testing.T) {
	server := newTaskServer(t, newTaskDatabase(t), time.Hour)
	client := server.client(t, ownerAlice, true)
	optional := client.call("tools/call", "sum", map[string]any{"name": "sum", "arguments": map[string]any{"values": []int{1}}, "requestState": "forged"})
	require.Nil(t, optional.Error, "retry fields keep an optional task tool on the synchronous path")
	assert.Equal(t, "complete", decodeObject(t, optional.Result)["resultType"], "a retry never creates a task")
	required := client.call("tools/call", "archive", map[string]any{"name": "archive", "arguments": map[string]any{"prefix": "x"}, "requestState": "forged"})
	require.NotNil(t, required.Error, "a TaskRequired tool never runs synchronously")
	assert.Equal(t, codeInvalidParams, required.Error.Code)
}

// TestOlderProtocolIgnoresTaskOptIn checks that the extension does not apply
// before protocol 2026-07-28.
func TestOlderProtocolIgnoresTaskOptIn(t *testing.T) {
	server := newTaskServer(t, newTaskDatabase(t), time.Hour)
	client := server.client(t, ownerAlice, true)
	client.version = "2025-11-25"
	resp := client.callTool("sum", map[string]any{"values": []int{2, 2}})
	require.Nil(t, resp.Error, "tools/call under 2025-11-25: want a synchronous result, got %+v", resp.Error)
	result := decodeObject(t, resp.Result)
	assert.NotEqual(t, "task", result["resultType"])
	assert.Equal(t, map[string]any{"total": float64(4)}, result["structuredContent"])
}

// TestProgressiveDiscoveryProxyResolvesTaskTools checks that call_tool
// resolves the proxied tool exactly as dispatch does.
func TestProgressiveDiscoveryProxyResolvesTaskTools(t *testing.T) {
	server := newTaskServerWithSearch(t, newTaskDatabase(t), time.Hour, &mcpjobs.ToolSearchOptions{})
	without := server.client(t, ownerAlice, false)
	untrimmed := without.callTool("call_tool", map[string]any{"name": " archive ", "arguments": map[string]any{"prefix": "x"}})
	require.NotNil(t, untrimmed.Error, "a TaskRequired tool behind call_tool must not run synchronously")
	assert.Equal(t, codeMissingRequiredCapacity, untrimmed.Error.Code)

	client := server.client(t, ownerAlice, true)
	resp := client.callTool("call_tool", map[string]any{"name": " sum", "arguments": map[string]any{"values": []int{3, 4}}})
	require.Nil(t, resp.Error)
	created := decodeTask(t, resp.Result)
	require.Equal(t, "task", created.ResultType, "call_tool to a ToolTask tool returns a task")
	completed := client.waitStatus(created.TaskID, "completed")
	assert.Contains(t, string(completed.Result), `"total":7`)

	hidden := client.callTool("archive", map[string]any{"prefix": "x"})
	require.NotNil(t, hidden.Error, "a direct call to a hidden tool is unknown, as in dispatch")
	assert.Equal(t, codeInvalidParams, hidden.Error.Code)
	invalid := without.callTool("call_tool", map[string]any{"name": "missing"})
	require.Nil(t, invalid.Error, "an unknown proxy target is a tool error result, as in dispatch")
	assert.Equal(t, true, decodeObject(t, invalid.Result)["isError"])
}
