package agentfeatures_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"example.com/agentfeatures/gen/features/agents/coordinator"
	"example.com/agentfeatures/gen/features/toolsets/workflow"
	"github.com/CaliLuke/loom-mcp/v2/runtime/agent/api"
	"github.com/CaliLuke/loom-mcp/v2/runtime/agent/engine"
	temporalengine "github.com/CaliLuke/loom-mcp/v2/runtime/agent/engine/temporal"
	"github.com/CaliLuke/loom-mcp/v2/runtime/agent/hooks"
	"github.com/CaliLuke/loom-mcp/v2/runtime/agent/model"
	"github.com/CaliLuke/loom-mcp/v2/runtime/agent/planner"
	"github.com/CaliLuke/loom-mcp/v2/runtime/agent/rawjson"
	"github.com/CaliLuke/loom-mcp/v2/runtime/agent/run"
	"github.com/CaliLuke/loom-mcp/v2/runtime/agent/runlog"
	runloginmem "github.com/CaliLuke/loom-mcp/v2/runtime/agent/runlog/inmem"
	agentsruntime "github.com/CaliLuke/loom-mcp/v2/runtime/agent/runtime"
	"github.com/CaliLuke/loom-mcp/v2/runtime/agent/session"
	sessioninmem "github.com/CaliLuke/loom-mcp/v2/runtime/agent/session/inmem"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/testsuite"
)

type retryIdempotencyPlanner struct {
	mu       sync.Mutex
	attempts int
	ledger   *fileEffectLedger
}

type silentTemporalLogger struct{}

type fileEffectLedger struct {
	dir string
}

type signalTimeoutPlanner struct{}
type terminalCapPlanner struct{}

const temporalCLIVersion = "v1.10.2"

