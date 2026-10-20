package backend

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/atomicstack/tmux-popup-control/internal/tmux"
)

// fetchCounts records how many times each snapshot kind was fetched.
type fetchCounts struct {
	sessions, windows, panes atomic.Int32
}

// countingFetchers returns fetchers that count calls and return empty
// snapshots. When gate is non-nil the second panes fetch blocks on it (or on
// ctx), so a test can hold a refresh open.
func countingFetchers(c *fetchCounts, gate <-chan struct{}) map[Kind]fetchFunc {
	return map[Kind]fetchFunc{
		KindSessions: func(context.Context, string) (any, error) {
			c.sessions.Add(1)
			return tmux.SessionSnapshot{}, nil
		},
		KindWindows: func(context.Context, string) (any, error) {
			c.windows.Add(1)
			return tmux.WindowSnapshot{}, nil
		},
		KindPanes: func(ctx context.Context, _ string) (any, error) {
			if c.panes.Add(1) == 2 && gate != nil {
				select {
				case <-gate:
				case <-ctx.Done():
				}
			}
			return tmux.PaneSnapshot{}, nil
		},
	}
}

var errNoStream = errors.New("no notification stream in this test")

func noNotifications(context.Context, string) (<-chan tmux.Change, error) {
	return nil, errNoStream
}

func notifications(ch chan tmux.Change) changeSource {
	return func(context.Context, string) (<-chan tmux.Change, error) { return ch, nil }
}

func newTestWatcher(t *testing.T, interval, safety time.Duration, fetchers map[Kind]fetchFunc, changes changeSource) *Watcher {
	t.Helper()
	w := newWatcher("test.sock", interval)
	w.safetyInterval = safety
	w.fetchers = fetchers
	w.changes = changes
	t.Cleanup(func() {
		w.Stop()
		w.Wait()
	})
	w.start()
	return w
}

func recvEvent(t *testing.T, w *Watcher, timeout time.Duration) Event {
	t.Helper()
	select {
	case evt, ok := <-w.Events():
		if !ok {
			t.Fatalf("events channel closed")
		}
		return evt
	case <-time.After(timeout):
		t.Fatalf("no event within %v", timeout)
	}
	return Event{}
}

func expectNoEvent(t *testing.T, w *Watcher, wait time.Duration) {
	t.Helper()
	select {
	case evt := <-w.Events():
		t.Fatalf("unexpected %v event", evt.Kind)
	case <-time.After(wait):
	}
}

