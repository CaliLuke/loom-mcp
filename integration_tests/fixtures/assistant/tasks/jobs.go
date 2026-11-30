// Package tasksfixture implements the generated MCP Tasks extension fixture.
package tasksfixture

import (
	"context"
	"fmt"
	"sync"

	"example.com/assistant/tasks/gen/jobs"
	mcpruntime "github.com/CaliLuke/loom-mcp/v2/runtime/mcp"
)

type (
	// Jobs implements the fixture service. Gates hold sum calls until the
	// test releases them.
	Jobs struct {
		mu     sync.Mutex
		gates  map[string]*gate
		owners []string
	}

	gate struct {
		started  chan struct{}
		release  chan struct{}
		startOne sync.Once
		freeOne  sync.Once
	}

	principalKey struct{}
)

// NewJobs returns an empty fixture service.
func NewJobs() *Jobs {
	return &Jobs{gates: make(map[string]*gate)}
}

// WithPrincipal stores the fixture principal in ctx.
func WithPrincipal(ctx context.Context, principal string) context.Context {
	return context.WithValue(ctx, principalKey{}, principal)
}

// Principal returns the fixture principal stored in ctx.
func Principal(ctx context.Context) string {
	principal, _ := ctx.Value(principalKey{}).(string)
	return principal
}

// Started returns a channel closed when a sum call reaches gate name.
func (j *Jobs) Started(name string) <-chan struct{} {
	return j.gate(name).started
}

// Release lets every sum call waiting on gate name finish.
func (j *Jobs) Release(name string) {
	g := j.gate(name)
	g.freeOne.Do(func() {
		close(g.release)
	})
}

// Owners returns the principals observed by archive calls, in call order.
func (j *Jobs) Owners() []string {
	j.mu.Lock()
	defer j.mu.Unlock()
	return append([]string(nil), j.owners...)
}

// Sum adds the values. A gate holds the call until Release or cancellation.
func (j *Jobs) Sum(ctx context.Context, p *jobs.SumPayload) (*jobs.SumResult, error) {
	if p.Gate != nil {
		g := j.gate(*p.Gate)
		g.startOne.Do(func() {
			close(g.started)
		})
		select {
		case <-g.release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	total := 0
	for _, value := range p.Values {
		total += value
	}
	return &jobs.SumResult{Total: total}, nil
}

// Approve asks the client to approve the item through elicitation.
func (j *Jobs) Approve(ctx context.Context, p *jobs.ApprovePayload) (*jobs.ApproveResult, error) {
	result, err := mcpruntime.Elicit(ctx, mcpruntime.ElicitRequest{
		Mode:    "form",
		Message: fmt.Sprintf("Approve %s?", p.Item),
		RequestedSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"note": map[string]any{"type": "string"},
			},
		},
	})
	if err != nil {
		return nil, err
	}
	res := &jobs.ApproveResult{Approved: result.Action == "accept"}
	if note, ok := result.Content["note"].(string); ok {
		res.Note = &note
	}
	return res, nil
}

// Archive records the principal that owns the call.
func (j *Jobs) Archive(ctx context.Context, p *jobs.ArchivePayload) (*jobs.ArchiveResult, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.owners = append(j.owners, Principal(ctx))
	return &jobs.ArchiveResult{Archived: len(p.Prefix)}, nil
}

// Echo returns its input synchronously.
func (j *Jobs) Echo(_ context.Context, p *jobs.EchoPayload) (*jobs.EchoResult, error) {
	return &jobs.EchoResult{Text: p.Text}, nil
}

func (j *Jobs) gate(name string) *gate {
	j.mu.Lock()
	defer j.mu.Unlock()
	g, ok := j.gates[name]
	if !ok {
		g = &gate{started: make(chan struct{}), release: make(chan struct{})}
		j.gates[name] = g
	}
	return g
}