func TestGeneratedFeatureRealTemporalContracts(t *testing.T) {
	server, err := testsuite.StartDevServer(t.Context(), testsuite.DevServerOptions{
		CachedDownload: testsuite.CachedDownload{Version: temporalCLIVersion},
		ClientOptions: &client.Options{
			DataConverter: temporalengine.NewAgentDataConverter(nil),
			Logger:        silentTemporalLogger{},
		},
		LogLevel: "error",
		// The default 20 transfer polls/s adds ~100 ms per activity round trip
		// after its initial burst. Keep the 2s active-budget proof independent
		// of that dev-server throttle, including after earlier fixture runs.
		// Subtests start and stop workers on shared queue names. With several
		// task-queue partitions a task can land on a partition with no live
		// poller (or a poll left by a closed worker) and stall past the 2s
		// budgets under load, so use one partition.
		ExtraArgs: []string{
			"--dynamic-config-value", "history.transferProcessorMaxPollRPS=1000",
			"--dynamic-config-value", "matching.numTaskqueueReadPartitions=1",
			"--dynamic-config-value", "matching.numTaskqueueWritePartitions=1",
		},
	})
	require.NoError(t, err)
	t.Cleanup(func() {
		server.Client().Close()
		require.NoError(t, server.Stop())
	})

	t.Run("transfer dispatch avoids poll throttle", func(t *testing.T) {
		requireTimingQualification(t)
		testTemporalTransferDispatchLatency(t, server.Client())
	})

	t.Run("RunRecord survives abandoned history", func(t *testing.T) {
		testTemporalRunRecordWithoutHistory(t, server.Client())
	})

	t.Run("measure planner step latency", func(t *testing.T) {
		measurePlannerStepLatency(t, server.Client())
	})

	t.Run("multimodal planner fails once", func(t *testing.T) {
		testMultimodalPlannerRetry(t, server.Client())
	})

	t.Run("record workflow history", func(t *testing.T) {
		if os.Getenv("LOOM_MCP_RECORD_WORKFLOW_HISTORY") != "1" {
			t.Skip("set LOOM_MCP_RECORD_WORKFLOW_HISTORY=1 to re-record")
		}
		t.Run("startup", func(t *testing.T) {
			recordStartupWorkflowHistory(t, server.Client())
		})
		t.Run("default", func(t *testing.T) {
			recordDefaultWorkflowHistory(t, server.Client(), false)
		})
		t.Run("nontext resident", func(t *testing.T) {
			recordDefaultWorkflowHistory(t, server.Client(), true)
		})
		t.Run("multimodal", func(t *testing.T) {
			recordMultimodalWorkflowHistory(t, server.Client())
		})
		t.Run("continuation", func(t *testing.T) {
			recordContinuationWorkflowHistory(t, server.Client())
		})
		t.Run("child start", func(t *testing.T) {
			recordChildWorkflowHistory(t, server.Client())
		})
		t.Run("main", func(t *testing.T) {
			recordWorkflowHistory(t, server.Client())
		})
		t.Run("summary adoption", func(t *testing.T) {
			recordSummaryWorkflowHistory(t, server.Client())
		})
		t.Run("confirmed pause", func(t *testing.T) {
			recordPauseWorkflowHistory(t, server.Client())
		})
		t.Run("model call budget", func(t *testing.T) {
			recordModelCallWorkflowHistory(t, server.Client())
		})
		t.Run("budget adoption", func(t *testing.T) {
			recordBudgetWorkflowHistory(t, server.Client())
		})
	})

	t.Run("generated coordinator matches in-memory behavior", func(t *testing.T) {
		ctx, cancel := temporalScenarioContext(t)
		defer cancel()
		eng := newTemporalAcceptanceEngine(t, server.Client())
		fx := newFeatureRuntime(t, agentsruntime.WithEngine(eng))
		exec := newRecordingWorkflowExecutor()
		t.Cleanup(func() {
			if t.Failed() {
				logTemporalAwaitFailure(t, server.Client(), fx, "run-temporal-core")
			}
		})
		runGeneratedFeatureAwaitScenario(
			t,
			ctx,
			fx,
			exec,
			"sess-temporal-core",
			"run-temporal-core",
			0,
			45*time.Second,
		)
	})

	t.Run("active budget excludes external waits", func(t *testing.T) {
		requireTimingQualification(t)
		ctx, cancel := temporalScenarioContext(t)
		defer cancel()
		eng := newTemporalAcceptanceEngine(t, server.Client())
		fx := newFeatureRuntime(t, agentsruntime.WithEngine(eng))
		runGeneratedFeatureAwaitScenario(t, ctx, fx, newRecordingWorkflowExecutor(),
			"sess-temporal-budget", "run-temporal-budget", 2500*time.Millisecond,
			8*time.Second, agentsruntime.WithRunTimeBudget(2*time.Second))
	})

	t.Run("planner retry exposes attempts and commits once", func(t *testing.T) {
		ctx, cancel := temporalScenarioContext(t)
		defer cancel()
		eng := newTemporalAcceptanceEngine(t, server.Client())
		fx := newFeatureRuntime(t, agentsruntime.WithEngine(eng))
		exec := newRecordingWorkflowExecutor()
		ledger := &fileEffectLedger{dir: t.TempDir()}
		plan := newRetryIdempotencyPlanner(ledger)
		registerCoordinatorToolsets(t, ctx, fx.rt, exec)
		require.NoError(t, coordinator.RegisterCoordinatorAgent(ctx, fx.rt, coordinator.CoordinatorAgentConfig{Planner: plan}))
		_, err := fx.rt.CreateSession(ctx, "sess-temporal-retry")
		require.NoError(t, err)

		out, err := coordinator.NewClient(fx.rt).Run(
			ctx,
			"sess-temporal-retry",
			[]*model.Message{{Role: model.ConversationRoleUser, Parts: []model.Part{model.TextPart{Text: "retry"}}}},
			agentsruntime.WithRunID("run-temporal-retry"),
		)
		require.NoError(t, err)
		require.Equal(t, "retried safely", messageText(out.Final))
		attempts := plan.attemptCount()
		commits, err := ledger.commitCount()
		require.NoError(t, err)
		require.Equal(t, 2, attempts)
		require.Equal(t, 1, commits)
	})

	t.Run("generated model recovery survives activity boundaries", func(t *testing.T) {
		ctx, cancel := temporalScenarioContext(t)
		defer cancel()
		eng := newTemporalAcceptanceEngine(t, server.Client())
		runGeneratedModelRecoveryScenario(
			t,
			ctx,
			newFeatureRuntime(t, agentsruntime.WithEngine(eng)),
			"sess-temporal-recovery",
			"run-temporal-recovery",
		)
	})

	t.Run("worker replacement replays and resumes durable run", func(t *testing.T) {
		sessions := sessioninmem.New()
		runEvents := runloginmem.New()
		testTemporalWorkerReplacement(
			t,
			server.Client(),
			sessions,
			runEvents,
			func() (session.Store, runlog.Store) {
				return sessions, runEvents
			},
			func() {},
		)
	})

	t.Run("external termination leaves readable planner head", func(t *testing.T) {
		testTemporalExternalTerminationLeavesReadableHead(t, server.Client())
	})

	t.Run("typed input races workflow timeout without stranding state", func(t *testing.T) {
		testTemporalSignalTimeoutRace(t, server.Client())
	})

	t.Run("child agent links every observable layer", func(t *testing.T) {
		ctx, cancel := temporalScenarioContext(t)
		defer cancel()
		eng := newTemporalAcceptanceEngine(t, server.Client())
		runGeneratedChildScenario(t, ctx, newFeatureRuntime(t, agentsruntime.WithEngine(eng)))
	})

	t.Run("clarification and external result share one barrier", func(t *testing.T) {
		ctx, cancel := temporalScenarioContext(t)
		defer cancel()
		eng := newTemporalAcceptanceEngine(t, server.Client())
		// This case proves barrier semantics; timing is qualified separately.
		runGeneratedExternalAwaitScenario(t, ctx, newFeatureRuntime(t, agentsruntime.WithEngine(eng)), 0)
	})

	t.Run("parent cancellation reaches child agent", func(t *testing.T) {
		ctx, cancel := temporalScenarioContext(t)
		defer cancel()
		eng := newTemporalAcceptanceEngine(t, server.Client())
		runGeneratedChildCancellationScenario(t, ctx, newFeatureRuntime(t, agentsruntime.WithEngine(eng)))
	})

	t.Run("cancellation terminates generated await", func(t *testing.T) {
		ctx, cancel := temporalScenarioContext(t)
		defer cancel()
		eng := newTemporalAcceptanceEngine(t, server.Client())
		fx := newFeatureRuntime(t, agentsruntime.WithEngine(eng))
		exec := newRecordingWorkflowExecutor()
		registerCoordinatorToolsets(t, ctx, fx.rt, exec)
		require.NoError(t, coordinator.RegisterCoordinatorAgent(ctx, fx.rt, coordinator.CoordinatorAgentConfig{}))
		_, err := fx.rt.CreateSession(ctx, "sess-temporal-cancel")
		require.NoError(t, err)
		handle, err := coordinator.NewClient(fx.rt).Start(
			ctx,
			"sess-temporal-cancel",
			[]*model.Message{{Role: model.ConversationRoleUser, Parts: []model.Part{model.TextPart{Text: "cancel"}}}},
			agentsruntime.WithRunID("run-temporal-cancel"),
		)
		require.NoError(t, err)
		require.Eventually(t, func() bool {
			return fx.recorder.count(hooks.AwaitTypedInput) > 0
		}, 5*time.Second, 20*time.Millisecond)
		require.NoError(t, fx.rt.CancelRun(ctx, "run-temporal-cancel"))
		_, err = handle.Wait(ctx)
		require.Error(t, err)
		run, err := fx.rt.SessionStore.LoadRun(ctx, "run-temporal-cancel")
		require.NoError(t, err)
		require.Equal(t, session.RunStatusCanceled, run.Status)
	})
	t.Run("fixed terminal plan crosses Temporal boundaries", func(t *testing.T) {
		ctx, cancel := temporalScenarioContext(t)
		defer cancel()
		eng := newTemporalAcceptanceEngine(t, server.Client())
		fx := newFeatureRuntime(t, agentsruntime.WithEngine(eng))
		exec := newRecordingWorkflowExecutor()
		registerCoordinatorToolsets(t, ctx, fx.rt, exec)
		require.NoError(t, coordinator.RegisterCoordinatorAgent(ctx, fx.rt, coordinator.CoordinatorAgentConfig{Planner: terminalCapPlanner{}}))
		_, err := fx.rt.CreateSession(ctx, "sess-temporal-terminal")
		require.NoError(t, err)

		terminalCall := func(reason string) agentsruntime.LimitTerminalCall {
			return agentsruntime.LimitTerminalCall{
				Name: workflow.Finalize, Payload: rawjson.Message(fmt.Sprintf(`{"reason":%q}`, reason)),
			}
		}
		out, err := coordinator.NewClient(fx.rt).Run(
			ctx,
			"sess-temporal-terminal",
			[]*model.Message{{Role: model.ConversationRoleUser, Parts: []model.Part{model.TextPart{Text: "finish at the cap"}}}},
			agentsruntime.WithRunID("run-temporal-terminal"),
			agentsruntime.WithRunMaxToolCalls(1),
			agentsruntime.WithLimitTerminalPlans(agentsruntime.LimitTerminalPlans{
				TimeBudget:  terminalCall("time_budget"),
				ToolCallCap: terminalCall("tool_call_cap"),
				RecoveryCap: terminalCall("recovery_cap"),
			}),
		)
		require.NoError(t, err)
		require.NotNil(t, out.FinalToolResult)
		require.Equal(t, workflow.Finalize, out.FinalToolResult.Name)
		calls := exec.callsSnapshot()
		require.Len(t, calls, 1)
		require.Equal(t, workflow.Finalize, calls[0].Name)
		require.NotEmpty(t, calls[0].ToolCallID)
		require.Equal(t, string(planner.TerminationReasonToolCap), calls[0].Labels[agentsruntime.FinalizationReasonLabel])
	})
}

