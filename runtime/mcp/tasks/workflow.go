package tasks

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	mcpruntime "github.com/CaliLuke/loom-mcp/v2/runtime/mcp"
	"github.com/CaliLuke/selvedge"
)

type (
	// workflowInput is the durable start input of one task workflow.
	workflowInput struct {
		Tool      string          `json:"tool"`
		Arguments json.RawMessage `json:"arguments,omitempty"`
		Owner     string          `json:"owner"`
		CreatedAt time.Time       `json:"created_at"`
		// ExpiresAt is zero when the task never expires.
		ExpiresAt time.Time `json:"expires_at,omitzero"`
	}

	// workflowOutcome is the stored result of a finished task workflow.
	workflowOutcome struct {
		Result     json.RawMessage       `json:"result,omitempty"`
		Error      *mcpruntime.TaskError `json:"error,omitempty"`
		Expired    bool                  `json:"expired,omitempty"`
		FinishedAt time.Time             `json:"finished_at"`
	}

	// taskView is the query answer for a running task workflow.
	taskView struct {
		Status        mcpruntime.TaskStatus      `json:"status"`
		Round         int                        `json:"round"`
		InputRequests map[string]json.RawMessage `json:"input_requests,omitempty"`
		UpdatedAt     time.Time                  `json:"updated_at"`
	}

	// updateSignal carries tasks/update responses for one input round.
	updateSignal struct {
		Round     int                        `json:"round"`
		Responses map[string]json.RawMessage `json:"responses"`
	}
)

const (
	viewQuery     = "task"
	updateChannel = "update"
)

// taskWorkflow runs attempts until one completes or fails. Between attempts
// it waits for every outstanding input response of the current round.
func taskWorkflow(attempt *selvedge.Activity[mcpruntime.TaskAttemptInput, mcpruntime.TaskAttemptOutput]) func(*selvedge.WorkflowContext, workflowInput) (workflowOutcome, error) {
	return func(ctx *selvedge.WorkflowContext, in workflowInput) (workflowOutcome, error) {
		view := taskView{Status: mcpruntime.TaskStatusWorking, UpdatedAt: in.CreatedAt}
		if err := selvedge.SetQueryHandler(ctx, viewQuery, func() (taskView, error) {
			return view, nil
		}); err != nil {
			return workflowOutcome{}, err
		}
		next := mcpruntime.TaskAttemptInput{Tool: in.Tool, Arguments: in.Arguments, Owner: in.Owner}
		for {
			out, err := runAttempt(ctx, attempt, next)
			if err != nil {
				return workflowOutcome{}, err
			}
			now, err := selvedge.Now(ctx)
			if err != nil {
				return workflowOutcome{}, err
			}
			if len(out.InputRequests) == 0 {
				return workflowOutcome{Result: out.Result, Error: out.Error, FinishedAt: now}, nil
			}
			view = taskView{Status: mcpruntime.TaskStatusInputRequired, Round: view.Round + 1, InputRequests: out.InputRequests, UpdatedAt: now}
			responses, expired, err := awaitResponses(ctx, in.ExpiresAt, view)
			if err != nil {
				return workflowOutcome{}, err
			}
			if expired {
				return workflowOutcome{Expired: true, FinishedAt: in.ExpiresAt}, nil
			}
			// Leave input_required before the next recorded command, so a
			// query never shows a parked task once its answers are consumed.
			view = taskView{Status: mcpruntime.TaskStatusWorking, Round: view.Round, UpdatedAt: view.UpdatedAt}
			if now, err = selvedge.Now(ctx); err != nil {
				return workflowOutcome{}, err
			}
			view = taskView{Status: mcpruntime.TaskStatusWorking, Round: view.Round, UpdatedAt: now}
			next = mcpruntime.TaskAttemptInput{
				Tool: in.Tool, Arguments: in.Arguments, Owner: in.Owner,
				InputResponses: responses, RequestState: out.RequestState,
			}
		}
	}
}

// runAttempt reserves the attempt for a worker and parks on its future.
// Execute and Future.Get may run the attempt inline on the workflow
// coroutine, where a cancel request is not observed until the tool returns.
// Await observes cancellation; its predicate runs first, so a stored outcome
// wins over a later cancel request.
func runAttempt(ctx *selvedge.WorkflowContext, attempt *selvedge.Activity[mcpruntime.TaskAttemptInput, mcpruntime.TaskAttemptOutput], input mcpruntime.TaskAttemptInput) (mcpruntime.TaskAttemptOutput, error) {
	future, err := attempt.ExecuteAsync(ctx, input)
	if err != nil {
		return mcpruntime.TaskAttemptOutput{}, err
	}
	if err := selvedge.Await(ctx, future.IsReady); err != nil {
		return mcpruntime.TaskAttemptOutput{}, err
	}
	return future.Get(ctx)
}

// awaitResponses consumes update signals until every request of view's round
// has a response. Signals for another round and keys that are not outstanding
// are ignored. Cancellation wins over a pending signal.
func awaitResponses(ctx *selvedge.WorkflowContext, expiresAt time.Time, view taskView) (map[string]json.RawMessage, bool, error) {
	responses := make(map[string]json.RawMessage, len(view.InputRequests))
	for len(responses) < len(view.InputRequests) {
		signal, err := receiveUpdate(ctx, expiresAt)
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, true, nil
		}
		if err != nil {
			return nil, false, err
		}
		if signal.Round != view.Round {
			continue
		}
		for key, response := range signal.Responses {
			if _, outstanding := view.InputRequests[key]; outstanding {
				responses[key] = response
			}
		}
	}
	return responses, false, nil
}

func receiveUpdate(ctx *selvedge.WorkflowContext, expiresAt time.Time) (updateSignal, error) {
	if expiresAt.IsZero() {
		return selvedge.Receive[updateSignal](ctx, updateChannel)
	}
	now, err := selvedge.Now(ctx)
	if err != nil {
		return updateSignal{}, err
	}
	return selvedge.ReceiveWithTimeout[updateSignal](ctx, updateChannel, expiresAt.Sub(now))
}
