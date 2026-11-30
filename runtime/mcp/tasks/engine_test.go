package tasks

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	mcpruntime "github.com/CaliLuke/loom-mcp/v2/runtime/mcp"
	"github.com/CaliLuke/selvedge"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testPoll = 20 * time.Millisecond

func newTestEngine(t *testing.T, ttl time.Duration, attempt mcpruntime.TaskAttempt) *Engine {
	t.Helper()
	app := selvedge.NewApp(
		selvedge.WithDatabase("file:"+filepath.Join(t.TempDir(), "tasks.db")),
		selvedge.WithMaxPollInterval(testPoll),
		selvedge.WithActivityPollInterval(testPoll),
	)
	engine, err := NewEngine("engine-test", Options{App: app, TTL: ttl, PollInterval: testPoll}, attempt)
	require.NoError(t, err)
	require.NoError(t, app.Start(context.Background()))
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		require.NoError(t, app.Shutdown(ctx))
	})
	return engine
}

func waitStatus(t *testing.T, engine *Engine, id string, status mcpruntime.TaskStatus) mcpruntime.Task {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		task, err := engine.Get(context.Background(), "alice", id)
		require.NoError(t, err)
		if task.Status == status {
			return task
		}
		if time.Now().After(deadline) {
			t.Fatalf("task %s: want status %q, last %q", id, status, task.Status)
		}
		time.Sleep(testPoll)
	}
}

func TestEngineCompletesTask(t *testing.T) {
	engine := newTestEngine(t, 0, func(_ context.Context, in mcpruntime.TaskAttemptInput) (mcpruntime.TaskAttemptOutput, error) {
		return mcpruntime.TaskAttemptOutput{Result: json.RawMessage(`{"tool":"` + in.Tool + `"}`)}, nil
	})
	created, err := engine.Create(context.Background(), "alice", "sum", json.RawMessage(`{}`))
	require.NoError(t, err)
	assert.Equal(t, mcpruntime.TaskStatusWorking, created.Status)
	assert.Nil(t, created.TTLMs, "an unlimited task reports ttlMs null")
	done := waitStatus(t, engine, created.TaskID, mcpruntime.TaskStatusCompleted)
	assert.JSONEq(t, `{"tool":"sum"}`, string(done.Result))
}

// inputThenResult asks for one input round, then returns the answer.
func inputThenResult(_ context.Context, in mcpruntime.TaskAttemptInput) (mcpruntime.TaskAttemptOutput, error) {
	if len(in.InputResponses) == 0 {
		return mcpruntime.TaskAttemptOutput{
			InputRequests: map[string]json.RawMessage{"k0": json.RawMessage(`{"method":"elicitation/create","params":{}}`)},
			RequestState:  "state-1",
		}, nil
	}
	if in.RequestState != "state-1" {
		return mcpruntime.TaskAttemptOutput{Error: &mcpruntime.TaskError{Code: -32602, Message: "lost request state"}}, nil
	}
	return mcpruntime.TaskAttemptOutput{Result: in.InputResponses["k0"]}, nil
}

func TestEngineLookupsAreOwnerScoped(t *testing.T) {
	engine := newTestEngine(t, 0, inputThenResult)
	ctx := context.Background()
	created, err := engine.Create(ctx, "alice", "approve", nil)
	require.NoError(t, err)
	waitStatus(t, engine, created.TaskID, mcpruntime.TaskStatusInputRequired)
	cases := []struct {
		name  string
		owner string
		id    string
	}{
		{name: "other owner", owner: "bob", id: created.TaskID},
		{name: "unknown id", owner: "alice", id: "missing"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := engine.Get(ctx, tc.owner, tc.id)
			require.ErrorIs(t, err, mcpruntime.ErrTaskNotFound)
			require.ErrorIs(t, engine.Update(ctx, tc.owner, tc.id, map[string]json.RawMessage{"k0": json.RawMessage(`{}`)}, nil), mcpruntime.ErrTaskNotFound)
			require.ErrorIs(t, engine.Cancel(ctx, tc.owner, tc.id), mcpruntime.ErrTaskNotFound)
		})
	}
	task, err := engine.Get(ctx, "alice", created.TaskID)
	require.NoError(t, err)
	assert.Equal(t, mcpruntime.TaskStatusInputRequired, task.Status, "rejected requests never change the task")
}

