package sdkbridge

import (
	"context"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"fmt"

	mcpruntime "github.com/CaliLuke/loom-mcp/v2/runtime/mcp"
	"github.com/CaliLuke/loom-mcp/v2/runtime/mcp/sdkclient"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type (
	// TaskMode says whether a tools/call may or must run as an MCP task.
	TaskMode int

	// TaskEngineFactory builds the task engine of the server named serverName.
	// runtime/mcp/tasks.Options.Engine provides the durable implementation;
	// sdkbridge itself depends only on mcpruntime.TaskEngine.
	TaskEngineFactory func(serverName string, attempt mcpruntime.TaskAttempt) (mcpruntime.TaskEngine, error)

	// TaskBinding describes the generated task-capable tools of a server.
	TaskBinding struct {
		// Mode returns the task mode of a tools/call. It resolves calls made
		// through a progressive-discovery proxy to the designed tool.
		Mode func(name string, arguments jsontext.Value) TaskMode
		// HasRequired reports whether any tool uses TaskModeRequired.
		HasRequired bool
		// Call runs the generated tool dispatch for a task attempt.
		Call ToolCall
		// Handler supplies the request-state key shared with synchronous calls.
		Handler HandlerContext
	}

	// tasksServer connects one SDK server to its task engine.
	tasksServer struct {
		engine   mcpruntime.TaskEngine
		binding  TaskBinding
		sessions *SessionState
	}

	taskParams struct {
		mcpsdk.ParamsBase
		TaskID string `json:"taskId"` //nolint:tagliatelle // MCP Tasks wire field.
	}

	updateTaskParams struct {
		mcpsdk.ParamsBase
		TaskID         string                     `json:"taskId"`         //nolint:tagliatelle // MCP Tasks wire field.
		InputResponses map[string]json.RawMessage `json:"inputResponses"` //nolint:tagliatelle // MCP Tasks wire field.
	}

	// createTaskResult is CreateTaskResult: a task with resultType "task".
	createTaskResult struct {
		mcpsdk.ResultBase
		ResultType string `json:"resultType"` //nolint:tagliatelle // MCP Tasks wire field.
		mcpruntime.Task
	}

	// getTaskResult is GetTaskResult: a detailed task with resultType "complete".
	getTaskResult struct {
		mcpsdk.ResultBase
		ResultType string `json:"resultType"` //nolint:tagliatelle // MCP Tasks wire field.
		mcpruntime.Task
	}

	// ackResult is the empty acknowledgement of tasks/update and tasks/cancel.
	ackResult struct {
		mcpsdk.ResultBase
		ResultType string `json:"resultType"` //nolint:tagliatelle // MCP Tasks wire field.
	}
)

const (
	// TaskModeNone runs the call synchronously.
	TaskModeNone TaskMode = iota
	// TaskModeOptional returns a task to clients that declare the extension.
	TaskModeOptional
	// TaskModeRequired rejects clients that do not declare the extension.
	TaskModeRequired

	tasksProtocolVersion = "2026-07-28"
	resultTypeTask       = "task"
)

// newTasksServer registers task support on server. It returns nil when the
// server has no task-capable tools.
func newTasksServer(server *mcpsdk.Server, config Config) (*tasksServer, error) {
	binding := config.Tasks
	if binding == nil {
		return nil, nil
	}
	if binding.Mode == nil || binding.Call == nil {
		return nil, errors.New("MCP SDK bridge task binding requires a mode resolver and tool call")
	}
	if config.Options.Tasks == nil {
		if binding.HasRequired {
			return nil, errors.New("MCP tools that require tasks need SDKServerOptions.Tasks")
		}
		return nil, nil
	}
	ts := &tasksServer{binding: *binding, sessions: config.Sessions}
	engine, err := config.Options.Tasks(config.Implementation.Name, ts.attempt)
	if err != nil {
		return nil, err
	}
	ts.engine = engine
	for method, register := range map[string]func() error{
		"tasks/get": func() error {
			return mcpsdk.AddReceivingCustomMethod(server, "tasks/get", ts.get)
		},
		"tasks/update": func() error {
			return mcpsdk.AddReceivingCustomMethod(server, "tasks/update", ts.update)
		},
		"tasks/cancel": func() error {
			return mcpsdk.AddReceivingCustomMethod(server, "tasks/cancel", ts.cancel)
		},
	} {
		if err := register(); err != nil {
			return nil, fmt.Errorf("register %s: %w", method, err)
		}
	}
	return ts, nil
}

// advertiseTasks adds the extension to the server capabilities.
func advertiseTasks(opts *mcpsdk.ServerOptions) {
	caps := *opts.Capabilities
	extensions := make(map[string]any, len(caps.Extensions)+1)
	for id, settings := range caps.Extensions {
		extensions[id] = settings
	}
	extensions[mcpruntime.TasksExtensionID] = map[string]any{}
	caps.Extensions = extensions
	opts.Capabilities = &caps
}

// taskDecision decides whether a tools/call creates a task. retry reports
// multi-round-trip retry fields, which only a synchronous call can carry: the
// server never issues input requests for a call that becomes a task.
func taskDecision(mode TaskMode, optedIn, retry bool) (bool, error) {
	switch {
	case mode == TaskModeNone:
		return false, nil
	case mode == TaskModeRequired && !optedIn:
		return false, missingTasksCapability()
	case mode == TaskModeRequired && retry:
		return false, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: "Multi-round-trip retry state is invalid for a tool that runs as a task."}
	case !optedIn || retry:
		return false, nil
	default:
		return true, nil
	}
}

