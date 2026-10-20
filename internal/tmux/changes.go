package tmux

import (
	"context"
	"errors"

	gotmux "github.com/atomicstack/gotmuxcc/gotmuxcc"
)

// Change is a coarse hint, derived from one control-mode notification, that
// some tmux state the popup displays may have changed. Each flag names a
// snapshot kind worth fetching again; the backend coalesces hints and does the
// fetching.
type Change struct {
	Sessions bool
	Windows  bool
	Panes    bool
	// Reason is the notification name that produced the hint, for tracing.
	Reason string
}

// Any reports whether the change invalidates anything at all.
func (c Change) Any() bool {
	return c.Sessions || c.Windows || c.Panes
}

// paneSubscription names the refresh-client -B subscription the watcher
// installs for pane label fields that have no notification of their own
// (title, current command, size). A %subscription-changed carrying this name
// means a pane label may have changed.
const paneSubscription = "tpc-panes"

// ErrNotificationsUnavailable reports that the control-mode client cannot
// deliver notifications, so the caller must fall back to polling.
var ErrNotificationsUnavailable = errors.New("tmux: control-mode notifications unavailable")

// WatchChanges returns a stream of change hints for the server at socketPath,
// derived from the control-mode notifications on the shared connection. The
// channel closes when the stream ends (the connection was replaced or closed);
// everything may have changed by then.
//
// The vendored gotmuxcc does not yet expose its notification stream, so this
// returns ErrNotificationsUnavailable and the backend polls as before. It is a
// package-level var so tests can substitute a stream.
var WatchChanges = func(ctx context.Context, socketPath string) (<-chan Change, error) {
	return nil, ErrNotificationsUnavailable
}

// changeForEvent maps one control-mode event to the snapshots it invalidates.
// A zero Change means the event carries nothing the popup shows.
//
// Session labels embed the window count and window/pane display ids embed the
// session name, so anything that adds or removes a window, or renames a
// session, invalidates every kind. tmux only reports %window-*,
// %layout-change and %window-pane-changed for the session the control client
// is attached to; other sessions arrive as %unlinked-window-* and
// %sessions-changed, and pane-level changes there are left to the safety poll.
func changeForEvent(evt gotmux.Event) Change {
	var c Change
	switch n := evt.Notification().(type) {
	case *gotmux.SessionsChangedNotification, *gotmux.SessionRenamedNotification,
		*gotmux.WindowAddNotification, *gotmux.WindowCloseNotification,
		*gotmux.UnlinkedWindowAddNotification, *gotmux.UnlinkedWindowCloseNotification:
		c = Change{Sessions: true, Windows: true, Panes: true}
	case *gotmux.WindowRenamedNotification, *gotmux.UnlinkedWindowRenamedNotification,
		*gotmux.SessionWindowChangedNotification, *gotmux.LayoutChangeNotification,
		*gotmux.WindowPaneChangedNotification:
		c = Change{Windows: true, Panes: true}
	case *gotmux.ClientSessionChangedNotification, *gotmux.ClientDetachedNotification,
		*gotmux.SessionChangedNotification:
		c = Change{Sessions: true}
	case *gotmux.SubscriptionChangedNotification:
		if n.Name == paneSubscription {
			c = Change{Panes: true}
		}
	}
	if c.Any() {
		c.Reason = evt.Name
	}
	return c
}
