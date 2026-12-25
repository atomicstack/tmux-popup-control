package backend

import (
	"context"
	"sync"
	"time"

	"github.com/atomicstack/tmux-popup-control/internal/logging"
	"github.com/atomicstack/tmux-popup-control/internal/tmux"
)

// Kind represents the type of data emitted by the backend watcher.
type Kind int

const (
	KindSessions Kind = iota
	KindWindows
	KindPanes
)

// allKinds lists every kind in refresh order. Sessions go first because
// window and pane labels embed session names; panes go last because the UI
// runs deferred actions on the first panes event, by which time everything
// else is in place.
var allKinds = []Kind{KindSessions, KindWindows, KindPanes}

// Event conveys updated data or an error from a backend fetch.
type Event struct {
	Kind Kind
	// Exactly one of the snapshots is set, the one Kind names; none when
	// Err reports a failed fetch.
	Sessions tmux.SessionSnapshot
	Windows  tmux.WindowSnapshot
	Panes    tmux.PaneSnapshot
	Err      error
}

// newEvent wraps what a fetcher returned in the event for its kind.
func newEvent(kind Kind, data any, err error) Event {
	evt := Event{Kind: kind, Err: err}
	switch snapshot := data.(type) {
	case tmux.SessionSnapshot:
		evt.Sessions = snapshot
	case tmux.WindowSnapshot:
		evt.Windows = snapshot
	case tmux.PaneSnapshot:
		evt.Panes = snapshot
	}
	return evt
}

const (
	// coalesceDelay is how long the watcher waits after the first change hint
	// before refreshing, so a burst of notifications (a restore creating many
	// windows, say) costs one fetch rather than one per notification.
	coalesceDelay = 50 * time.Millisecond
	// minRefreshGap is the floor between two change-driven refreshes.
	minRefreshGap = 200 * time.Millisecond
	// notifiedPollInterval is the safety poll while the notification stream is
	// live. It covers what notifications do not: pane-level changes in
	// sessions other than the one the control client is attached to, and
	// anything lost to a dropped notification.
	notifiedPollInterval = 5 * time.Second
)

// fetchFunc retrieves a snapshot of one resource kind for the given socket.
// The context is the watcher's own: fetchers abandon work once it is
// cancelled, which is what keeps Stop/Wait bounded.
type fetchFunc func(ctx context.Context, socketPath string) (any, error)

// changeSource opens the stream of change hints the watcher reacts to.
type changeSource func(ctx context.Context, socketPath string) (<-chan tmux.Change, error)

// kindSet is the set of kinds awaiting a refresh.
type kindSet uint8

func kindSetOf(kinds ...Kind) kindSet {
	var s kindSet
	for _, k := range kinds {
		s |= 1 << uint(k)
	}
	return s
}

func (s kindSet) has(k Kind) bool {
	return s&(1<<uint(k)) != 0
}

// changeKinds translates a change hint into the kinds it invalidates.
func changeKinds(c tmux.Change) kindSet {
	var s kindSet
	if c.Sessions {
		s |= kindSetOf(KindSessions)
	}
	if c.Windows {
		s |= kindSetOf(KindWindows)
	}
	if c.Panes {
		s |= kindSetOf(KindPanes)
	}
	return s
}

// Watcher keeps the session, window and pane snapshots fresh and publishes
// each refetch as an Event. It fetches everything once at start, then refetches
// the kinds that control-mode change hints name, coalesced, with a slow safety
// poll underneath; without a change stream it polls at the caller's interval.
type Watcher struct {
	socketPath     string
	interval       time.Duration // poll interval while change hints are unavailable
	safetyInterval time.Duration // poll interval while change hints are flowing

	ctx    context.Context
	cancel context.CancelFunc

	events      chan Event
	wg          sync.WaitGroup
	closeEvents sync.Once

	fetchers map[Kind]fetchFunc
	changes  changeSource
}

// NewWatcher creates and starts a watcher for the server at socketPath.
// interval is the poll cadence used when control-mode change hints are
// unavailable.
func NewWatcher(socketPath string, interval time.Duration) *Watcher {
	w := newWatcher(socketPath, interval)
	w.start()
	return w
}

func newWatcher(socketPath string, interval time.Duration) *Watcher {
	ctx, cancel := context.WithCancel(context.Background())
	return &Watcher{
		socketPath:     socketPath,
		interval:       interval,
		safetyInterval: notifiedPollInterval,
		ctx:            ctx,
		cancel:         cancel,
		events:         make(chan Event, 16),
		fetchers:       defaultFetchers(),
		changes:        tmux.WatchChanges,
	}
}

func defaultFetchers() map[Kind]fetchFunc {
	return map[Kind]fetchFunc{
		KindSessions: func(ctx context.Context, socketPath string) (any, error) {
			return tmux.FetchSessionsContext(ctx, socketPath)
		},
		KindWindows: func(ctx context.Context, socketPath string) (any, error) {
			return tmux.FetchWindowsContext(ctx, socketPath)
		},
		KindPanes: func(ctx context.Context, socketPath string) (any, error) {
			return tmux.FetchPanesContext(ctx, socketPath)
		},
	}
}