// decodeAttemptResponses decodes stored elicitation responses. tasks/update
// validated them before they were stored.
func decodeAttemptResponses(raw map[string]json.RawMessage) (mcpsdk.InputResponseMap, error) {
	responses := make(mcpsdk.InputResponseMap, len(raw))
	for id, response := range raw {
		var result mcpsdk.ElicitResult
		if err := json.Unmarshal(response, &result); err != nil {
			return nil, fmt.Errorf("decode stored MCP task response %q: %w", id, err)
		}
		responses[id] = &result
	}
	return responses, nil
}

// inputRequiredAttempt stores the wire form of the attempt's input requests.
func inputRequiredAttempt(requests mcpsdk.InputRequestMap, state string) (mcpruntime.TaskAttemptOutput, error) {
	encoded, err := json.Marshal(requests)
	if err != nil {
		return mcpruntime.TaskAttemptOutput{}, fmt.Errorf("encode MCP task input requests: %w", err)
	}
	var wire map[string]json.RawMessage
	if err := json.Unmarshal(encoded, &wire); err != nil {
		return mcpruntime.TaskAttemptOutput{}, fmt.Errorf("decode MCP task input requests: %w", err)
	}
	return mcpruntime.TaskAttemptOutput{InputRequests: wire, RequestState: state}, nil
}

// failedAttempt stores err as the JSON-RPC error a synchronous call returns.
func failedAttempt(err error) mcpruntime.TaskAttemptOutput {
	var rpcErr *jsonrpc.Error
	if !errors.As(mcpruntime.NormalizeJSONRPCError(toolsCallMethod, err), &rpcErr) {
		rpcErr = &jsonrpc.Error{Code: jsonrpc.CodeInternalError, Message: "Internal error."}
	}
	return taskFailure(rpcErr)
}

func taskFailure(err *jsonrpc.Error) mcpruntime.TaskAttemptOutput {
	return mcpruntime.TaskAttemptOutput{Error: &mcpruntime.TaskError{Code: err.Code, Message: err.Message, Data: err.Data}}
}

func validateTaskResponse(key string, request, response json.RawMessage) error {
	if _, err := sdkclient.DecodeInputResponse(key, request, response); err != nil {
		return &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: err.Error()}
	}
	return nil
}

func declaresTasks(caps *mcpsdk.ClientCapabilities) bool {
	if caps == nil {
		return false
	}
	_, ok := caps.Extensions[mcpruntime.TasksExtensionID]
	return ok
}

// requireTasksDeclared checks the per-request protocol version and client
// capabilities in _meta. The extension applies only to protocol 2026-07-28.
func requireTasksDeclared(meta map[string]any) error {
	if version, _ := meta[mcpsdk.MetaKeyProtocolVersion].(string); version < tasksProtocolVersion {
		return missingTasksCapability()
	}
	raw, ok := meta[mcpsdk.MetaKeyClientCapabilities]
	if !ok {
		return missingTasksCapability()
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		return missingTasksCapability()
	}
	var caps mcpsdk.ClientCapabilities
	if err := json.Unmarshal(encoded, &caps); err != nil || !declaresTasks(&caps) {
		return missingTasksCapability()
	}
	return nil
}

func missingTasksCapability() error {
	// ClientCapabilities always marshals roots, so build the minimal object.
	data, err := json.Marshal(map[string]any{
		"requiredCapabilities": map[string]any{"extensions": map[string]any{mcpruntime.TasksExtensionID: map[string]any{}}},
	})
	if err != nil {
		return &jsonrpc.Error{Code: mcpsdk.CodeMissingRequiredClientCapabilities, Message: "Missing required client capability."}
	}
	return &jsonrpc.Error{
		Code:    mcpsdk.CodeMissingRequiredClientCapabilities,
		Message: "This request requires the io.modelcontextprotocol/tasks extension.",
		Data:    data,
	}
}