func drainInitial(t *testing.T, w *Watcher) {
	t.Helper()
	for _, want := range []Kind{KindSessions, KindWindows, KindPanes} {
		if got := recvEvent(t, w, 2*time.Second).Kind; got != want {
			t.Fatalf("initial event %v, want %v", got, want)
		}
	}
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("condition not met within 2s")
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func TestWatcherEmitsEveryKindOnStart(t *testing.T) {
	var counts fetchCounts
	w := newTestWatcher(t, time.Hour, time.Hour, countingFetchers(&counts, nil), noNotifications)
	drainInitial(t, w)
	expectNoEvent(t, w, 100*time.Millisecond)
	if s, win, p := counts.sessions.Load(), counts.windows.Load(), counts.panes.Load(); s != 1 || win != 1 || p != 1 {
		t.Fatalf("fetch counts = %d/%d/%d, want 1/1/1", s, win, p)
	}
}

func TestWatcherRefreshesOnlyChangedKinds(t *testing.T) {
	var counts fetchCounts
	changes := make(chan tmux.Change, 1)
	w := newTestWatcher(t, time.Hour, time.Hour, countingFetchers(&counts, nil), notifications(changes))
	drainInitial(t, w)

	changes <- tmux.Change{Windows: true, Reason: "window-renamed"}

	if got := recvEvent(t, w, 2*time.Second).Kind; got != KindWindows {
		t.Fatalf("event after a window change = %v, want windows", got)
	}
	expectNoEvent(t, w, 100*time.Millisecond)
	if s, win, p := counts.sessions.Load(), counts.windows.Load(), counts.panes.Load(); s != 1 || win != 2 || p != 1 {
		t.Fatalf("fetch counts = %d/%d/%d, want 1/2/1", s, win, p)
	}
}

func TestWatcherCoalescesChangeBursts(t *testing.T) {
	var counts fetchCounts
	changes := make(chan tmux.Change, 64)
	w := newTestWatcher(t, time.Hour, time.Hour, countingFetchers(&counts, nil), notifications(changes))
	drainInitial(t, w)

	for range 20 {
		changes <- tmux.Change{Panes: true, Reason: "layout-change"}
	}

	if got := recvEvent(t, w, 2*time.Second).Kind; got != KindPanes {
		t.Fatalf("event after a pane burst = %v, want panes", got)
	}
	// Longer than the coalesce window plus the minimum refresh gap: a second
	// refresh would have landed by now.
	expectNoEvent(t, w, 400*time.Millisecond)
	if got := counts.panes.Load(); got != 2 {
		t.Fatalf("panes fetched %d times, want 2 (initial + one coalesced refresh)", got)
	}
}

func TestWatcherDoesNotLoseChangeDuringRefresh(t *testing.T) {
	var counts fetchCounts
	gate := make(chan struct{})
	changes := make(chan tmux.Change, 4)
	w := newTestWatcher(t, time.Hour, time.Hour, countingFetchers(&counts, gate), notifications(changes))
	drainInitial(t, w)

	changes <- tmux.Change{Panes: true}
	waitFor(t, func() bool { return counts.panes.Load() == 2 }) // refresh in flight, held by the gate
	changes <- tmux.Change{Panes: true}                         // arrives mid-refresh
	close(gate)

	for range 2 {
		if got := recvEvent(t, w, 2*time.Second).Kind; got != KindPanes {
			t.Fatalf("event = %v, want panes", got)
		}
	}
	if got := counts.panes.Load(); got != 3 {
		t.Fatalf("panes fetched %d times, want 3: the change that arrived mid-refresh must trigger another", got)
	}
}

func TestWatcherPollsWithoutNotifications(t *testing.T) {
	var counts fetchCounts
	w := newTestWatcher(t, 5*time.Millisecond, time.Hour, countingFetchers(&counts, nil), noNotifications)
	drainInitial(t, w)
	if got := recvEvent(t, w, 2*time.Second).Kind; got != KindSessions {
		t.Fatalf("first polled event = %v, want sessions", got)
	}
}

func TestWatcherSafetyPollsWhileNotified(t *testing.T) {
	var counts fetchCounts
	changes := make(chan tmux.Change) // live but silent
	w := newTestWatcher(t, time.Hour, 5*time.Millisecond, countingFetchers(&counts, nil), notifications(changes))
	drainInitial(t, w)
	if got := recvEvent(t, w, 2*time.Second).Kind; got != KindSessions {
		t.Fatalf("first safety-poll event = %v, want sessions", got)
	}
}

func TestWatcherRevertsToPollingWhenChangesEnd(t *testing.T) {
	var counts fetchCounts
	changes := make(chan tmux.Change)
	w := newTestWatcher(t, 5*time.Millisecond, time.Hour, countingFetchers(&counts, nil), notifications(changes))
	drainInitial(t, w)
	expectNoEvent(t, w, 50*time.Millisecond) // the hour-long safety poll keeps it quiet

	close(changes) // the notification stream ended (reconnect, close)

	drainInitial(t, w) // everything is refetched once ...
	if got := recvEvent(t, w, 2*time.Second).Kind; got != KindSessions {
		t.Fatalf("event after the stream ended = %v, want the fallback poll's sessions", got)
	}
}

func TestWatcherStopDrainsPromptlyThroughBlockedFetch(t *testing.T) {
	blocked := func(ctx context.Context, _ string) (any, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	w := newWatcher("test.sock", time.Hour)
	w.fetchers = map[Kind]fetchFunc{KindSessions: blocked, KindWindows: blocked, KindPanes: blocked}
	w.changes = noNotifications
	w.start()

	start := time.Now()
	w.Stop()
	w.Wait()
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Fatalf("stop+wait took %v with a fetch blocked on ctx", elapsed)
	}
	if evt, ok := <-w.Events(); ok {
		t.Fatalf("a cancelled fetch must not be reported as an event, got %v err=%v", evt.Kind, evt.Err)
	}
}

func TestWatcherStopDrainsPromptlyWhenNobodyReads(t *testing.T) {
	var counts fetchCounts
	w := newWatcher("test.sock", time.Millisecond)
	w.events = make(chan Event) // unbuffered and never read: emit must not pin the goroutine
	w.fetchers = countingFetchers(&counts, nil)
	w.changes = noNotifications
	w.start()
	waitFor(t, func() bool { return counts.sessions.Load() >= 1 })

	start := time.Now()
	w.Stop()
	w.Wait()
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Fatalf("stop+wait took %v while blocked on an unread event", elapsed)
	}
}

