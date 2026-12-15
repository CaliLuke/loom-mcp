package selvedge

import (
	"context"
	"encoding/json"

	"github.com/CaliLuke/loom-mcp/v2/runtime/agent/engine"
	activity "github.com/CaliLuke/loom/execution/adapter"
)

type activityResult struct {
	engine.Future[json.RawMessage]
}

func (w *workflowContext) ExecuteActivity(ctx context.Context, call engine.ActivityCall, result any) error {
	future, err := w.ExecuteActivityAsync(ctx, call)
	if err != nil {
		return err
	}
	return future.Get(ctx, result)
}

func (w *workflowContext) ExecuteActivityAsync(ctx context.Context, call engine.ActivityCall) (engine.ActivityFuture, error) {
	if err := activity.ValidateCall(call.Name, call.Input); err != nil {
		return nil, err
	}
	input, err := json.Marshal(call.Input)
	if err != nil {
		return nil, err
	}
	executor := w.engine.activities.Scope(w.ctx)
	future, err := (rawActivity{Name: call.Name}).ExecuteAsync(ctx, executor, input, call.Options)
	if err != nil {
		return nil, normalizeError(err)
	}
	return activityResult{Future: future}, nil
}

func (f activityResult) Get(ctx context.Context, result any) error {
	out, err := f.Future.Get(ctx)
	if err != nil {
		return normalizeError(err)
	}
	return json.Unmarshal(out, result)
}
