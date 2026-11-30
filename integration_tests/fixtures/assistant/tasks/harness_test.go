package tasksfixture

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	mcpjobs "example.com/assistant/tasks/gen/mcp_jobs"
	"github.com/CaliLuke/loom-mcp/v2/runtime/mcp/sdkbridge"
	mcptasks "github.com/CaliLuke/loom-mcp/v2/runtime/mcp/tasks"
	"github.com/CaliLuke/selvedge"
	"github.com/stretchr/testify/require"
)

const (
	tasksExtension   = "io.modelcontextprotocol/tasks"
	protocolVersion  = "2026-07-28"
	principalHeader  = "X-Fixture-Principal"
	testPollInterval = 25 * time.Millisecond
	// revokedPrincipal can create tasks, but its attempts cannot run.
	revokedPrincipal = "revoked"
)

type (
	// taskServer is one replica of the generated MCP server over a shared
	// Selvedge database.
	taskServer struct {
		url  string
		jobs *Jobs
		app  *selvedge.App
	}

	// rpcClient sends raw MCP 2026-07-28 JSON-RPC requests.
	rpcClient struct {
		t         *testing.T
		url       string
		principal string
		optIn     bool
		// version overrides the declared protocol version when set.
		version string
		nextID  atomic.Int64
	}

	rpcResponse struct {
		Result json.RawMessage `json:"result"`
		Error  *rpcError       `json:"error"`
	}

	rpcError struct {
		Code    int             `json:"code"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}

	wireTask struct {
		ResultType     string                     `json:"resultType"`
		TaskID         string                     `json:"taskId"`
		Status         string                     `json:"status"`
		StatusMessage  string                     `json:"statusMessage"`
		CreatedAt      string                     `json:"createdAt"`
		LastUpdatedAt  string                     `json:"lastUpdatedAt"`
		TTLMs          *int64                     `json:"ttlMs"`
		PollIntervalMs *int64                     `json:"pollIntervalMs"`
		Result         json.RawMessage            `json:"result"`
		Error          *rpcError                  `json:"error"`
		InputRequests  map[string]json.RawMessage `json:"inputRequests"`
	}
)

var requestStateKey = bytes.Repeat([]byte{7}, 32)

// newTaskDatabase returns a SQLite URL shared by every replica in one test.
func newTaskDatabase(t *testing.T) string {
	t.Helper()
	return "file:" + filepath.Join(t.TempDir(), "tasks.db")
}

// newTaskServer starts one generated server replica with tasks enabled.
func newTaskServer(t *testing.T, database string, ttl time.Duration) *taskServer {
	t.Helper()
	return newTaskServerWithSearch(t, database, ttl, nil)
}

// newTaskServerWithSearch starts a replica whose adapter enables progressive
// discovery when search is non-nil.
func newTaskServerWithSearch(t *testing.T, database string, ttl time.Duration, search *mcpjobs.ToolSearchOptions) *taskServer {
	t.Helper()
	jobs := NewJobs()
	app := selvedge.NewApp(
		selvedge.WithDatabase(database),
		selvedge.WithMaxPollInterval(testPollInterval),
		selvedge.WithActivityPollInterval(testPollInterval),
	)
	server, err := mcpjobs.NewSDKServer(jobs, &mcpjobs.SDKServerOptions{
		Adapter: &mcpjobs.MCPAdapterOptions{
			SessionPrincipal: Principal,
			ToolSearch:       search,
		},
		RequestContext: func(ctx context.Context, r *http.Request) context.Context {
			return WithPrincipal(ctx, r.Header.Get(principalHeader))
		},
		RequestStateKey: requestStateKey,
		StreamableHTTP:  &sdkbridge.StreamableHTTPOptions{Stateless: true, JSONResponse: true},
		Tasks: &mcptasks.Options{
			App:          app,
			TTL:          ttl,
			PollInterval: testPollInterval,
			AttemptContext: func(ctx context.Context, owner string) (context.Context, error) {
				if owner == revokedPrincipal {
					return nil, errors.New("principal revoked")
				}
				return WithPrincipal(ctx, owner), nil
			},
		},
	})
	require.NoError(t, err)
	require.NoError(t, app.Start(context.Background()))
	httpServer := httptest.NewServer(server.Handler)
	t.Cleanup(func() {
		httpServer.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		require.NoError(t, app.Shutdown(ctx))
	})
	return &taskServer{url: httpServer.URL, jobs: jobs, app: app}
}

// client returns a raw client for principal. optIn declares the tasks
// extension in every request's client capabilities.
func (s *taskServer) client(t *testing.T, principal string, optIn bool) *rpcClient {
	return &rpcClient{t: t, url: s.url, principal: principal, optIn: optIn}
}

// call sends one request. name is the Mcp-Name header value, if any.
func (c *rpcClient) call(method, name string, params map[string]any) rpcResponse {
	c.t.Helper()
	if params == nil {
		params = map[string]any{}
	}
	capabilities := map[string]any{"elicitation": map[string]any{"form": map[string]any{}}}
	if c.optIn {
		capabilities["extensions"] = map[string]any{tasksExtension: map[string]any{}}
	}
	version := protocolVersion
	if c.version != "" {
		version = c.version
	}
	params["_meta"] = map[string]any{
		"io.modelcontextprotocol/protocolVersion":    version,
		"io.modelcontextprotocol/clientInfo":         map[string]any{"name": "tasks-conformance", "version": "1.0.0"},
		"io.modelcontextprotocol/clientCapabilities": capabilities,
	}
	body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": c.nextID.Add(1), "method": method, "params": params})
	require.NoError(c.t, err)
	req, err := http.NewRequest(http.MethodPost, c.url, bytes.NewReader(body))
	require.NoError(c.t, err)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Mcp-Protocol-Version", version)
	req.Header.Set("Mcp-Method", method)
	if name != "" {
		req.Header.Set("Mcp-Name", name)
	}
	if c.principal != "" {
		req.Header.Set(principalHeader, c.principal)
	}
	resp, err := http.DefaultClient.Do(req)
	require.NoError(c.t, err)
	defer func() { require.NoError(c.t, resp.Body.Close()) }()
	data, err := io.ReadAll(resp.Body)
	require.NoError(c.t, err)
	var decoded rpcResponse
	require.NoErrorf(c.t, json.Unmarshal(data, &decoded), "%s: HTTP %d body %s", method, resp.StatusCode, data)
	return decoded
}

// callTool sends tools/call.
func (c *rpcClient) callTool(name string, arguments map[string]any) rpcResponse {
	c.t.Helper()
	return c.call("tools/call", name, map[string]any{"name": name, "arguments": arguments})
}

// taskMethod sends tasks/get, tasks/update or tasks/cancel.
func (c *rpcClient) taskMethod(method, taskID string, params map[string]any) rpcResponse {
	c.t.Helper()
	if params == nil {
		params = map[string]any{}
	}
	params["taskId"] = taskID
	return c.call(method, taskID, params)
}

// getTask sends tasks/get and decodes a successful response.
func (c *rpcClient) getTask(taskID string) wireTask {
	c.t.Helper()
	resp := c.taskMethod("tasks/get", taskID, nil)
	require.Nilf(c.t, resp.Error, "tasks/get %s: want a task, got error %+v", taskID, resp.Error)
	return decodeTask(c.t, resp.Result)
}

// waitStatus polls tasks/get until the task reaches status.
func (c *rpcClient) waitStatus(taskID, status string) wireTask {
	c.t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		task := c.getTask(taskID)
		if task.Status == status {
			return task
		}
		if time.Now().After(deadline) {
			c.t.Fatalf("tasks/get %s: want status %q, last status %q", taskID, status, task.Status)
		}
		time.Sleep(testPollInterval)
	}
}

func decodeTask(t *testing.T, raw json.RawMessage) wireTask {
	t.Helper()
	var task wireTask
	require.NoErrorf(t, json.Unmarshal(raw, &task), "decode task %s", raw)
	return task
}

func decodeObject(t *testing.T, raw json.RawMessage) map[string]any {
	t.Helper()
	var object map[string]any
	require.NoErrorf(t, json.Unmarshal(raw, &object), "decode object %s", raw)
	return object
}
