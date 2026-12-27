package sdkbridge

import (
	"context"
	"strconv"
	"testing"
	"time"

	mcpruntime "github.com/CaliLuke/loom-mcp/v2/runtime/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSessionStateLifecycle(t *testing.T) {
	principal := "alice"
	state := NewSessionState(func(context.Context) string { return principal })
	ctx := mcpruntime.WithSessionID(context.Background(), "session-1")

	assert.False(t, state.IsInitialized(ctx))
	require.ErrorIs(t, state.AssertPrincipal(ctx, "session-1"), errInvalidSessionID)

	state.MarkInitialized("session-1")
	state.CapturePrincipal(ctx, "session-1")
	assert.True(t, state.IsInitialized(ctx))
	require.NoError(t, state.AssertPrincipal(ctx, "session-1"))

	principal = "bob"
	state.CapturePrincipal(ctx, "session-1")
	require.ErrorIs(t, state.AssertPrincipal(ctx, "session-1"), errSessionPrincipalMismatch)

	state.Clear("session-1")
	assert.False(t, state.IsInitialized(ctx))
	require.ErrorIs(t, state.AssertPrincipal(ctx, "session-1"), errInvalidSessionID)
}

func TestSessionStateEvictsOldestSessionAndItsPrincipal(t *testing.T) {
	ctx := t.Context()
	now := time.Unix(0, 0)
	principal := "alice"
	state := NewSessionState(func(context.Context) string { return principal })
	state.now = func() time.Time { return now }
	state.MarkInitialized("refreshed")
	state.CapturePrincipal(ctx, "refreshed")
	now = now.Add(time.Second)
	state.MarkInitialized("oldest")
	state.CapturePrincipal(ctx, "oldest")
	now = now.Add(time.Second)
	for i := 2; i < maxSessions; i++ {
		state.MarkInitialized(strconv.Itoa(i))
	}
	state.MarkInitialized("refreshed")
	require.NoError(t, state.AssertPrincipal(ctx, "oldest"))

	state.MarkInitialized("new")
	require.ErrorIs(t, state.AssertPrincipal(ctx, "oldest"), errInvalidSessionID)
	require.NoError(t, state.AssertPrincipal(ctx, "refreshed"))
	assert.True(t, state.IsInitialized(mcpruntime.WithSessionID(ctx, "new")))

	principal = "bob"
	state.MarkInitialized("oldest")
	state.CapturePrincipal(ctx, "oldest")
	require.NoError(t, state.AssertPrincipal(ctx, "oldest"))
}

func TestSessionStateRequiresConfiguredPrincipalBinding(t *testing.T) {
	state := NewSessionState(func(context.Context) string { return "" })
	state.MarkInitialized("session-1")

	require.ErrorIs(t, state.AssertPrincipal(context.Background(), "session-1"), errSessionPrincipalBindingMissing)
}

func TestSessionStatePrunesExpiredSessions(t *testing.T) {
	now := time.Date(2026, time.July, 1, 0, 0, 0, 0, time.UTC)
	state := NewSessionState(nil)
	state.now = func() time.Time { return now }
	state.MarkInitialized("expired")

	now = now.Add(sessionTTL)
	require.ErrorIs(t, state.AssertPrincipal(context.Background(), "expired"), errInvalidSessionID)
}