func TestEngineInputRoundIsFenced(t *testing.T) {
	engine := newTestEngine(t, 0, inputThenResult)
	ctx := context.Background()
	created, err := engine.Create(ctx, "alice", "approve", nil)
	require.NoError(t, err)
	waiting := waitStatus(t, engine, created.TaskID, mcpruntime.TaskStatusInputRequired)
	assert.Contains(t, waiting.InputRequests, "k0")

	stale := updateSignal{Round: 99, Responses: map[string]json.RawMessage{"k0": json.RawMessage(`"stale"`)}}
	require.NoError(t, engine.app.Signal(ctx, created.TaskID, updateChannel, stale))
	require.NoError(t, engine.Update(ctx, "alice", created.TaskID, map[string]json.RawMessage{"unissued": json.RawMessage(`"x"`)}, nil))
	rejected := errors.New("bad response")
	err = engine.Update(ctx, "alice", created.TaskID, map[string]json.RawMessage{"k0": json.RawMessage(`"bad"`)},
		func(string, json.RawMessage, json.RawMessage) error { return rejected })
	require.ErrorIs(t, err, rejected, "a response that fails validation is rejected")
	time.Sleep(5 * testPoll)
	task, err := engine.Get(ctx, "alice", created.TaskID)
	require.NoError(t, err)
	assert.Equal(t, mcpruntime.TaskStatusInputRequired, task.Status, "stale rounds, unissued keys and invalid responses are not answers")

	require.NoError(t, engine.Update(ctx, "alice", created.TaskID, map[string]json.RawMessage{"k0": json.RawMessage(`"yes"`)}, nil))
	done := waitStatus(t, engine, created.TaskID, mcpruntime.TaskStatusCompleted)
	assert.JSONEq(t, `"yes"`, string(done.Result))
}

func TestEngineCancel(t *testing.T) {
	t.Run("waiting for input cancels at once", func(t *testing.T) {
		engine := newTestEngine(t, 0, inputThenResult)
		ctx := context.Background()
		created, err := engine.Create(ctx, "alice", "approve", nil)
		require.NoError(t, err)
		waitStatus(t, engine, created.TaskID, mcpruntime.TaskStatusInputRequired)
		require.NoError(t, engine.Cancel(ctx, "alice", created.TaskID))
		task, err := engine.Get(ctx, "alice", created.TaskID)
		require.NoError(t, err)
		assert.Equal(t, mcpruntime.TaskStatusCancelled, task.Status)
		assert.Empty(t, task.InputRequests)
		waitStatus(t, engine, created.TaskID, mcpruntime.TaskStatusCancelled)
	})
	t.Run("terminal task only acknowledges", func(t *testing.T) {
		engine := newTestEngine(t, 0, func(context.Context, mcpruntime.TaskAttemptInput) (mcpruntime.TaskAttemptOutput, error) {
			return mcpruntime.TaskAttemptOutput{Result: json.RawMessage(`{}`)}, nil
		})
		ctx := context.Background()
		created, err := engine.Create(ctx, "alice", "sum", nil)
		require.NoError(t, err)
		waitStatus(t, engine, created.TaskID, mcpruntime.TaskStatusCompleted)
		require.NoError(t, engine.Cancel(ctx, "alice", created.TaskID))
		require.NoError(t, engine.Update(ctx, "alice", created.TaskID, map[string]json.RawMessage{"k0": json.RawMessage(`{}`)}, nil))
		task, err := engine.Get(ctx, "alice", created.TaskID)
		require.NoError(t, err)
		assert.Equal(t, mcpruntime.TaskStatusCompleted, task.Status)
	})
	t.Run("running attempt observes cancellation", func(t *testing.T) {
		started := make(chan struct{})
		engine := newTestEngine(t, 0, func(ctx context.Context, _ mcpruntime.TaskAttemptInput) (mcpruntime.TaskAttemptOutput, error) {
			close(started)
			<-ctx.Done()
			return mcpruntime.TaskAttemptOutput{}, ctx.Err()
		})
		ctx := context.Background()
		created, err := engine.Create(ctx, "alice", "sum", nil)
		require.NoError(t, err)
		<-started
		require.NoError(t, engine.Cancel(ctx, "alice", created.TaskID))
		waitStatus(t, engine, created.TaskID, mcpruntime.TaskStatusCancelled)
	})
}

