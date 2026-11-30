package tasksfixture

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	codeInvalidParams           = -32602
	codeInternalError           = -32603
	codeMissingRequiredCapacity = -32021
	ownerAlice                  = "alice"
	ownerBob                    = "bob"
)

// TestTasksExtensionAdvertisedInDiscover checks the server/discover capability
// of the MCP Tasks extension (SEP-2663).
func TestTasksExtensionAdvertisedInDiscover(t *testing.T) {
	server := newTaskServer(t, newTaskDatabase(t), time.Hour)
	resp := server.client(t, ownerAlice, true).call("server/discover", "", nil)
	require.Nil(t, resp.Error, "server/discover: want a result, got %+v", resp.Error)
	var result struct {
		Capabilities struct {
			Extensions map[string]json.RawMessage `json:"extensions"`
		} `json:"capabilities"`
	}
	require.NoError(t, json.Unmarshal(resp.Result, &result))
	advertised, ok := result.Capabilities.Extensions[tasksExtension]
	require.Truef(t, ok, "server/discover: want capabilities.extensions[%q], got %s", tasksExtension, resp.Result)
	assert.JSONEq(t, `{}`, string(advertised), "server/discover: the tasks extension settings must be an empty object")
}

// TestToolsCallWithoutOptInRunsSynchronously checks that a client that did not
// declare the extension never receives a task.
func TestToolsCallWithoutOptInRunsSynchronously(t *testing.T) {
	server := newTaskServer(t, newTaskDatabase(t), time.Hour)
	resp := server.client(t, ownerAlice, false).callTool("sum", map[string]any{"values": []int{1, 2, 3}})
	require.Nil(t, resp.Error, "tools/call sum without opt-in: want a CallToolResult, got %+v", resp.Error)
	result := decodeObject(t, resp.Result)
	assert.NotEqual(t, "task", result["resultType"], "tools/call without opt-in must not return a task")
	assert.Equal(t, map[string]any{"total": float64(6)}, result["structuredContent"])
}

// TestRequiredTaskToolRejectsClientWithoutOptIn checks -32021 for TaskRequired.
func TestRequiredTaskToolRejectsClientWithoutOptIn(t *testing.T) {
	server := newTaskServer(t, newTaskDatabase(t), time.Hour)
	resp := server.client(t, ownerAlice, false).callTool("archive", map[string]any{"prefix": "2026"})
	require.NotNil(t, resp.Error, "tools/call archive without opt-in: want -32021, got result %s", resp.Result)
	assert.Equal(t, codeMissingRequiredCapacity, resp.Error.Code)
	assert.JSONEq(t, `{"requiredCapabilities":{"extensions":{"io.modelcontextprotocol/tasks":{}}}}`, string(resp.Error.Data))
}

// TestNonTaskToolStaysSynchronousWithOptIn checks that only ToolTask tools
// return tasks.
func TestNonTaskToolStaysSynchronousWithOptIn(t *testing.T) {
	server := newTaskServer(t, newTaskDatabase(t), time.Hour)
	resp := server.client(t, ownerAlice, true).callTool("echo", map[string]any{"text": "hi"})
	require.Nil(t, resp.Error)
	result := decodeObject(t, resp.Result)
	assert.Equal(t, "complete", result["resultType"])
	assert.Equal(t, map[string]any{"text": "hi"}, result["structuredContent"])
}

// TestTaskLifecycleCompletes checks CreateTaskResult, durable creation,
// working, and the completed result.
func TestTaskLifecycleCompletes(t *testing.T) {
	server := newTaskServer(t, newTaskDatabase(t), time.Hour)
	client := server.client(t, ownerAlice, true)
	resp := client.callTool("sum", map[string]any{"values": []int{2, 3}, "gate": "complete"})
	require.Nil(t, resp.Error, "tools/call sum with opt-in: want CreateTaskResult, got %+v", resp.Error)
	created := decodeTask(t, resp.Result)
	assert.Equal(t, "task", created.ResultType)
	assert.GreaterOrEqual(t, len(created.TaskID), 22, "task IDs must carry at least 128 bits of entropy")
	assert.Equal(t, "working", created.Status)
	assertTimestamp(t, created.CreatedAt)
	assertTimestamp(t, created.LastUpdatedAt)
	require.NotNil(t, created.TTLMs)
	assert.Equal(t, int64(time.Hour/time.Millisecond), *created.TTLMs)
	require.NotNil(t, created.PollIntervalMs)
	assert.Equal(t, int64(testPollInterval/time.Millisecond), *created.PollIntervalMs)

	working := client.getTask(created.TaskID)
	assert.Equal(t, "complete", working.ResultType, "tasks/get must use resultType complete")
	assert.Equal(t, "working", working.Status)
	assert.Equal(t, created.CreatedAt, working.CreatedAt)

	waitStarted(t, client, created.TaskID, server.jobs.Started("complete"))
	server.jobs.Release("complete")
	completed := client.waitStatus(created.TaskID, "completed")
	assert.Equal(t, "complete", completed.ResultType)
	assert.Nil(t, completed.Error)
	assert.Empty(t, completed.InputRequests)
	result := decodeObject(t, completed.Result)
	assert.Equal(t, map[string]any{"total": float64(5)}, result["structuredContent"])
	assert.NotContains(t, result, "resultType", "the embedded CallToolResult is not a protocol result")
}