func TestFileEffectLedger(t *testing.T) {
	t.Run("concurrent commits publish once", func(t *testing.T) {
		ledger := &fileEffectLedger{dir: t.TempDir()}
		const callers = 16
		results := make(chan bool, callers)
		errs := make(chan error, callers)
		var wg sync.WaitGroup
		for range callers {
			wg.Add(1)
			go func() {
				defer wg.Done()
				committed, err := ledger.commit("run-concurrent")
				results <- committed
				errs <- err
			}()
		}
		wg.Wait()
		close(results)
		close(errs)

		for err := range errs {
			require.NoError(t, err)
		}
		commits := 0
		for committed := range results {
			if committed {
				commits++
			}
		}
		require.Equal(t, 1, commits)
		count, err := ledger.commitCount()
		require.NoError(t, err)
		require.Equal(t, 1, count)
	})

	t.Run("failed commit leaves no marker", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "missing")
		ledger := &fileEffectLedger{dir: dir}
		committed, err := ledger.commit("run-failed")
		require.Error(t, err)
		require.False(t, committed)
		_, err = os.Stat(dir)
		require.ErrorIs(t, err, os.ErrNotExist)
	})
}

func newTemporalAcceptanceEngine(t *testing.T, temporalClient client.Client) *temporalengine.Engine {
	t.Helper()
	eng, err := temporalengine.NewWorker(temporalengine.Options{
		Client:        temporalClient,
		ClientOptions: &client.Options{DataConverter: temporalengine.NewAgentDataConverter(nil)},
		WorkerOptions: temporalengine.WorkerOptions{
			TaskQueue: "agent-features-acceptance",
		},
		Instrumentation: temporalengine.InstrumentationOptions{
			DisableTracing: true,
			DisableMetrics: true,
		},
	})
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, eng.Close())
	})
	return eng
}

