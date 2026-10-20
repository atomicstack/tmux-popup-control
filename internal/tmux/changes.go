package tmux

import (
	"context"
	"errors"
	"fmt"
	"strings"

	gotmux "github.com/atomicstack/gotmuxcc/gotmuxcc"
	"github.com/atomicstack/tmux-popup-control/internal/logging"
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

var changeAll = Change{Sessions: true, Windows: true, Panes: true}

const (
	// paneSubscription names a session-level refresh-client -B subscription
	// whose format loops over every session, window and pane on the server
	// (paneSubscriptionFormat). tmux evaluates per-pane subscriptions against
	// the attached session only, but the #{S:…} loop inside a session-level
	// one sees everything, so this is how pane titles, commands, sizes and
	// active flags in other sessions reach the popup. History counters are
	// left out on purpose: they change on every line of output and would
	// turn the subscription into a once-a-second poll; the safety poll keeps
	// them roughly current.
	paneSubscription = "tpc-panes"
	// topologySubscription names gotmuxcc's server-topology subscription, the
	// one signal a single connection gets for sessions, windows and panes
	// appearing or vanishing in sessions it is not attached to.
	topologySubscription = "tpc-topology"
)

// paneSubscriptionFormat is one record per pane on the server: id, title,
// current command, size and active flag.
const paneSubscriptionFormat = "#{S:#{W:#{P:#{pane_id}=#{pane_title}|#{pane_current_command}|#{pane_width}x#{pane_height}|#{?pane_active,1,0}/}}}"

// WatchChanges returns a stream of change hints for the server at socketPath,
// derived from the control-mode notifications on the shared connection. The
// channel closes when ctx ends or the client is shut down; the backend then
// falls back to polling. It is a package-level var so tests can substitute a
// stream.
//
// Before returning, the control client is pointed at the popup's host session
// (tmux sends %layout-change and %window-* only for the attached session, and
// gotmuxcc attaches wherever tmux's attach-session lands, so this is what makes
// the user's own session report instantly) and the two subscriptions are
// registered. The client flags, the session and the subscriptions all live on
// the tmux client and die with the connection, so they are applied again after
// every reconnect.
var WatchChanges = watchChanges

func watchChanges(ctx context.Context, socketPath string) (<-chan Change, error) {
	client, err := newTmux(socketPath)
	if err != nil {
		return nil, err
	}
	stream := client.NotificationsContext(ctx)
	if stream == nil {
		return nil, errors.New("tmux: control-mode client has no notification stream")
	}
	prepareStream(ctx, socketPath, client)

	out := make(chan Change, 32)
	go func() {
		defer close(out)
		for {
			select {
			case <-ctx.Done():
				return
			case n, ok := <-stream:
				if !ok {
					return
				}
				if isReconnected(n) {
					prepareStream(ctx, socketPath, client)
				}
				c := changeFor(n)
				if !c.Any() {
					continue
				}
				select {
				case out <- c:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	return out, nil
}

// prepareStream re-applies the client flags, follows the host session and
// registers the subscriptions. Every step is best effort: a failure costs
// coverage (the safety poll still runs), never the stream.
func prepareStream(ctx context.Context, socketPath string, client tmuxClient) {
	// no-output and new-layouts are client flags; a reconnect comes up
	// without them, and %output would then flood the stream.
	configureControlClient(client)
	if id := hostSessionID(); id != "" {
		// No TargetClient: switch-client acts on the client that sent it,
		// which over control mode is the control client itself.
		if err := client.SwitchClient(&gotmux.SwitchClientOptions{TargetSession: id}); err != nil {
			logging.Trace("tmux.changes.follow_failed", map[string]any{"session": id, "err": err.Error()})
		}
	}
	if err := client.SubscribeContext(ctx, paneSubscription, gotmux.SubSession, paneSubscriptionFormat); err != nil {
		logging.Trace("tmux.changes.subscribe_failed", map[string]any{"name": paneSubscription, "err": err.Error()})
	}
	if err := client.SubscribeServerTopologyContext(ctx, topologySubscription); err != nil {
		logging.Trace("tmux.changes.subscribe_failed", map[string]any{"name": topologySubscription, "err": err.Error()})
	}
}

func isReconnected(n gotmux.Notification) bool {
	switch n.(type) {
	case gotmux.ReconnectedNotification, *gotmux.ReconnectedNotification:
		return true
	}
	return false
}

// changeForEvent maps one raw control-mode event through gotmuxcc's parsers.
func changeForEvent(evt gotmux.Event) Change {
	c := changeFor(evt.Notification())
	if c.Any() {
		c.Reason = evt.Name
	}
	return c
}

// changeFor maps one notification to the snapshots it invalidates. A zero
// Change means the notification carries nothing the popup shows.
//
// Session labels embed the window count and window/pane display ids embed the
// session name, so anything that adds or removes a window, or renames a
// session, invalidates every kind. The stream markers gotmuxcc adds mean the
// state is unknown: a reconnect, an overflow of its buffer, and a disconnect,
// which is reported as "everything" so the next fetch fails at once and the
// UI shows the outage instead of waiting for the safety poll; the
// server-topology subscription changing means the same. %session-changed only says which
// session this control client is attached to (it follows the host session on
// purpose) and nothing displayed depends on that, so it maps to nothing.
func changeFor(n gotmux.Notification) Change {
	var c Change
	switch n := n.(type) {
	case *gotmux.SessionsChangedNotification, *gotmux.SessionRenamedNotification,
		*gotmux.WindowAddNotification, *gotmux.WindowCloseNotification,
		*gotmux.UnlinkedWindowAddNotification, *gotmux.UnlinkedWindowCloseNotification,
		gotmux.ReconnectedNotification, *gotmux.ReconnectedNotification,
		gotmux.OverflowNotification, *gotmux.OverflowNotification,
		gotmux.DisconnectedNotification, *gotmux.DisconnectedNotification:
		c = changeAll
	case *gotmux.WindowRenamedNotification, *gotmux.UnlinkedWindowRenamedNotification,
		*gotmux.SessionWindowChangedNotification, *gotmux.LayoutChangeNotification,
		*gotmux.WindowPaneChangedNotification:
		c = Change{Windows: true, Panes: true}
	case *gotmux.ClientSessionChangedNotification, *gotmux.ClientDetachedNotification:
		c = Change{Sessions: true}
	case *gotmux.SubscriptionChangedNotification:
		switch n.Name {
		case paneSubscription:
			c = Change{Panes: true}
		case topologySubscription:
			c = changeAll
		}
	}
	if c.Any() {
		c.Reason = notificationName(n)
	}
	return c
}

// notificationName derives tmux's wire name from the gotmuxcc type:
// WindowAddNotification → window-add, SubscriptionChangedNotification →
// subscription-changed, ReconnectedNotification → reconnected.
func notificationName(n gotmux.Notification) string {
	name := fmt.Sprintf("%T", n)
	name = name[strings.LastIndex(name, ".")+1:]
	name = strings.TrimSuffix(name, "Notification")
	var b strings.Builder
	for i, r := range name {
		if i > 0 && r >= 'A' && r <= 'Z' {
			b.WriteByte('-')
		}
		b.WriteRune(r)
	}
	return strings.ToLower(b.String())
}
