package clientinfra_test

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CaliLuke/loom-mcp/v2/runtime/agent/runstore"
	"github.com/CaliLuke/loom-mcp/v2/runtime/agent/session"
	"github.com/CaliLuke/loom-mcp/v2/runtime/agent/session/sessiontest"
	"github.com/stretchr/testify/require"
	"go.mongodb.org/mongo-driver/v2/event"
)

func TestMongoContinuationCrashAtomicity(t *testing.T) {
	var inject atomic.Bool
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	// Test-only fault hook: cancel after the insert acknowledgement, before the
	// head update. Mongo must abort both writes in the same transaction.
	monitor := &event.CommandMonitor{Succeeded: func(_ context.Context, e *event.CommandSucceededEvent) {
		if e.CommandName == "insert" && inject.CompareAndSwap(true, false) {
			cancel()
		}
	}}
	client := newMonitoredSessionClient(t, monitor)
	cs, ok := any(client).(session.ContinuationStore)
	require.True(t, ok)
	_, err := client.CreateSession(t.Context(), integrationSessionID, time.Now())
	require.NoError(t, err)
	err = sessiontest.CheckContinuation(t.Context(), cs, integrationSessionID, func(_ context.Context, next session.Continuation) error {
		inject.Store(true)
		_, crashErr := cs.AdvanceContinuation(ctx, integrationSessionID, nil, next)
		insertAcknowledged := !inject.Swap(false)
		require.True(t, insertAcknowledged, "crash must occur after the body insert")
		return crashErr
	})
	require.NoError(t, err)
}

func TestMongoContinuationConformance(t *testing.T) {
	client := newMonitoredSessionClient(t, nil)
	_, err := client.CreateSession(t.Context(), integrationSessionID, time.Now())
	require.NoError(t, err)
	require.NoError(t, sessiontest.CheckContinuation(t.Context(), client, integrationSessionID))
}

func TestMongoContinuationConcurrentRounds(t *testing.T) {
	client := newMonitoredSessionClient(t, nil)
	_, err := client.CreateSession(t.Context(), integrationSessionID, time.Now())
	require.NoError(t, err)
	require.NoError(t, sessiontest.CheckContinuationRounds(t.Context(), client, integrationSessionID))
}

func TestMongoContinuationConcurrentSameID(t *testing.T) {
	for _, tc := range []struct {
		name string
		want session.AdvanceOutcome
	}{{"identical", session.AlreadyPublished}, {"different", session.Conflict}} {
		t.Run(tc.name, func(t *testing.T) {
			// Pause one transaction after its reads so both writers see an absent ID.
			reached, release := make(chan struct{}), make(chan struct{})
			unblock := sync.OnceFunc(func() { close(release) })
			defer unblock()
			signal := sync.OnceFunc(func() { close(reached) })
			client := newMonitoredSessionClient(t, &event.CommandMonitor{Started: func(ctx context.Context, cmd *event.CommandStartedEvent) {
				if cmd.CommandName == "insert" && ctx.Value(sessionBarrierKey{}) == true {
					signal()
					select {
					case <-release:
					case <-ctx.Done():
					}
				}
			}})
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			_, err := client.CreateSession(ctx, integrationSessionID, time.Now())
			require.NoError(t, err)
			winner := session.Continuation{ID: "shared", Pos: 1}
			delayed := winner
			if tc.want == session.Conflict {
				delayed.Visible = []runstore.Hash{"other"}
			}
			var outcome session.AdvanceOutcome
			var delayedErr error
			done := make(chan struct{})
			go func() {
				defer close(done)
				outcome, delayedErr = client.AdvanceContinuation(context.WithValue(ctx, sessionBarrierKey{}, true), integrationSessionID, nil, delayed)
			}()
			select {
			case <-reached:
			case <-done:
				t.Fatalf("first transaction ended before insert: %v", delayedErr)
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			published, err := client.AdvanceContinuation(ctx, integrationSessionID, nil, winner)
			unblock()
			<-done
			require.NoError(t, err)
			require.Equal(t, session.Published, published)
			require.NoError(t, delayedErr)
			require.Equal(t, tc.want, outcome)
			head, err := client.LoadContinuationHead(ctx, integrationSessionID)
			require.NoError(t, err)
			require.NotNil(t, head)
			want, err := session.EncodeContinuation(winner)
			require.NoError(t, err)
			got, err := session.EncodeContinuation(*head)
			require.NoError(t, err)
			require.Equal(t, want, got)
		})
	}
}