func newRetryIdempotencyPlanner(ledger *fileEffectLedger) *retryIdempotencyPlanner {
	return &retryIdempotencyPlanner{ledger: ledger}
}

func temporalScenarioContext(t *testing.T) (context.Context, context.CancelFunc) {
	t.Helper()
	return context.WithTimeout(t.Context(), 45*time.Second)
}

func testTemporalWorkerReplacement(
	t *testing.T,
	temporalClient client.Client,
	firstSessions session.Store,
	firstRunEvents runlog.Store,
	replacementStores func() (session.Store, runlog.Store),
	afterFirstWorker func(),
) {
	t.Helper()
	ctx, cancel := temporalScenarioContext(t)
	defer cancel()
	firstExec := newRecordingWorkflowExecutor()
	deadline, ok := ctx.Deadline()
	require.True(t, ok)

	firstEngine, err := temporalengine.NewWorker(temporalengine.Options{
		Client: temporalClient,
		WorkerOptions: temporalengine.WorkerOptions{
			TaskQueue: "agent-features-acceptance",
		},
		Instrumentation: temporalengine.InstrumentationOptions{
			DisableTracing: true,
			DisableMetrics: true,
		},
	})
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, firstEngine.Close())
	})
	first := newFeatureRuntime(
		t,
		agentsruntime.WithEngine(firstEngine),
		agentsruntime.WithSessionStore(firstSessions),
		agentsruntime.WithRunEventStore(firstRunEvents),
	)
	registerCoordinatorToolsets(t, ctx, first.rt, firstExec)
	require.NoError(t, coordinator.RegisterCoordinatorAgent(ctx, first.rt, coordinator.CoordinatorAgentConfig{}))
	_, err = first.rt.CreateSession(ctx, "sess-temporal-restart")
	require.NoError(t, err)
	handle, err := coordinator.NewClient(first.rt).Start(
		ctx,
		"sess-temporal-restart",
		[]*model.Message{{Role: model.ConversationRoleUser, Parts: []model.Part{model.TextPart{Text: "restart"}}}},
		agentsruntime.WithRunID("run-temporal-restart"),
	)
	require.NoError(t, err)
	defer func() {
		if !t.Failed() {
			return
		}
		diagnosticCtx, diagnosticCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer diagnosticCancel()
		description, describeErr := temporalClient.DescribeWorkflowExecution(diagnosticCtx, "run-temporal-restart", "")
		if describeErr != nil {
			t.Logf("workflow description failed: %v", describeErr)
			return
		}
		t.Logf("replacement workflow: status=%s pending activities=%v", description.WorkflowExecutionInfo.Status, description.PendingActivities)
		logTemporalAwaitFailure(t, temporalClient, first, "run-temporal-restart")
	}()
	// A published prompt precedes the activity acknowledgement and the workflow
	// task that enters the await. Close only at that durable, idle boundary
	// stopping an active workflow task can strand queries until its timeout.
	require.EventuallyWithT(t, func(collect *assert.CollectT) {
		if !assert.Positive(collect, first.recorder.count(hooks.AwaitTypedInput)) || !assert.Positive(collect, first.recorder.count(hooks.RunPaused)) {
			return
		}
		description, err := temporalClient.DescribeWorkflowExecution(ctx, "run-temporal-restart", "")
		if !assert.NoError(collect, err) {
			return
		}
		assert.Empty(collect, description.PendingActivities)
		assert.Nil(collect, description.PendingWorkflowTask)
	}, time.Until(deadline), 20*time.Millisecond)
	firstPage, err := firstRunEvents.List(ctx, "run-temporal-restart", "", 100)
	require.NoError(t, err)
	require.NotEmpty(t, firstPage.Events)
	preReplacementKeys := make(map[string]struct{}, len(firstPage.Events))
	for _, event := range firstPage.Events {
		preReplacementKeys[event.EventKey] = struct{}{}
	}
	require.NoError(t, firstEngine.Close())
	afterFirstWorker()
	secondSessions, secondRunEvents := replacementStores()

	secondEngine := newTemporalAcceptanceEngine(t, temporalClient)
	secondExec := newRecordingWorkflowExecutor()
	second := newFeatureRuntime(
		t,
		agentsruntime.WithEngine(secondEngine),
		agentsruntime.WithSessionStore(secondSessions),
		agentsruntime.WithRunEventStore(secondRunEvents),
		// Tool references survive worker replacement in the shared root scope.
		agentsruntime.WithRunStore(first.rt.RunStore),
	)
	registerCoordinatorToolsets(t, ctx, second.rt, secondExec)
	require.NoError(t, coordinator.RegisterCoordinatorAgent(ctx, second.rt, coordinator.CoordinatorAgentConfig{}))
	require.NoError(t, second.rt.Seal(ctx))
	require.NoError(t, second.rt.ProvideTypedInput(ctx, typedInputAnswer("run-temporal-restart")))
	require.Eventually(t, func() bool {
		return second.recorder.count(hooks.AwaitConfirmation) > 0
	}, time.Until(deadline), 20*time.Millisecond)
	require.NoError(t, second.rt.ProvideConfirmation(ctx, &api.ConfirmationDecision{
		RunID:       "run-temporal-restart",
		Approved:    true,
		RequestedBy: "fixture-reviewer",
	}))
	out, err := handle.Wait(ctx)
	require.NoError(t, err)
	require.Equal(t, "generated workflow complete", messageText(out.Final))
	events, err := agentsruntime.LoadRunToolEvents(ctx, second.rt.RunStore, out.RunID, out.ToolEventsRef)
	require.NoError(t, err)
	require.Len(t, events, out.ToolEventCount)
	require.Contains(t, toolEventCallIDs(events), "draft")

	run, err := secondSessions.LoadRun(ctx, "run-temporal-restart")
	require.NoError(t, err)
	require.Equal(t, session.RunStatusCompleted, run.Status)
	page, err := secondRunEvents.List(ctx, "run-temporal-restart", "", 100)
	require.NoError(t, err)
	require.NotEmpty(t, page.Events)
	keyCounts := make(map[string]int, len(page.Events))
	for _, event := range page.Events {
		keyCounts[event.EventKey]++
		require.Equal(t, 1, keyCounts[event.EventKey], event.EventKey)
	}
	for eventKey := range preReplacementKeys {
		require.Equal(t, 1, keyCounts[eventKey], eventKey)
	}
}

