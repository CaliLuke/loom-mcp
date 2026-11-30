package mcp

import (
	"context"
	"encoding/json"
	"errors"
)

type (
	// TaskStatus is an MCP Tasks extension task status.
	TaskStatus string

	// Task is the wire form of an MCP task. Result, Error and InputRequests are
	// present only in the statuses that define them.
	Task struct {
		TaskID         string                     `json:"taskId"` //nolint:tagliatelle // MCP Tasks wire field.
		Status         TaskStatus                 `json:"status"`
		StatusMessage  string                     `json:"statusMessage,omitempty"` //nolint:tagliatelle // MCP Tasks wire field.
		CreatedAt      string                     `json:"createdAt"`               //nolint:tagliatelle // MCP Tasks wire field.
		LastUpdatedAt  string                     `json:"lastUpdatedAt"`           //nolint:tagliatelle // MCP Tasks wire field.
		TTLMs          *int64                     `json:"ttlMs"`                   //nolint:tagliatelle // MCP Tasks wire field.
		PollIntervalMs int64                      `json:"pollIntervalMs"`          //nolint:tagliatelle // MCP Tasks wire field.
		Result         json.RawMessage            `json:"result,omitempty"`
		Error          *TaskError                 `json:"error,omitempty"`
		InputRequests  map[string]json.RawMessage `json:"inputRequests,omitempty"` //nolint:tagliatelle // MCP Tasks wire field.
	}

	// TaskError is the JSON-RPC error object stored for a failed task.
	TaskError struct {
		Code    int64           `json:"code"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data,omitempty"`
	}

	// TaskAttemptInput is the durable input of one task attempt.
	TaskAttemptInput struct {
		// Tool and Arguments are the original tools/call name and arguments.
		Tool      string          `json:"tool"`
		Arguments json.RawMessage `json:"arguments,omitempty"`
		// Owner is the principal that created the task.
		Owner string `json:"owner"`
		// InputResponses answer every request of the previous input round.
		InputResponses map[string]json.RawMessage `json:"input_responses,omitempty"`
		// RequestState is the protected state returned with that round.
		RequestState string `json:"request_state,omitempty"`
	}

	// TaskAttemptOutput is the outcome of one task attempt. Exactly one of
	// Result, Error or InputRequests is set.
	TaskAttemptOutput struct {
		Result        json.RawMessage            `json:"result,omitempty"`
		Error         *TaskError                 `json:"error,omitempty"`
		InputRequests map[string]json.RawMessage `json:"input_requests,omitempty"`
		RequestState  string                     `json:"request_state,omitempty"`
	}

	// TaskAttempt runs one attempt of a task's tool call. It returns an error
	// only when the attempt did not finish, such as after a lost lease; the
	// engine then runs the same attempt again.
	TaskAttempt func(ctx context.Context, input TaskAttemptInput) (TaskAttemptOutput, error)

	// TaskResponseValidator checks one input response for an outstanding
	// request before a task engine accepts it.
	TaskResponseValidator func(key string, request, response json.RawMessage) error

	// TaskEngine stores MCP tasks and runs their attempts. Every method
	// scopes the task to owner and returns ErrTaskNotFound for a task that
	// another principal created. runtime/mcp/tasks provides the durable
	// Selvedge implementation.
	TaskEngine interface {
		// Create durably starts a task. Get resolves it on every replica
		// when Create returns.
		Create(ctx context.Context, owner, tool string, arguments json.RawMessage) (Task, error)
		// Get returns the current task state.
		Get(ctx context.Context, owner, id string) (Task, error)
		// Update delivers responses for outstanding input requests and
		// ignores responses for any other key.
		Update(ctx context.Context, owner, id string, responses map[string]json.RawMessage, validate TaskResponseValidator) error
		// Cancel requests cooperative cancellation. A terminal task only
		// acknowledges.
		Cancel(ctx context.Context, owner, id string) error
	}
)

const (
	// TasksExtensionID identifies the MCP Tasks extension (SEP-2663).
	TasksExtensionID = "io.modelcontextprotocol/tasks"

	// TaskStatusWorking means an attempt is running or waiting for a worker.
	TaskStatusWorking TaskStatus = "working"
	// TaskStatusInputRequired means the task waits for tasks/update.
	TaskStatusInputRequired TaskStatus = "input_required"
	// TaskStatusCompleted means the task stored its tool result.
	TaskStatusCompleted TaskStatus = "completed"
	// TaskStatusFailed means the task stored a JSON-RPC error.
	TaskStatusFailed TaskStatus = "failed"
	// TaskStatusCancelled means a tasks/cancel request took effect.
	TaskStatusCancelled TaskStatus = "cancelled"
)

var (
	// ErrTaskNotFound reports an unknown task or one owned by another principal.
	ErrTaskNotFound = errors.New("task not found")
	// ErrTaskExpired reports a task whose TTL has elapsed.
	ErrTaskExpired = errors.New("task has expired")
)