func (w *Watcher) start() {
	w.wg.Go(w.run)
	go w.Wait()
}

// Events returns a channel of backend events.
func (w *Watcher) Events() <-chan Event {
	return w.events
}

// Stop cancels the watcher. The refresh loop exits once its current fetch
// observes the cancellation; use Wait if a clean drain is required.
func (w *Watcher) Stop() {
	w.cancel()
}

// Wait blocks until the refresh loop has exited and the events channel is
// closed. Call after Stop when a clean shutdown is required.
func (w *Watcher) Wait() {
	w.wg.Wait()
	w.closeEvents.Do(func() { close(w.events) })
}

func (w *Watcher) run() {
	if !w.refresh(kindSetOf(allKinds...)) {
		return
	}

	changes, err := w.changes(w.ctx, w.socketPath)
	interval := w.interval
	if err != nil {
		// No change stream: plain polling, as before notifications existed.
		changes = nil
		logging.Trace("backend.changes.unavailable", map[string]any{"err": err.Error()})
	} else {
		interval = w.safetyInterval
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	var (
		dirty       kindSet
		flush       *time.Timer
		flushC      <-chan time.Time
		lastRefresh = time.Now()
	)
	defer func() {
		if flush != nil {
			flush.Stop()
		}
	}()
	// arm schedules the next change-driven refresh unless one is already
	// pending: the coalesce window after the first hint, stretched so two
	// refreshes are never closer than minRefreshGap.
	arm := func() {
		if flushC != nil || dirty == 0 {
			return
		}
		flush = time.NewTimer(max(coalesceDelay, minRefreshGap-time.Since(lastRefresh)))
		flushC = flush.C
	}

	for {
		select {
		case <-w.ctx.Done():
			return
		case change, ok := <-changes:
			if !ok {
				// The stream ended: gotmuxcc replaced or closed the
				// connection. Anything may have changed meanwhile, and from
				// here on only the fallback poll keeps the snapshots fresh.
				changes = nil
				ticker.Reset(w.interval)
				logging.Trace("backend.changes.ended", map[string]any{})
				dirty = kindSetOf(allKinds...)
				arm()
				continue
			}
			logging.Trace("backend.change", map[string]any{
				"reason":   change.Reason,
				"sessions": change.Sessions,
				"windows":  change.Windows,
				"panes":    change.Panes,
			})
			dirty |= changeKinds(change)
			arm()
		case <-flushC:
			flush, flushC = nil, nil
			pending := dirty
			dirty = 0
			if !w.refresh(pending) {
				return
			}
			lastRefresh = time.Now()
		case <-ticker.C:
			if !w.refresh(kindSetOf(allKinds...)) {
				return
			}
			lastRefresh = time.Now()
			dirty = 0
		}
	}
}

// refresh fetches and emits every kind in set, in allKinds order. It returns
// false once the watcher has been stopped.
func (w *Watcher) refresh(set kindSet) bool {
	for _, kind := range allKinds {
		if !set.has(kind) {
			continue
		}
		if !w.fetchAndEmit(kind) {
			return false
		}
	}
	return true
}

func (w *Watcher) fetchAndEmit(kind Kind) bool {
	span := logging.StartSpan("backend", "poll", logging.SpanOptions{
		Target: kind.String(),
		Attrs: map[string]any{
			"socket_path": w.socketPath,
			"interval_ms": w.interval.Milliseconds(),
		},
	})
	t0 := time.Now()
	logging.Trace("backend.poll.start", map[string]any{"kind": kind.String()})
	data, err := w.fetchers[kind](w.ctx, w.socketPath)
	dur := time.Since(t0)
	count := watcherItemCount(data)
	if count >= 0 {
		span.AddAttr("item_count", count)
	}
	errStr := ""
	if err != nil {
		errStr = err.Error()
	}
	logging.Trace("backend.poll.done", map[string]any{
		"kind":     kind.String(),
		"items":    count,
		"err":      errStr,
		"duration": dur.String(),
	})
	span.End(err)
	// A fetch cut short by Stop is shutdown, not an error worth reporting.
	if w.ctx.Err() != nil {
		return false
	}
	select {
	case <-w.ctx.Done():
		return false
	case w.events <- newEvent(kind, data, err):
		return true
	}
}

func (k Kind) String() string {
	switch k {
	case KindSessions:
		return "sessions"
	case KindWindows:
		return "windows"
	case KindPanes:
		return "panes"
	default:
		return "unknown"
	}
}

func watcherItemCount(data any) int {
	switch value := data.(type) {
	case tmux.SessionSnapshot:
		return len(value.Sessions)
	case tmux.WindowSnapshot:
		return len(value.Windows)
	case tmux.PaneSnapshot:
		return len(value.Panes)
	default:
		return -1
	}
}