func testTemporalSignalTimeoutRace(t *testing.T, temporalClient client.Client) {
	t.Helper()
	ctx, cancel := temporalScenarioContext(t)
	defer cancel()
	eng := newTemporalAcceptanceEngine(t, temporalClient)
	fx := newFeatureRuntime(t, agentsruntime.WithEngine(eng))
	registerCoordinatorToolsets(t, ctx, fx.rt, newRecordingWorkflowExecutor())
	require.NoError(t, coordinator.RegisterCoordinatorAgent(ctx, fx.rt, coordinator.CoordinatorAgentConfig{Planner: signalTimeoutPlanner{}}))
	require.NoError(t, fx.rt.Seal(ctx))

	const workflowTimeout = 2 * time.Second
	offsets := []time.Duration{0, workflowTimeout / 2, workflowTimeout - workflowTimeout/20, workflowTimeout + time.Nanosecond}
	completed := 0
	timedOut := 0
	for i, offset := range offsets {
		runID := fmt.Sprintf("run-signal-timeout-%d", i)
		sessionID := fmt.Sprintf("sess-signal-timeout-%d", i)
		_, err := fx.rt.CreateSession(ctx, sessionID)
		require.NoError(t, err)
		startedAt := time.Now()
		runTimeout := workflowTimeout
		if offset == 0 {
			runTimeout = 0 // State-synchronized completion control, bounded by ctx.
		}
		handle, err := temporalClient.ExecuteWorkflow(ctx, client.StartWorkflowOptions{
			ID:                 runID,
			TaskQueue:          coordinator.DefaultTaskQueue,
			WorkflowRunTimeout: runTimeout,
		}, coordinator.WorkflowName, &agentsruntime.RunInput{
			WorkflowProtocolVersion: api.WorkflowProtocolVersion,
			AgentID:                 coordinator.AgentID,
			RunID:                   runID,
			RootRunID:               runID,
			SessionID:               sessionID,
			Messages:                []*model.Message{{Role: model.ConversationRoleUser, Parts: []model.Part{model.TextPart{Text: "race"}}}},
		})
		require.NoError(t, err)
		if offset == 0 {
			require.NoError(t, fx.recorder.waitForHooks(ctx, runID, hooks.AwaitTypedInput))
		}
		// Timed cases deliberately race startup as well as signal delivery.
		// A late worker may time out before publishing its await; that is a valid
		// race outcome, while the control above proves successful resumption.
		answerRef, err := fx.rt.RunStore.Put(ctx, runID, []byte(`{"ok":true}`))
		require.NoError(t, err)
		var out *api.RunOutput
		var waitErr error
		var signalErr error
		if offset > workflowTimeout {
			waitErr = handle.Get(ctx, &out)
			signalErr = temporalClient.SignalWorkflow(ctx, runID, "", api.SignalProvideTypedInput, &api.TypedInputAnswer{
				RunID:      runID,
				ID:         "signal-race",
				PayloadRef: answerRef,
			})
		} else {
			if remaining := offset - time.Since(startedAt); remaining > 0 {
				timer := time.NewTimer(remaining)
				select {
				case <-ctx.Done():
					timer.Stop()
					require.NoError(t, ctx.Err())
				case <-timer.C:
				}
			}
			signalErr = temporalClient.SignalWorkflow(ctx, runID, "", api.SignalProvideTypedInput, &api.TypedInputAnswer{
				RunID:      runID,
				ID:         "signal-race",
				PayloadRef: answerRef,
			})
			waitErr = handle.Get(ctx, &out)
		}
		status, statusErr := eng.QueryRunStatus(ctx, runID)
		require.NoError(t, statusErr)
		switch status {
		case engine.RunStatusCompleted:
			require.NoError(t, signalErr)
			require.NoError(t, waitErr)
			require.Equal(t, "signal won", messageText(out.Final))
			completed++
		case engine.RunStatusTimedOut:
			require.Error(t, waitErr)
			timedOut++
		case engine.RunStatusPending, engine.RunStatusRunning, engine.RunStatusFailed, engine.RunStatusCanceled, engine.RunStatusPaused:
			require.Failf(t, "unexpected terminal status", "run %s ended as %s (signal error: %v, wait error: %v)", runID, status, signalErr, waitErr)
		default:
			require.Failf(t, "unexpected terminal status", "run %s ended as %s (signal error: %v, wait error: %v)", runID, status, signalErr, waitErr)
		}
		snapshot, err := fx.rt.GetRunSnapshot(ctx, runID)
		require.NoError(t, err)
		runMeta, err := fx.rt.SessionStore.LoadRun(ctx, runID)
		require.NoError(t, err)
		// Workflow completion and the server-enforced timeout are separate
		// durable commits at this boundary. If the runtime commits completion
		// first, that monotonic terminal result remains authoritative even when
		// Temporal records the workflow as timed out immediately afterward.
		switch snapshot.Status {
		case run.StatusCompleted:
			require.Contains(t, []engine.RunStatus{engine.RunStatusCompleted, engine.RunStatusTimedOut}, status)
			require.Equal(t, session.RunStatusCompleted, runMeta.Status)
		case run.StatusFailed:
			require.Equal(t, engine.RunStatusTimedOut, status)
			require.Equal(t, session.RunStatusFailed, runMeta.Status)
		case run.StatusPending, run.StatusRunning, run.StatusCanceled, run.StatusPaused:
			require.Failf(t, "stranded canonical run status", "run %s remained %s after engine terminal status %s", runID, snapshot.Status, status)
		default:
			require.Failf(t, "stranded canonical run status", "run %s remained %s after engine terminal status %s", runID, snapshot.Status, status)
		}
	}
	// Require both outcomes so late setup/signals cannot pass with only timeouts.
	require.GreaterOrEqual(t, completed, 1, "at least one answer must beat the workflow timeout")
	require.GreaterOrEqual(t, timedOut, 1, "at least one workflow timeout must beat the answer")
}

