package tasks

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	mcpruntime "github.com/CaliLuke/loom-mcp/v2/runtime/mcp"
	"github.com/CaliLuke/selvedge"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
)

// Engine owns the MCP tasks of one generated MCP server. It implements
// mcpruntime.TaskEngine on a Selvedge application.
type Engine struct {
	app          *selvedge.App
	workflow     *selvedge.WorkflowFunc[workflowInput, workflowOutcome]
	ttl          time.Duration
	pollInterval time.Duration
	now          func() time.Time
}

const (
	workflowPrefix = "loom-mcp/tasks/"
	taskIDBytes    = 16
	timeLayout     = time.RFC3339Nano
	internalCode   = -32603
)

// NewEngine registers the task workflow and attempt activity for the server
// named name on opts.App. Every replica that shares the database must use the
// same name. The App may be started before or after NewEngine.
func NewEngine(name string, opts Options, attempt mcpruntime.TaskAttempt) (*Engine, error) {
	if opts.App == nil {
		return nil, errors.New("MCP tasks require a Selvedge App")
	}
	if strings.TrimSpace(name) == "" {
		return nil, errors.New("MCP tasks require a server name")
	}
	if attempt == nil {
		return nil, errors.New("MCP tasks require an attempt function")
	}
	if opts.TTL < 0 || opts.PollInterval < 0 {
		return nil, errors.New("MCP task TTL and poll interval must not be negative")
	}
	pollInterval := opts.PollInterval
	if pollInterval == 0 {
		pollInterval = DefaultPollInterval
	}
	activity := selvedge.DefineActivity(workflowPrefix+name+"/attempt", attemptActivity(attempt, opts.AttemptContext))
	if err := selvedge.RegisterActivity(opts.App, activity); err != nil {
		return nil, fmt.Errorf("register MCP task attempt: %w", err)
	}
	workflow := selvedge.DefineWorkflow(workflowPrefix+name, taskWorkflow(activity))
	selvedge.RegisterWorkflow(opts.App, workflow)
	return &Engine{app: opts.App, workflow: workflow, ttl: opts.TTL, pollInterval: pollInterval, now: time.Now}, nil
}

// Create durably starts a task for one tools/call. The task is visible to
// Get on every replica when Create returns.
func (e *Engine) Create(ctx context.Context, owner, tool string, arguments json.RawMessage) (mcpruntime.Task, error) {
	id, err := newTaskID()
	if err != nil {
		return mcpruntime.Task{}, err
	}
	created := e.now().UTC()
	input := workflowInput{Tool: tool, Arguments: arguments, Owner: owner, CreatedAt: created}
	if e.ttl > 0 {
		input.ExpiresAt = created.Add(e.ttl)
	}
	if _, err := selvedge.StartWorkflow(ctx, e.app, e.workflow, input, selvedge.WithInstanceID(id)); err != nil {
		return mcpruntime.Task{}, fmt.Errorf("create MCP task: %w", err)
	}
	return e.task(id, input, mcpruntime.TaskStatusWorking, created), nil
}

// Get returns the current state of a task owned by owner.
func (e *Engine) Get(ctx context.Context, owner, id string) (mcpruntime.Task, error) {
	desc, input, err := e.describe(ctx, owner, id)
	if err != nil {
		return mcpruntime.Task{}, err
	}
	switch desc.Status {
	case selvedge.StatusRunning:
		return e.running(ctx, id, input, desc)
	case selvedge.StatusCompleted:
		return e.finished(ctx, id, input)
	case selvedge.StatusCancelled:
		return e.task(id, input, mcpruntime.TaskStatusCancelled, desc.UpdatedAt), nil
	case selvedge.StatusFailed:
		// The workflow failed outside an attempt, for example after its
		// retries were exhausted.
		task := e.task(id, input, mcpruntime.TaskStatusFailed, desc.UpdatedAt)
		task.Error = &mcpruntime.TaskError{Code: internalCode, Message: "Internal error."}
		task.StatusMessage = "task execution failed"
		return task, nil
	default:
		return mcpruntime.Task{}, fmt.Errorf("MCP task %q has unknown status %q", id, desc.Status)
	}
}

// Update delivers input responses for the current round of a task owned by
// owner. Responses for keys that are not outstanding are ignored, and an
// update for a task that does not wait for input is acknowledged unchanged.
func (e *Engine) Update(ctx context.Context, owner, id string, responses map[string]json.RawMessage, validate mcpruntime.TaskResponseValidator) error {
	desc, _, err := e.describe(ctx, owner, id)
	if err != nil {
		return err
	}
	if desc.Status != selvedge.StatusRunning {
		return nil
	}
	view, err := selvedge.Query[taskView](ctx, e.app, id, viewQuery)
	if err != nil {
		return fmt.Errorf("read MCP task %q: %w", id, err)
	}
	if view.Status != mcpruntime.TaskStatusInputRequired {
		return nil
	}
	accepted := make(map[string]json.RawMessage, len(responses))
	for key, response := range responses {
		request, outstanding := view.InputRequests[key]
		if !outstanding {
			continue
		}
		if validate != nil {
			if err := validate(key, request, response); err != nil {
				return err
			}
		}
		accepted[key] = response
	}
	if len(accepted) == 0 {
		return nil
	}
	err = e.app.Signal(ctx, id, updateChannel, updateSignal{Round: view.Round, Responses: accepted})
	if errors.Is(err, selvedge.ErrInstanceClosed) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("update MCP task %q: %w", id, err)
	}
	return nil
}

