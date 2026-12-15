package selvedge

import (
	"time"

	"github.com/CaliLuke/loom-mcp/v2/runtime/agent/engine"
	sv "github.com/CaliLuke/selvedge"
	"github.com/CaliLuke/selvedge/retry"
)

// ActivityDefaults provides optional timeouts for each activity class.
type ActivityDefaults struct {
	Hook, Planner, Tool ActivityTimeoutDefaults
}

// ActivityTimeoutDefaults supplies queue wait and liveness limits.
type ActivityTimeoutDefaults struct {
	QueueWait, Liveness time.Duration
}

// Leave MaxInterval unset so Selvedge derives it from the effective initial
// interval after Loom applies any per-call overrides.
func definitionActivityOptions(options engine.ActivityOptions) sv.ActivityOptions {
	if options.StartToCloseTimeout == 0 {
		options.StartToCloseTimeout = 2 * time.Minute
	}
	p := options.RetryPolicy
	if p.InitialInterval == 0 {
		p.InitialInterval = time.Second
	}
	if p.BackoffCoefficient == 0 {
		p.BackoffCoefficient = 2
	}
	return sv.ActivityOptions{
		Queue:                  options.Queue,
		StartToCloseTimeout:    options.StartToCloseTimeout,
		ScheduleToStartTimeout: options.ScheduleToStartTimeout,
		HeartbeatTimeout:       options.HeartbeatTimeout,
		RetryPolicy: &retry.Policy{
			MaxAttempts:     p.MaxAttempts,
			InitialInterval: p.InitialInterval,
			Multiplier:      p.BackoffCoefficient,
		},
	}
}

func (e *Engine) activityOptionsForClass(class string, options engine.ActivityOptions) engine.ActivityOptions {
	switch class {
	case "hook":
		return applyActivityDefaults(options, e.activityDefaults.Hook)
	case "planner":
		return applyActivityDefaults(options, e.activityDefaults.Planner)
	case "tool":
		return applyActivityDefaults(options, e.activityDefaults.Tool)
	default:
		return options
	}
}

func applyActivityDefaults(options engine.ActivityOptions, defaults ActivityTimeoutDefaults) engine.ActivityOptions {
	if options.ScheduleToStartTimeout == 0 {
		options.ScheduleToStartTimeout = defaults.QueueWait
	}
	if options.HeartbeatTimeout == 0 {
		options.HeartbeatTimeout = defaults.Liveness
	}
	return options
}