func (signalTimeoutPlanner) PlanStart(context.Context, *planner.PlanInput) (*planner.PlanResult, error) {
	return &planner.PlanResult{Await: planner.NewAwait(
		planner.AwaitTypedInputItem(&planner.AwaitTypedInput{
			ID:     "signal-race",
			Title:  "Signal race",
			Schema: rawjson.Message([]byte(`{"type":"object"}`)),
		}),
	)}, nil
}

func (signalTimeoutPlanner) PlanResume(_ context.Context, input *planner.PlanResumeInput) (*planner.PlanResult, error) {
	if input == nil || len(input.TypedInputs) != 1 {
		return nil, errors.New("signal-timeout planner expected one typed input")
	}
	return &planner.PlanResult{FinalResponse: &planner.FinalResponse{Message: &model.Message{
		Role:  model.ConversationRoleAssistant,
		Parts: []model.Part{model.TextPart{Text: "signal won"}},
	}}}, nil
}

func (terminalCapPlanner) PlanStart(context.Context, *planner.PlanInput) (*planner.PlanResult, error) {
	return &planner.PlanResult{ToolCalls: []planner.ToolRequest{
		{Name: workflow.Draft, Payload: rawjson.Message(`{"topic":"loom"}`)},
		{Name: workflow.Review, Payload: rawjson.Message(`{"strict":true}`)},
	}}, nil
}

