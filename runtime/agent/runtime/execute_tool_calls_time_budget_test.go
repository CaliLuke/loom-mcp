package runtime

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	agent "github.com/CaliLuke/loom-mcp/v2/runtime/agent"
	"github.com/CaliLuke/loom-mcp/v2/runtime/agent/engine"
	"github.com/CaliLuke/loom-mcp/v2/runtime/agent/hooks"
	"github.com/CaliLuke/loom-mcp/v2/runtime/agent/planner"
	"github.com/CaliLuke/loom-mcp/v2/runtime/agent/run"
	runloginmem "github.com/CaliLuke/loom-mcp/v2/runtime/agent/runlog/inmem"
	"github.com/CaliLuke/loom-mcp/v2/runtime/agent/telemetry"
	"github.com/CaliLuke/loom-mcp/v2/runtime/agent/tools"
)

func TestToolDeadlineReachedBetweenGroups(t *testing.T) {
	recorder := &recordingHooks{}
	rt := New(WithHooks(recorder))
	wf := &fixedNowWorkflowContext{WorkflowContext: &testWorkflowContext{ctx: t.Context(), hookRuntime: rt}, now: time.Unix(1, 0)}
	deadline := wf.now.Add(time.Minute)
	var executed []string
	require.NoError(t, rt.RegisterToolset(ToolsetRegistration{
		Name: "svc", Inline: true, Specs: []tools.ToolSpec{newAnyJSONSpec("svc.first", "svc"), newAnyJSONSpec("svc.next", "svc")},
		Execute: func(_ context.Context, call *planner.ToolRequest) (*ToolExecutionResult, error) {
			executed = append(executed, call.ToolCallID)
			wf.now = deadline
			return Executed(&planner.ToolResult{Name: call.Name, ToolCallID: call.ToolCallID, Result: true}), nil
		},
	}))
	base := &workflowPlanInput{RunContext: run.Context{RunID: "run", RootRunID: "run", SessionID: "session", TurnID: "turn"}}
	groups := [][]planner.ToolRequest{
		{{Name: "svc.first", ToolCallID: "first"}},
		{{Name: "svc.next", ToolCallID: "second"}, {Name: "svc.next", ToolCallID: "third"}},
	}
	results, expired, err := rt.executeGroupedToolCalls(wf, AgentRegistration{}, "agent", base, 0, nil, deadline, groups, []time.Duration{time.Second, time.Minute}, engine.ActivityOptions{})
	require.NoError(t, err)
	require.True(t, expired)
	require.Equal(t, []string{"first"}, executed)
	require.Len(t, results, 3)
	require.Nil(t, results[0].ToolResult.Error)
	var scheduled, received []string
	for _, event := range recorder.events {
		switch e := event.(type) {
		case *hooks.ToolCallScheduledEvent:
			scheduled = append(scheduled, e.ToolCallID)
		case *hooks.ToolResultReceivedEvent:
			received = append(received, e.ToolCallID)
		}
	}
	require.Equal(t, []string{"first", "second", "third"}, scheduled)
	require.Equal(t, scheduled, received)
	for i, result := range results[1:] {
		require.Equal(t, scheduled[i+1], result.ToolResult.ToolCallID)
		require.ErrorContains(t, result.ToolResult.Error, "time budget reached")
	}
}

func TestExecuteToolCalls_CancelsInFlightToolsWhenTimeBudgetReached(t *testing.T) {
	recorder := &recordingHooks{}
	rt := &Runtime{
		Bus:           recorder,
		logger:        telemetry.NoopLogger{},
		metrics:       telemetry.NoopMetrics{},
		tracer:        telemetry.NoopTracer{},
		RunEventStore: runloginmem.New(),
		toolsets: map[string]ToolsetRegistration{
			"svc.tools": {},
		},
		toolSpecs: map[tools.Ident]tools.ToolSpec{
			tools.Ident("svc.tools.slow"): newAnyJSONSpec("svc.tools.slow", "svc.tools"),
		},
	}

	fut := &controlledToolFuture{ready: make(chan struct{})}
	wfCtx := &testWorkflowContext{
		ctx:         context.Background(),
		hookRuntime: rt,
		toolFutures: map[string]*controlledToolFuture{"call-slow": fut},
	}

	runCtx := &run.Context{RootRunID: "test-root", RunID: "run-1", SessionID: "sess-1", TurnID: "turn-1"}
	calls := []planner.ToolRequest{
		{Name: tools.Ident("svc.tools.slow"), RunID: runCtx.RunID, SessionID: runCtx.SessionID, TurnID: runCtx.TurnID, ToolCallID: "call-slow"},
	}

	finishBy := wfCtx.Now().Add(15 * time.Millisecond)
	results, timedOut, err := rt.executeToolCalls(wfCtx, "execute", engine.ActivityOptions{}, agent.Ident("agent-1"), runCtx, nil, calls, 0, nil, finishBy)
	require.NoError(t, err)
	require.True(t, timedOut)
	require.Len(t, results, 1)
	require.NotNil(t, results[0].ToolResult.Error)
	require.Equal(t, "canceled: time budget reached", results[0].ToolResult.Error.Message)
}
