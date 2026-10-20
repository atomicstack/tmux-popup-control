package tmux

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/atomicstack/tmux-popup-control/internal/testutil"
)

// startWatchedServer starts an isolated server with one session that plays
// the popup's host session, and opens the change stream on it. The test is
// skipped while the vendored gotmuxcc cannot deliver notifications.
func startWatchedServer(t *testing.T, otherSessions ...string) (socket, sessionID string, changes <-chan Change) {
	t.Helper()
	testutil.RequireTmux(t)
	socket, cleanup, logDir := testutil.StartIsolatedTmuxServer(t)
	t.Cleanup(cleanup)
	t.Cleanup(func() { testutil.AssertNoServerCrash(t, logDir) })
	t.Setenv("TMUX_TMPDIR", filepath.Dir(socket))
	t.Cleanup(Shutdown)

	sessionID, err := NewSession(socket, "watched")
	if err != nil {
		t.Skipf("skipping: unable to create session (%v)", err)
	}
	for _, name := range otherSessions {
		if err := testutil.TmuxCommand(socket, "new-session", "-d", "-s", name).Run(); err != nil {
			t.Fatalf("create session %s: %v", name, err)
		}
	}
	// The launcher passes the host session id; the stream follows it so the
	// session-scoped notifications cover it.
	t.Setenv("TMUX_POPUP_CONTROL_SESSION_ID", sessionID)

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	changes, err = WatchChanges(ctx, socket)
	if err != nil {
		t.Fatalf("WatchChanges: %v", err)
	}
	return socket, sessionID, changes
}

// awaitChange waits for a change hint matching want and fails past the
// deadline. Hints that do not match (the subscriptions' first reports, say)
// are skipped.
func awaitChange(t *testing.T, changes <-chan Change, timeout time.Duration, want func(Change) bool) Change {
	t.Helper()
	deadline := time.After(timeout)
	for {
		select {
		case ch, ok := <-changes:
			if !ok {
				t.Fatalf("change stream closed before the expected hint arrived")
			}
			t.Logf("change: %+v", ch)
			if want(ch) {
				return ch
			}
		case <-deadline:
			t.Fatalf("no matching change hint within %v", timeout)
		}
	}
}

// TestWatchChangesReportsWindowAddIntegration drives the real notification
// stream: a window created on the server must produce a windows hint well
// inside the 1.5s the old poller needed.
func TestWatchChangesReportsWindowAddIntegration(t *testing.T) {
	socket, sessionID, changes := startWatchedServer(t)

	if err := testutil.TmuxCommand(socket, "new-window", "-d", "-t", sessionID+":", "-n", "added").Run(); err != nil {
		t.Fatalf("new-window: %v", err)
	}
	got := awaitChange(t, changes, time.Second, func(c Change) bool { return c.Windows })
	if !got.Sessions || !got.Panes {
		t.Fatalf("a new window changes the session's window count and the pane list too, got %+v", got)
	}
}

// TestWatchChangesReportsPaneTitleIntegration covers the subscription path:
// a pane title change has no notification of its own, so it arrives through
// the tpc-panes subscription tmux evaluates once a second.
func TestWatchChangesReportsPaneTitleIntegration(t *testing.T) {
	socket, sessionID, changes := startWatchedServer(t)

	// tmux reports a subscription's first value about a second after it is
	// registered (MONITOR_NOTIFY_INITIAL in control_add_sub); only a report
	// after that proves the retitle was seen.
	paneReport := func(c Change) bool {
		return c.Panes && !c.Windows && !c.Sessions && c.Reason == "subscription-changed"
	}
	awaitChange(t, changes, 3*time.Second, paneReport)

	if err := testutil.TmuxCommand(socket, "select-pane", "-t", sessionID+":", "-T", "retitled").Run(); err != nil {
		t.Fatalf("select-pane -T: %v", err)
	}
	awaitChange(t, changes, 3*time.Second, paneReport)
}

// TestWatchChangesReportsPaneTitleInOtherSessionIntegration is the case a
// per-pane subscription cannot cover: tmux evaluates those against the
// attached session only. The pane subscription is session-level with a
// server-wide loop, so a retitle in a session the control client is not
// attached to still arrives.
func TestWatchChangesReportsPaneTitleInOtherSessionIntegration(t *testing.T) {
	socket, _, changes := startWatchedServer(t, "elsewhere")

	paneReport := func(c Change) bool {
		return c.Panes && !c.Windows && !c.Sessions && c.Reason == "subscription-changed"
	}
	awaitChange(t, changes, 3*time.Second, paneReport) // the subscription's first value

	if err := testutil.TmuxCommand(socket, "select-pane", "-t", "elsewhere:", "-T", "retitled-elsewhere").Run(); err != nil {
		t.Fatalf("select-pane -T: %v", err)
	}
	awaitChange(t, changes, 3*time.Second, paneReport)
}

// TestWatchChangesStopsWithContextIntegration pins the lifetime contract the
// backend relies on: cancelling the context closes the stream.
func TestWatchChangesStopsWithContextIntegration(t *testing.T) {
	testutil.RequireTmux(t)
	socket, cleanup, _ := testutil.StartIsolatedTmuxServer(t)
	t.Cleanup(cleanup)
	t.Setenv("TMUX_TMPDIR", filepath.Dir(socket))
	t.Cleanup(Shutdown)

	ctx, cancel := context.WithCancel(context.Background())
	changes, err := WatchChanges(ctx, socket)
	if err != nil {
		cancel()
		t.Fatalf("WatchChanges: %v", err)
	}
	cancel()
	deadline := time.After(2 * time.Second)
	for {
		select {
		case _, ok := <-changes:
			if !ok {
				return
			}
		case <-deadline:
			t.Fatalf("change stream still open 2s after its context was cancelled")
		}
	}
}