func taskLookupError(err error) error {
	switch {
	case errors.Is(err, mcpruntime.ErrTaskNotFound):
		return &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: "Failed to retrieve task: Task not found"}
	case errors.Is(err, mcpruntime.ErrTaskExpired):
		return &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: "Failed to retrieve task: Task has expired"}
	default:
		return err
	}
}

// middleware turns tools/call for task-capable tools into task creation.
func (ts *tasksServer) middleware(next mcpsdk.MethodHandler) mcpsdk.MethodHandler {
	return func(ctx context.Context, method string, req mcpsdk.Request) (mcpsdk.Result, error) {
		call, ok := req.(*mcpsdk.CallToolRequest)
		if method != toolsCallMethod || !ok || call.Params == nil {
			return next(ctx, method, req)
		}
		params := call.Params
		optedIn := call.ProtocolVersion() >= tasksProtocolVersion && declaresTasks(call.ClientCapabilities())
		retry := len(params.InputResponses) > 0 || params.RequestState != ""
		create, err := taskDecision(ts.binding.Mode(params.Name, params.Arguments), optedIn, retry)
		if err != nil {
			return nil, err
		}
		if !create {
			return next(ctx, method, req)
		}
		task, err := ts.engine.Create(ctx, ts.sessions.Principal(ctx), params.Name, params.Arguments)
		if err != nil {
			return nil, err
		}
		return &createTaskResult{ResultType: resultTypeTask, Task: task}, nil
	}
}

func (ts *tasksServer) get(ctx context.Context, _ *mcpsdk.ServerSession, params *taskParams) (*getTaskResult, error) {
	if err := requireTasksDeclared(params.GetMeta()); err != nil {
		return nil, err
	}
	task, err := ts.engine.Get(ctx, ts.sessions.Principal(ctx), params.TaskID)
	if err != nil {
		return nil, taskLookupError(err)
	}
	return &getTaskResult{ResultType: resultTypeComplete, Task: task}, nil
}

func (ts *tasksServer) update(ctx context.Context, _ *mcpsdk.ServerSession, params *updateTaskParams) (*ackResult, error) {
	if err := requireTasksDeclared(params.GetMeta()); err != nil {
		return nil, err
	}
	err := ts.engine.Update(ctx, ts.sessions.Principal(ctx), params.TaskID, params.InputResponses, validateTaskResponse)
	if err != nil {
		return nil, taskLookupError(err)
	}
	return &ackResult{ResultType: resultTypeComplete}, nil
}

func (ts *tasksServer) cancel(ctx context.Context, _ *mcpsdk.ServerSession, params *taskParams) (*ackResult, error) {
	if err := requireTasksDeclared(params.GetMeta()); err != nil {
		return nil, err
	}
	if err := ts.engine.Cancel(ctx, ts.sessions.Principal(ctx), params.TaskID); err != nil {
		return nil, taskLookupError(err)
	}
	return &ackResult{ResultType: resultTypeComplete}, nil
}

// attempt runs one task attempt through the same generated dispatch as a
// synchronous tools/call. Input requests become the task's inputRequests.
func (ts *tasksServer) attempt(ctx context.Context, input mcpruntime.TaskAttemptInput) (mcpruntime.TaskAttemptOutput, error) {
	responses, err := decodeAttemptResponses(input.InputResponses)
	if err != nil {
		return failedAttempt(err), nil
	}
	ctx = context.WithValue(ctx, taskAttemptKey{}, true)
	bind := func(params any) context.Context {
		return sdkclient.WithInputRoundTrip(ctx, sdkclient.ClientFeaturesOptions{
			InputResponses:  responses,
			RequestState:    input.RequestState,
			RequestStateKey: ts.binding.Handler.RequestStateKey,
			RequestMethod:   toolsCallMethod,
			RequestParams:   params,
		})
	}
	result, err := ts.binding.Call(ctx, ToolRequest{Name: input.Tool, Arguments: input.Arguments, Bind: bind})
	if requests, state, ok := sdkclient.InputRequired(err); ok {
		return inputRequiredAttempt(requests, state)
	}
	if err != nil {
		if ctx.Err() != nil {
			return mcpruntime.TaskAttemptOutput{}, err
		}
		return failedAttempt(err), nil
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		return mcpruntime.TaskAttemptOutput{}, fmt.Errorf("encode MCP task result: %w", err)
	}
	return mcpruntime.TaskAttemptOutput{Result: encoded}, nil
}