// TestTaskInputRequiredRoundTrip checks inputRequests and tasks/update.
func TestTaskInputRequiredRoundTrip(t *testing.T) {
	server := newTaskServer(t, newTaskDatabase(t), time.Hour)
	client := server.client(t, ownerAlice, true)
	resp := client.callTool("approve", map[string]any{"item": "invoice"})
	require.Nil(t, resp.Error)
	taskID := decodeTask(t, resp.Result).TaskID

	waiting := client.waitStatus(taskID, "input_required")
	require.Len(t, waiting.InputRequests, 1, "input_required must list every outstanding request")
	var key string
	var request struct {
		Method string         `json:"method"`
		Params map[string]any `json:"params"`
	}
	for k, raw := range waiting.InputRequests {
		key = k
		require.NoError(t, json.Unmarshal(raw, &request))
	}
	assert.Equal(t, "elicitation/create", request.Method)
	assert.Equal(t, "form", request.Params["mode"])
	assert.Equal(t, "Approve invoice?", request.Params["message"])

	ack := client.taskMethod("tasks/update", taskID, map[string]any{
		"inputResponses": map[string]any{"not-issued": map[string]any{"action": "accept", "content": map[string]any{}}},
	})
	require.Nil(t, ack.Error, "tasks/update must ignore keys that are not outstanding")
	assert.Equal(t, "input_required", client.getTask(taskID).Status)

	ack = client.taskMethod("tasks/update", taskID, map[string]any{
		"inputResponses": map[string]any{key: map[string]any{"action": "accept", "content": map[string]any{"note": "ok"}}},
	})
	require.Nil(t, ack.Error)
	assert.Equal(t, map[string]any{"resultType": "complete"}, withoutMeta(decodeObject(t, ack.Result)))

	completed := client.waitStatus(taskID, "completed")
	result := decodeObject(t, completed.Result)
	assert.Equal(t, map[string]any{"approved": true, "note": "ok"}, result["structuredContent"])
}

// TestTaskCancel checks cooperative cancellation and terminal stability.
func TestTaskCancel(t *testing.T) {
	server := newTaskServer(t, newTaskDatabase(t), time.Hour)
	client := server.client(t, ownerAlice, true)
	resp := client.callTool("sum", map[string]any{"values": []int{1}, "gate": "cancel"})
	require.Nil(t, resp.Error)
	taskID := decodeTask(t, resp.Result).TaskID
	waitStarted(t, client, taskID, server.jobs.Started("cancel"))

	ack := client.taskMethod("tasks/cancel", taskID, nil)
	require.Nil(t, ack.Error)
	assert.Equal(t, map[string]any{"resultType": "complete"}, withoutMeta(decodeObject(t, ack.Result)))
	cancelled := client.waitStatus(taskID, "cancelled")
	assert.Nil(t, cancelled.Result)
	assert.Nil(t, cancelled.Error)

	done := client.callTool("sum", map[string]any{"values": []int{4}})
	require.Nil(t, done.Error)
	doneID := decodeTask(t, done.Result).TaskID
	client.waitStatus(doneID, "completed")
	require.Nil(t, client.taskMethod("tasks/cancel", doneID, nil).Error, "cancelling a terminal task acknowledges")
	assert.Equal(t, "completed", client.getTask(doneID).Status, "a terminal status never changes")
}