func (terminalCapPlanner) PlanResume(context.Context, *planner.PlanResumeInput) (*planner.PlanResult, error) {
	return nil, errors.New("unexpected terminal-cap planner resume")
}

func typedInputAnswer(runID string) *api.TypedInputAnswer {
	return &api.TypedInputAnswer{
		RunID:   runID,
		ID:      "approval",
		Payload: rawjson.Message([]byte(`{"content-type":"application/json"}`)),
	}
}

func (l *fileEffectLedger) commit(key string) (bool, error) {
	digest := sha256.Sum256([]byte(key))
	path := filepath.Join(l.dir, hex.EncodeToString(digest[:])+".commit")
	err := os.Mkdir(path, 0o700)
	if errors.Is(err, os.ErrExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func (l *fileEffectLedger) commitCount() (int, error) {
	entries, err := os.ReadDir(l.dir)
	if err != nil {
		return 0, err
	}
	return len(entries), nil
}

func (p *retryIdempotencyPlanner) PlanStart(_ context.Context, input *planner.PlanInput) (*planner.PlanResult, error) {
	p.mu.Lock()
	p.attempts++
	attempt := p.attempts
	p.mu.Unlock()
	if _, err := p.ledger.commit(input.RunContext.RunID); err != nil {
		return nil, err
	}
	if attempt == 1 {
		return nil, errors.New("late planner failure")
	}
	return &planner.PlanResult{FinalResponse: &planner.FinalResponse{
		Message: &model.Message{
			Role:  model.ConversationRoleAssistant,
			Parts: []model.Part{model.TextPart{Text: "retried safely"}},
		},
	}}, nil
}

func (p *retryIdempotencyPlanner) PlanResume(context.Context, *planner.PlanResumeInput) (*planner.PlanResult, error) {
	return nil, errors.New("unexpected planner resume")
}

func (p *retryIdempotencyPlanner) attemptCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.attempts
}

func (silentTemporalLogger) Debug(string, ...any) {}
func (silentTemporalLogger) Info(string, ...any)  {}
func (silentTemporalLogger) Warn(string, ...any)  {}
func (silentTemporalLogger) Error(string, ...any) {}