func TestFetchReceivesWatcherContextAndSocket(t *testing.T) {
	type call struct {
		ctx    context.Context
		socket string
	}
	calls := make(chan call, 1)
	var counts fetchCounts
	fetchers := countingFetchers(&counts, nil)
	fetchers[KindSessions] = func(ctx context.Context, socketPath string) (any, error) {
		select {
		case calls <- call{ctx: ctx, socket: socketPath}:
		default:
		}
		return tmux.SessionSnapshot{}, nil
	}
	w := newWatcher("test.sock", time.Hour)
	w.fetchers = fetchers
	w.changes = noNotifications
	w.start()
	drainInitial(t, w)

	var got call
	select {
	case got = <-calls:
	case <-time.After(2 * time.Second):
		t.Fatalf("fetch was never called")
	}
	if got.socket != "test.sock" {
		t.Fatalf("socket = %q, want test.sock", got.socket)
	}
	if got.ctx == nil || got.ctx.Err() != nil {
		t.Fatalf("fetch context should be live before stop, got %v", got.ctx)
	}
	w.Stop()
	w.Wait()
	if got.ctx.Err() == nil {
		t.Fatalf("stop should cancel the context handed to fetch")
	}
}

func TestChangeKinds(t *testing.T) {
	tests := []struct {
		name   string
		change tmux.Change
		want   []Kind
	}{
		{"none", tmux.Change{}, nil},
		{"sessions", tmux.Change{Sessions: true}, []Kind{KindSessions}},
		{"windows+panes", tmux.Change{Windows: true, Panes: true}, []Kind{KindWindows, KindPanes}},
		{"all", tmux.Change{Sessions: true, Windows: true, Panes: true}, []Kind{KindSessions, KindWindows, KindPanes}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			set := changeKinds(tt.change)
			for _, k := range allKinds {
				want := false
				for _, wk := range tt.want {
					if wk == k {
						want = true
					}
				}
				if set.has(k) != want {
					t.Fatalf("changeKinds(%+v).has(%v) = %v, want %v", tt.change, k, set.has(k), want)
				}
			}
		})
	}
}

func TestWatcherItemCount(t *testing.T) {
	tests := []struct {
		name string
		data any
		want int
	}{
		{
			name: "sessions",
			data: tmux.SessionSnapshot{Sessions: []tmux.Session{{Name: "a"}, {Name: "b"}}},
			want: 2,
		},
		{
			name: "windows",
			data: tmux.WindowSnapshot{Windows: []tmux.Window{{ID: "1"}}},
			want: 1,
		},
		{
			name: "panes",
			data: tmux.PaneSnapshot{Panes: []tmux.Pane{{ID: "%1"}, {ID: "%2"}, {ID: "%3"}}},
			want: 3,
		},
		{
			name: "unknown",
			data: "nope",
			want: -1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := watcherItemCount(tt.data); got != tt.want {
				t.Fatalf("watcherItemCount(%T) = %d, want %d", tt.data, got, tt.want)
			}
		})
	}
}

func TestWaitClosesEventsBeforeReturning(t *testing.T) {
	w := &Watcher{events: make(chan Event, 1)}
	w.wg.Go(func() { w.events <- Event{Kind: KindPanes} })
	w.Wait()
	if event, ok := <-w.Events(); !ok || event.Kind != KindPanes {
		t.Fatal("wait discarded buffered event")
	}
	select {
	case _, ok := <-w.Events():
		if ok {
			t.Fatal("unexpected event")
		}
	default:
		t.Fatal("wait returned before the events channel closed")
	}
	w.Wait() // concurrent/background and repeated waits must be safe.
}
