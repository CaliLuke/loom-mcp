package sdkbridge

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"testing"

	mcpruntime "github.com/CaliLuke/loom-mcp/v2/runtime/mcp"
	mcpskills "github.com/CaliLuke/loom-mcp/v2/runtime/mcp/skills"
	mcptasks "github.com/CaliLuke/loom-mcp/v2/runtime/mcp/tasks"
	"github.com/CaliLuke/selvedge"
	sdkjsonrpc "github.com/modelcontextprotocol/go-sdk/jsonrpc"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func testTaskBinding(required bool) *TaskBinding {
	return &TaskBinding{
		Mode: func(string, jsontext.Value) TaskMode {
			return TaskModeOptional
		},
		HasRequired: required,
		Call: func(context.Context, ToolRequest) (*mcpsdk.CallToolResult, error) {
			return &mcpsdk.CallToolResult{}, nil
		},
	}
}

func TestNewServerTaskConfiguration(t *testing.T) {
	cases := []struct {
		name       string
		binding    *TaskBinding
		options    *mcptasks.Options
		skills     bool
		wantErr    string
		advertised bool
	}{
		{name: "no task tools", options: &mcptasks.Options{App: selvedge.NewApp()}},
		{name: "optional tools without options stay synchronous", binding: testTaskBinding(false)},
		{name: "required tools need options", binding: testTaskBinding(true), wantErr: "MCP tools that require tasks need SDKServerOptions.Tasks"},
		{name: "options need an app", binding: testTaskBinding(false), options: &mcptasks.Options{}, wantErr: "MCP tasks require a Selvedge App"},
		{name: "configured tasks are advertised", binding: testTaskBinding(true), options: &mcptasks.Options{App: selvedge.NewApp()}, advertised: true},
		{name: "tasks and skills are advertised together", binding: testTaskBinding(true), options: &mcptasks.Options{App: selvedge.NewApp()}, skills: true, advertised: true},
		{name: "skills alone do not advertise tasks", options: &mcptasks.Options{App: selvedge.NewApp()}, skills: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			config := Config{
				CompatibilityVersion: CompatibilityVersion,
				Implementation:       mcpsdk.Implementation{Name: "tasks-" + tc.name, Version: "1.0.0"},
				Tasks:                tc.binding,
				Options:              Options{Tasks: taskFactory(tc.options)},
			}
			if tc.skills {
				config.Skills = &SkillsConfig{
					Sources: []mcpskills.Source{{Root: t.TempDir()}},
					Handler: func(context.Context, *mcpsdk.ReadResourceRequest) (*mcpsdk.ReadResourceResult, error) {
						return nil, nil
					},
				}
			}
			server, err := NewServer(config)
			if tc.wantErr != "" {
				require.EqualError(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			ct, st := mcpsdk.NewInMemoryTransports()
			ctx := context.Background()
			serverSession, err := server.SDK.Connect(ctx, st, nil)
			require.NoError(t, err)
			defer func() { assert.NoError(t, serverSession.Close()) }()
			session, err := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "client", Version: "1.0.0"}, nil).Connect(ctx, ct, nil)
			require.NoError(t, err)
			defer func() { assert.NoError(t, session.Close()) }()
			discovered, err := session.Discover(ctx, nil)
			require.NoError(t, err)
			_, ok := discovered.Capabilities.Extensions[mcpruntime.TasksExtensionID]
			assert.Equal(t, tc.advertised, ok, "the tasks extension is advertised only with configured task tools")
			_, ok = discovered.Capabilities.Extensions[SkillsExtensionID]
			assert.Equal(t, tc.skills, ok, "the skills extension is advertised only with configured skills")
			if tc.skills {
				assert.NotNil(t, discovered.Capabilities.Resources, "the skills extension keeps the resources capability")
			}
		})
	}
}

func taskFactory(options *mcptasks.Options) TaskEngineFactory {
	if options == nil {
		return nil
	}
	return options.Engine
}

func TestTaskDecision(t *testing.T) {
	cases := []struct {
		name    string
		mode    TaskMode
		optedIn bool
		retry   bool
		create  bool
		code    int64
	}{
		{name: "synchronous tool", mode: TaskModeNone, optedIn: true},
		{name: "optional without opt-in runs synchronously", mode: TaskModeOptional},
		{name: "optional with opt-in creates a task", mode: TaskModeOptional, optedIn: true, create: true},
		{name: "optional retry stays synchronous", mode: TaskModeOptional, optedIn: true, retry: true},
		{name: "required without opt-in", mode: TaskModeRequired, code: mcpsdk.CodeMissingRequiredClientCapabilities},
		{name: "required retry without opt-in", mode: TaskModeRequired, retry: true, code: mcpsdk.CodeMissingRequiredClientCapabilities},
		{name: "required retry with opt-in never runs synchronously", mode: TaskModeRequired, optedIn: true, retry: true, code: sdkjsonrpc.CodeInvalidParams},
		{name: "required with opt-in creates a task", mode: TaskModeRequired, optedIn: true, create: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			create, err := taskDecision(tc.mode, tc.optedIn, tc.retry)
			assert.Equal(t, tc.create, create)
			if tc.code == 0 {
				require.NoError(t, err)
				return
			}
			var rpcErr *sdkjsonrpc.Error
			require.ErrorAs(t, err, &rpcErr)
			assert.Equal(t, tc.code, rpcErr.Code)
		})
	}
}