// Cancel requests cooperative cancellation of a task owned by owner. A
// terminal task only acknowledges.
func (e *Engine) Cancel(ctx context.Context, owner, id string) error {
	if _, _, err := e.describe(ctx, owner, id); err != nil {
		return err
	}
	err := selvedge.CancelWorkflow(ctx, e.app, id, "tasks/cancel")
	if errors.Is(err, selvedge.ErrInstanceClosed) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("cancel MCP task %q: %w", id, err)
	}
	return nil
}

// attemptActivity adapts an mcpruntime.TaskAttempt to a Selvedge activity. The context hook
// restores application identity for the stored owner.
func attemptActivity(attempt mcpruntime.TaskAttempt, attemptContext func(context.Context, string) (context.Context, error)) func(context.Context, mcpruntime.TaskAttemptInput) (mcpruntime.TaskAttemptOutput, error) {
	return func(ctx context.Context, input mcpruntime.TaskAttemptInput) (mcpruntime.TaskAttemptOutput, error) {
		if attemptContext != nil {
			restored, err := attemptContext(ctx, input.Owner)
			if err != nil {
				return contextFailure(err), nil
			}
			ctx = restored
		}
		return attempt(ctx, input)
	}
}

// contextFailure fails the task when the owner context cannot be restored.
// It maps err like a synchronous tools/call error: typed Loom errors keep
// their JSON-RPC code and untyped errors become internal errors.
func contextFailure(err error) mcpruntime.TaskAttemptOutput {
	var rpcErr *jsonrpc.Error
	if !errors.As(mcpruntime.NormalizeJSONRPCError("tools/call", err), &rpcErr) {
		return mcpruntime.TaskAttemptOutput{Error: &mcpruntime.TaskError{Code: internalCode, Message: "Internal error."}}
	}
	return mcpruntime.TaskAttemptOutput{Error: &mcpruntime.TaskError{Code: rpcErr.Code, Message: rpcErr.Message, Data: rpcErr.Data}}
}

func newTaskID() (string, error) {
	var raw [taskIDBytes]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("generate MCP task ID: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(raw[:]), nil
}

// running projects the query view of a running workflow.
func (e *Engine) running(ctx context.Context, id string, input workflowInput, desc *selvedge.WorkflowDescription) (mcpruntime.Task, error) {
	view, err := selvedge.Query[taskView](ctx, e.app, id, viewQuery)
	if err != nil {
		return mcpruntime.Task{}, fmt.Errorf("read MCP task %q: %w", id, err)
	}
	if view.Status == mcpruntime.TaskStatusInputRequired && desc.CancelRequested {
		// A parked task observes the cancel request at its next wait,
		// before any pending input.
		return e.task(id, input, mcpruntime.TaskStatusCancelled, desc.UpdatedAt), nil
	}
	task := e.task(id, input, view.Status, view.UpdatedAt)
	task.InputRequests = view.InputRequests
	return task, nil
}

// finished projects the stored outcome of a completed workflow.
func (e *Engine) finished(ctx context.Context, id string, input workflowInput) (mcpruntime.Task, error) {
	result, err := selvedge.GetWorkflowResult[workflowOutcome](ctx, e.app, id)
	if err != nil {
		return mcpruntime.Task{}, fmt.Errorf("read MCP task %q: %w", id, err)
	}
	if result.Error != nil {
		return mcpruntime.Task{}, fmt.Errorf("decode MCP task %q: %w", id, result.Error)
	}
	outcome := result.Output
	if outcome.Expired {
		return mcpruntime.Task{}, mcpruntime.ErrTaskExpired
	}
	if outcome.Error != nil {
		task := e.task(id, input, mcpruntime.TaskStatusFailed, outcome.FinishedAt)
		task.Error = outcome.Error
		task.StatusMessage = outcome.Error.Message
		return task, nil
	}
	task := e.task(id, input, mcpruntime.TaskStatusCompleted, outcome.FinishedAt)
	task.Result = outcome.Result
	return task, nil
}

func (e *Engine) describe(ctx context.Context, owner, id string) (*selvedge.WorkflowDescription, workflowInput, error) {
	var input workflowInput
	desc, err := selvedge.Describe(ctx, e.app, id)
	if errors.Is(err, selvedge.ErrInstanceNotFound) {
		return nil, input, mcpruntime.ErrTaskNotFound
	}
	if err != nil {
		return nil, input, fmt.Errorf("read MCP task %q: %w", id, err)
	}
	if desc.WorkflowName != e.workflow.Name() || desc.ParentInstanceID != "" {
		return nil, input, mcpruntime.ErrTaskNotFound
	}
	if err := json.Unmarshal(desc.InputData, &input); err != nil {
		return nil, input, fmt.Errorf("decode MCP task %q: %w", id, err)
	}
	if input.Owner != owner {
		return nil, input, mcpruntime.ErrTaskNotFound
	}
	if !input.ExpiresAt.IsZero() && !e.now().Before(input.ExpiresAt) {
		return nil, input, mcpruntime.ErrTaskExpired
	}
	return desc, input, nil
}

func (e *Engine) task(id string, input workflowInput, status mcpruntime.TaskStatus, updated time.Time) mcpruntime.Task {
	task := mcpruntime.Task{
		TaskID:         id,
		Status:         status,
		CreatedAt:      input.CreatedAt.UTC().Format(timeLayout),
		LastUpdatedAt:  updated.UTC().Format(timeLayout),
		PollIntervalMs: e.pollInterval.Milliseconds(),
	}
	if !input.ExpiresAt.IsZero() {
		ttl := input.ExpiresAt.Sub(input.CreatedAt).Milliseconds()
		task.TTLMs = &ttl
	}
	return task
}