// TestTaskFailsWithJSONRPCError checks the failed status and its error
// object, and that a tool error result is still completed.
func TestTaskFailsWithJSONRPCError(t *testing.T) {
	server := newTaskServer(t, newTaskDatabase(t), time.Hour)
	revoked := server.client(t, revokedPrincipal, true)
	resp := revoked.callTool("sum", map[string]any{"values": []int{1}})
	require.Nil(t, resp.Error)
	failed := revoked.waitStatus(decodeTask(t, resp.Result).TaskID, "failed")
	require.NotNil(t, failed.Error, "a failed task carries its JSON-RPC error")
	assert.Equal(t, codeInternalError, failed.Error.Code)
	assert.NotEmpty(t, failed.StatusMessage, "a failed task should explain the failure")
	assert.Nil(t, failed.Result)

	client := server.client(t, ownerAlice, true)
	resp = client.callTool("sum", map[string]any{"values": "not-a-list"})
	require.Nil(t, resp.Error)
	completed := client.waitStatus(decodeTask(t, resp.Result).TaskID, "completed")
	assert.Equal(t, true, decodeObject(t, completed.Result)["isError"], "a tool error result is a completed task")
}

// TestTaskOwnershipAndUnknownIDs checks authorization and -32602 lookups.
func TestTaskOwnershipAndUnknownIDs(t *testing.T) {
	server := newTaskServer(t, newTaskDatabase(t), time.Hour)
	alice := server.client(t, ownerAlice, true)
	resp := alice.callTool("archive", map[string]any{"prefix": "2026"})
	require.Nil(t, resp.Error)
	taskID := decodeTask(t, resp.Result).TaskID
	completed := alice.waitStatus(taskID, "completed")
	assert.Equal(t, map[string]any{"archived": float64(4)}, decodeObject(t, completed.Result)["structuredContent"])
	assert.Equal(t, []string{ownerAlice}, server.jobs.Owners(), "attempts run with the creating owner")

	bob := server.client(t, ownerBob, true)
	for _, method := range []string{"tasks/get", "tasks/update", "tasks/cancel"} {
		params := map[string]any{}
		if method == "tasks/update" {
			params["inputResponses"] = map[string]any{}
		}
		denied := bob.taskMethod(method, taskID, params)
		require.NotNilf(t, denied.Error, "%s by another principal must fail", method)
		assert.Equalf(t, codeInvalidParams, denied.Error.Code, "%s by another principal", method)
	}
	unknown := alice.taskMethod("tasks/get", "no-such-task", nil)
	require.NotNil(t, unknown.Error)
	assert.Equal(t, codeInvalidParams, unknown.Error.Code)

	undeclared := server.client(t, ownerAlice, false).taskMethod("tasks/get", taskID, nil)
	require.NotNil(t, undeclared.Error, "tasks/get without the extension declaration must fail")
	assert.Equal(t, codeMissingRequiredCapacity, undeclared.Error.Code)
}

// TestTaskSurvivesReplicaHandoff checks that the durable task is visible to
// another replica over the same database.
func TestTaskSurvivesReplicaHandoff(t *testing.T) {
	database := newTaskDatabase(t)
	first := newTaskServer(t, database, time.Hour)
	second := newTaskServer(t, database, time.Hour)
	resp := first.client(t, ownerAlice, true).callTool("sum", map[string]any{"values": []int{10, 20}})
	require.Nil(t, resp.Error)
	taskID := decodeTask(t, resp.Result).TaskID
	completed := second.client(t, ownerAlice, true).waitStatus(taskID, "completed")
	assert.Equal(t, map[string]any{"total": float64(30)}, decodeObject(t, completed.Result)["structuredContent"])
}

// TestTaskExpires checks that an expired task is reported as not found.
func TestTaskExpires(t *testing.T) {
	server := newTaskServer(t, newTaskDatabase(t), 300*time.Millisecond)
	client := server.client(t, ownerAlice, true)
	resp := client.callTool("approve", map[string]any{"item": "late"})
	require.Nil(t, resp.Error)
	created := decodeTask(t, resp.Result)
	require.NotNil(t, created.TTLMs)
	assert.Equal(t, int64(300), *created.TTLMs)
	time.Sleep(400 * time.Millisecond)
	expired := client.taskMethod("tasks/get", created.TaskID, nil)
	require.NotNil(t, expired.Error, "tasks/get after the TTL must fail")
	assert.Equal(t, codeInvalidParams, expired.Error.Code)
}

// waitStarted waits until a gated sum call runs, reporting the task state on timeout.
func waitStarted(t *testing.T, client *rpcClient, taskID string, started <-chan struct{}) {
	t.Helper()
	select {
	case <-started:
	case <-time.After(10 * time.Second):
		t.Fatalf("task %s attempt never started; tasks/get reports %+v", taskID, client.getTask(taskID))
	}
}

func assertTimestamp(t *testing.T, value string) {
	t.Helper()
	_, err := time.Parse(time.RFC3339Nano, value)
	assert.NoErrorf(t, err, "timestamp %q must be ISO 8601", value)
}

func withoutMeta(object map[string]any) map[string]any {
	delete(object, "_meta")
	return object
}