func TestRequireTasksDeclared(t *testing.T) {
	cases := []struct {
		name string
		meta map[string]any
		ok   bool
	}{
		{name: "no capabilities", meta: map[string]any{mcpsdk.MetaKeyProtocolVersion: "2026-07-28"}},
		{name: "malformed capabilities", meta: map[string]any{mcpsdk.MetaKeyProtocolVersion: "2026-07-28", mcpsdk.MetaKeyClientCapabilities: "tasks"}},
		{name: "other extension", meta: map[string]any{mcpsdk.MetaKeyProtocolVersion: "2026-07-28", mcpsdk.MetaKeyClientCapabilities: map[string]any{"extensions": map[string]any{"example/other": map[string]any{}}}}},
		{name: "declared", meta: declaredMeta("2026-07-28"), ok: true},
		{name: "declared under an older protocol", meta: declaredMeta("2025-11-25")},
		{name: "declared without a protocol version", meta: map[string]any{mcpsdk.MetaKeyClientCapabilities: declaredMeta("")[mcpsdk.MetaKeyClientCapabilities]}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := requireTasksDeclared(tc.meta)
			if tc.ok {
				assert.NoError(t, err)
				return
			}
			var rpcErr *sdkjsonrpc.Error
			require.ErrorAs(t, err, &rpcErr)
			assert.Equal(t, int64(mcpsdk.CodeMissingRequiredClientCapabilities), rpcErr.Code)
			assert.JSONEq(t, `{"requiredCapabilities":{"extensions":{"io.modelcontextprotocol/tasks":{}}}}`, string(rpcErr.Data))
		})
	}
}

func declaredMeta(version string) map[string]any {
	return map[string]any{
		mcpsdk.MetaKeyProtocolVersion:    version,
		mcpsdk.MetaKeyClientCapabilities: map[string]any{"extensions": map[string]any{mcpruntime.TasksExtensionID: map[string]any{}}},
	}
}

func TestTaskLookupError(t *testing.T) {
	cases := []struct {
		name    string
		err     error
		code    int64
		message string
	}{
		{name: "not found", err: mcpruntime.ErrTaskNotFound, code: sdkjsonrpc.CodeInvalidParams, message: "Failed to retrieve task: Task not found"},
		{name: "expired", err: mcpruntime.ErrTaskExpired, code: sdkjsonrpc.CodeInvalidParams, message: "Failed to retrieve task: Task has expired"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var rpcErr *sdkjsonrpc.Error
			require.ErrorAs(t, taskLookupError(tc.err), &rpcErr)
			assert.Equal(t, tc.code, rpcErr.Code)
			assert.Equal(t, tc.message, rpcErr.Message)
		})
	}
	other := errors.New("storage unavailable")
	assert.Same(t, other, taskLookupError(other), "other errors keep their identity for JSON-RPC normalization")
}

func TestValidateTaskResponse(t *testing.T) {
	request := jsontext.Value(`{"method":"elicitation/create","params":{"message":"ok?"}}`)
	cases := []struct {
		name     string
		request  jsontext.Value
		response jsontext.Value
		ok       bool
	}{
		{name: "accept", request: request, response: jsontext.Value(`{"action":"accept","content":{"note":"x"}}`), ok: true},
		{name: "decline", request: request, response: jsontext.Value(`{"action":"decline"}`), ok: true},
		{name: "decline with content", request: request, response: jsontext.Value(`{"action":"decline","content":{"note":"x"}}`)},
		{name: "unknown action", request: request, response: jsontext.Value(`{"action":"maybe"}`)},
		{name: "not an object", request: request, response: jsontext.Value(`"yes"`)},
		{name: "sampling request", request: jsontext.Value(`{"method":"sampling/createMessage","params":{}}`), response: jsontext.Value(`{"action":"accept"}`)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateTaskResponse("k0", []byte(tc.request), []byte(tc.response))
			if tc.ok {
				assert.NoError(t, err)
				return
			}
			var rpcErr *sdkjsonrpc.Error
			require.ErrorAs(t, err, &rpcErr)
			assert.Equal(t, int64(sdkjsonrpc.CodeInvalidParams), rpcErr.Code)
		})
	}
}