func TestEngineExpiry(t *testing.T) {
	engine := newTestEngine(t, 150*time.Millisecond, inputThenResult)
	ctx := context.Background()
	created, err := engine.Create(ctx, "alice", "approve", nil)
	require.NoError(t, err)
	require.NotNil(t, created.TTLMs)
	assert.Equal(t, int64(150), *created.TTLMs)
	time.Sleep(200 * time.Millisecond)
	_, err = engine.Get(ctx, "alice", created.TaskID)
	require.ErrorIs(t, err, mcpruntime.ErrTaskExpired)
	assert.ErrorIs(t, engine.Cancel(ctx, "alice", created.TaskID), mcpruntime.ErrTaskExpired)
}

func TestEngineAttemptContextFailure(t *testing.T) {
	app := selvedge.NewApp(
		selvedge.WithDatabase("file:"+filepath.Join(t.TempDir(), "tasks.db")),
		selvedge.WithMaxPollInterval(testPoll),
		selvedge.WithActivityPollInterval(testPoll),
	)
	engine, err := NewEngine("context-test", Options{
		App: app,
		AttemptContext: func(context.Context, string) (context.Context, error) {
			return nil, errors.New("revoked")
		},
	}, func(context.Context, mcpruntime.TaskAttemptInput) (mcpruntime.TaskAttemptOutput, error) {
		t.Error("the attempt must not run without its owner context")
		return mcpruntime.TaskAttemptOutput{}, nil
	})
	require.NoError(t, err)
	require.NoError(t, app.Start(context.Background()))
	t.Cleanup(func() {
		require.NoError(t, app.Shutdown(context.Background()))
	})
	created, err := engine.Create(context.Background(), "alice", "sum", nil)
	require.NoError(t, err)
	failed := waitStatus(t, engine, created.TaskID, mcpruntime.TaskStatusFailed)
	require.NotNil(t, failed.Error)
	assert.Equal(t, int64(internalCode), failed.Error.Code)
	assert.Equal(t, DefaultPollInterval.Milliseconds(), failed.PollIntervalMs)
}

func TestNewEngineRejectsInvalidOptions(t *testing.T) {
	app := selvedge.NewApp()
	attempt := func(context.Context, mcpruntime.TaskAttemptInput) (mcpruntime.TaskAttemptOutput, error) {
		return mcpruntime.TaskAttemptOutput{}, nil
	}
	cases := []struct {
		name    string
		server  string
		opts    Options
		attempt mcpruntime.TaskAttempt
	}{
		{name: "no app", server: "s", opts: Options{}, attempt: attempt},
		{name: "no name", server: " ", opts: Options{App: app}, attempt: attempt},
		{name: "no attempt", server: "s", opts: Options{App: app}},
		{name: "negative ttl", server: "s", opts: Options{App: app, TTL: -time.Second}, attempt: attempt},
		{name: "negative poll", server: "s", opts: Options{App: app, PollInterval: -time.Second}, attempt: attempt},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := NewEngine(tc.server, tc.opts, tc.attempt)
			assert.Error(t, err)
		})
	}
}
