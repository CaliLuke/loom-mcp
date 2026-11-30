package tasks

import (
	"context"
	"time"

	mcpruntime "github.com/CaliLuke/loom-mcp/v2/runtime/mcp"
	"github.com/CaliLuke/selvedge"
)

// DefaultPollInterval is the polling interval suggested to clients when
// Options leaves PollInterval zero.
const DefaultPollInterval = time.Second

// Options enables MCP Tasks extension execution for a generated MCP server.
type Options struct {
	// App stores task state and runs task attempts. It is required. Servers
	// that share one database must use the same MCP implementation name and
	// RequestStateKey so any replica can serve any task.
	App *selvedge.App
	// TTL is how long a task remains available after creation. Zero means the
	// task never expires and is reported with "ttlMs": null.
	TTL time.Duration
	// PollInterval is the polling interval suggested to clients. Zero uses
	// DefaultPollInterval.
	PollInterval time.Duration
	// AttemptContext rebuilds the application context for a background attempt
	// from the owner principal captured when the task was created. Attempts
	// run in the background without the original HTTP request, so set the
	// hook whenever SessionPrincipal, RequestContext or authentication
	// middleware puts identity in the context. A nil hook runs attempts with
	// the worker's context unchanged, that is, with no identity.
	AttemptContext func(ctx context.Context, owner string) (context.Context, error)
}

// Engine builds the task engine of the generated server named name. Generated
// servers call it once during construction; its signature matches
// sdkbridge.TaskEngineFactory.
func (o *Options) Engine(name string, attempt mcpruntime.TaskAttempt) (mcpruntime.TaskEngine, error) {
	return NewEngine(name, *o, attempt)
}
