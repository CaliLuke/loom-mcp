package selvedge

import (
	"context"
	"encoding/json"

	"github.com/CaliLuke/loom-mcp/v2/runtime/agent/engine"
	"github.com/CaliLuke/loom-mcp/v2/runtime/agent/engine/internal/activity"
	loomsv "github.com/CaliLuke/loom/execution/selvedge"
	sv "github.com/CaliLuke/selvedge"
)

type activityHeartbeatRecorder struct{ ctx context.Context }

// rawActivity preserves the recorded payload format across the type-erased engine boundary.
type rawActivity = engine.Activity[json.RawMessage, json.RawMessage]

// RegisterActivity installs a typed handler with the backend's existing JSON encoding.
func (e *Engine) RegisterActivity(_ context.Context, def engine.ActivityDefinition) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.registrationError(def.Name); err != nil {
		return err
	}
	handler, err := activity.New(def.Handler)
	if err != nil {
		return err
	}
	return loomsv.Register(e.activities, rawActivity{Name: def.Name}, func(ctx context.Context, input json.RawMessage) (json.RawMessage, error) {
		info := sv.GetActivityInfo(ctx)
		ctx = engine.WithActivityContext(ctx)
		ctx = engine.WithActivityAttempt(ctx, info.Attempt)
		ctx = engine.WithActivityHeartbeatTimeout(ctx, info.Options.HeartbeatTimeout)
		ctx = engine.WithActivityHeartbeatRecorder(ctx, activityHeartbeatRecorder{ctx: ctx})
		out, err := handler.CallJSON(ctx, input)
		return out, activityError(err)
	}, definitionActivityOptions(def.Options))
}

func (r activityHeartbeatRecorder) RecordHeartbeat(...any) {
	// The recorder has no error result; activity cancellation carries lost ownership.
	if err := sv.RecordHeartbeat(r.ctx); err != nil {
		return
	}
}
