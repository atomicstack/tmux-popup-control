package tmux

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	gotmux "github.com/atomicstack/gotmuxcc/gotmuxcc"
)

// controlEvent builds a gotmuxcc Event the way its router does from one raw
// control-mode line, so the mapping is exercised through the real parsers.
func controlEvent(line string) gotmux.Event {
	raw := strings.TrimPrefix(strings.TrimSpace(line), "%")
	name, data, _ := strings.Cut(raw, " ")
	data = strings.TrimSpace(data)
	var fields []string
	if data != "" {
		fields = strings.Fields(data)
	}
	return gotmux.Event{Name: name, Fields: fields, Data: data, Raw: line}
}

func TestChangeForEvent(t *testing.T) {
	all := Change{Sessions: true, Windows: true, Panes: true}
	windowsPanes := Change{Windows: true, Panes: true}
	sessions := Change{Sessions: true}
	tests := []struct {
		line string
		want Change
	}{
		{"%sessions-changed", all},
		{"%session-renamed $1 work", all},
		{"%window-add @3", all},
		{"%window-close @3", all},
		{"%unlinked-window-add @4", all},
		{"%unlinked-window-close @4", all},
		{"%window-renamed @3 logs", windowsPanes},
		{"%unlinked-window-renamed @4 logs", windowsPanes},
		{"%session-window-changed $1 @3", windowsPanes},
		{"%layout-change @3 419a,80x24,0,0 419a,80x24,0,0 *", windowsPanes},
		{"%layout-change @3 419a,80x24,0,0 419a,80x24,0,0", windowsPanes},
		{"%window-pane-changed @3 %7", windowsPanes},
		{"%client-session-changed /dev/ttys004 $1 work", sessions},
		{"%client-detached /dev/ttys004", sessions},
		{"%session-changed $1 work", Change{}},
		{"%subscription-changed " + paneSubscription + " $1 @3 0 %7 : vim", Change{Panes: true}},
		{"%subscription-changed other $1 - - - : x", Change{}},
		{"%output %7 hello", Change{}},
		{"%pane-mode-changed %7", Change{}},
		{"%paste-buffer-changed buffer0", Change{}},
		{"%pause %7", Change{}},
		{"%exit", Change{}},
		{"%bogus-thing 1 2", Change{}},
	}
	for _, tt := range tests {
		t.Run(tt.line, func(t *testing.T) {
			evt := controlEvent(tt.line)
			got := changeForEvent(evt)
			if got.Sessions != tt.want.Sessions || got.Windows != tt.want.Windows || got.Panes != tt.want.Panes {
				t.Fatalf("changeForEvent(%q) = sessions=%v windows=%v panes=%v, want sessions=%v windows=%v panes=%v",
					tt.line, got.Sessions, got.Windows, got.Panes, tt.want.Sessions, tt.want.Windows, tt.want.Panes)
			}
			if got.Any() && got.Reason != evt.Name {
				t.Fatalf("Reason = %q, want %q", got.Reason, evt.Name)
			}
		})
	}
}

func TestChangeAny(t *testing.T) {
	if (Change{}).Any() {
		t.Fatal("zero Change reports Any")
	}
	for _, c := range []Change{{Sessions: true}, {Windows: true}, {Panes: true}} {
		if !c.Any() {
			t.Fatalf("%+v should report Any", c)
		}
	}
}

func TestChangeForStreamMarkers(t *testing.T) {
	all := Change{Sessions: true, Windows: true, Panes: true}
	tests := []struct {
		name string
		n    gotmux.Notification
		want Change
	}{
		{"reconnected", gotmux.ReconnectedNotification{}, all},
		{"reconnected pointer", &gotmux.ReconnectedNotification{}, all},
		{"overflow", gotmux.OverflowNotification{Dropped: 3}, all},
		{"overflow pointer", &gotmux.OverflowNotification{Dropped: 3}, all},
		{"disconnected", gotmux.DisconnectedNotification{}, all},
		{"disconnected pointer", &gotmux.DisconnectedNotification{}, all},
		{"unknown", gotmux.UnknownNotification{Event: gotmux.Event{Name: "new-thing"}}, Change{}},
		{"topology subscription", &gotmux.SubscriptionChangedNotification{Name: topologySubscription, Value: "$0[@0:0(%0/)]"}, all},
		{"nil", nil, Change{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := changeFor(tt.n)
			if got.Sessions != tt.want.Sessions || got.Windows != tt.want.Windows || got.Panes != tt.want.Panes {
				t.Fatalf("changeFor(%T) = %+v, want %+v", tt.n, got, tt.want)
			}
			if got.Any() && got.Reason == "" {
				t.Fatalf("changeFor(%T) set no Reason", tt.n)
			}
		})
	}
}

func newStreamFake() *fakeClient {
	return &fakeClient{notifications: make(chan gotmux.Notification, 8)}
}

func recvChange(t *testing.T, ch <-chan Change) Change {
	t.Helper()
	select {
	case c, ok := <-ch:
		if !ok {
			t.Fatalf("change stream closed early")
		}
		return c
	case <-time.After(2 * time.Second):
		t.Fatalf("no change within 2s")
	}
	return Change{}
}

func TestWatchChangesMapsNotificationsAndStopsOnCancel(t *testing.T) {
	fake := newStreamFake()
	withStubTmux(t, func(string) (tmuxClient, error) { return fake, nil })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	changes, err := WatchChanges(ctx, "sock")
	if err != nil {
		t.Fatalf("WatchChanges: %v", err)
	}

	fake.notifications <- &gotmux.WindowAddNotification{WindowID: "@1"}
	fake.notifications <- &gotmux.OutputNotification{PaneID: "%1"} // nothing the popup shows
	fake.notifications <- &gotmux.SessionRenamedNotification{SessionID: "$1", Name: "work"}

	if got := recvChange(t, changes); !got.Windows || !got.Sessions || !got.Panes {
		t.Fatalf("window-add mapped to %+v, want everything", got)
	}
	if got := recvChange(t, changes); got.Reason != "session-renamed" {
		t.Fatalf("expected the output notification to be skipped and session-renamed next, got %+v", got)
	}

	cancel()
	select {
	case _, ok := <-changes:
		if ok {
			t.Fatalf("expected the stream to close after cancel")
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("stream still open 2s after cancel")
	}
}

func TestWatchChangesSubscribesAndFollowsHostSession(t *testing.T) {
	fake := newStreamFake()
	withStubTmux(t, func(string) (tmuxClient, error) { return fake, nil })
	t.Setenv("TMUX_POPUP_CONTROL_SESSION_ID", "$3")
	t.Setenv("TMUX", "")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if _, err := WatchChanges(ctx, "sock"); err != nil {
		t.Fatalf("WatchChanges: %v", err)
	}

	if fake.lastSwitchOpts == nil || fake.lastSwitchOpts.TargetSession != "$3" || fake.lastSwitchOpts.TargetClient != "" {
		t.Fatalf("control client should follow the host session with switch-client -t $3 (no -c), got %+v", fake.lastSwitchOpts)
	}
	subs := fake.subscriptions()
	if len(subs) != 2 || subs[0].name != paneSubscription || subs[1].name != topologySubscription {
		t.Fatalf("subscriptions = %+v, want pane labels then server topology", subs)
	}
	if subs[0].target != gotmux.SubSession || !strings.HasPrefix(subs[0].format, "#{S:") ||
		!strings.Contains(subs[0].format, "#{pane_title}") || !strings.Contains(subs[0].format, "pane_active") {
		t.Fatalf("pane subscription should be session-level and loop over every server pane's title and active flag, got %+v", subs[0])
	}
	if strings.Contains(subs[0].format, "history") {
		t.Fatalf("pane subscription must not watch history counters (they change on every output line), got %q", subs[0].format)
	}
	flags := fake.controlFlagSets()
	if !slices.Contains(flags, "no-output") || !slices.Contains(flags, "new-layouts") {
		t.Fatalf("control flags should be applied with the stream, got %v", flags)
	}
}

func TestWatchChangesResubscribesAfterReconnect(t *testing.T) {
	fake := newStreamFake()
	withStubTmux(t, func(string) (tmuxClient, error) { return fake, nil })
	t.Setenv("TMUX_POPUP_CONTROL_SESSION_ID", "$3")
	t.Setenv("TMUX", "")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	changes, err := WatchChanges(ctx, "sock")
	if err != nil {
		t.Fatalf("WatchChanges: %v", err)
	}
	fake.notifications <- gotmux.ReconnectedNotification{}

	if got := recvChange(t, changes); !got.Sessions || !got.Windows || !got.Panes {
		t.Fatalf("reconnect should invalidate everything, got %+v", got)
	}
	if got := len(fake.subscriptions()); got != 4 {
		t.Fatalf("subscriptions after reconnect = %d, want the initial two re-applied (4)", got)
	}
	if got := fake.switchCount(); got != 2 {
		t.Fatalf("switch-client calls = %d, want 2 (initial + after reconnect)", got)
	}
	if got := len(fake.controlFlagSets()); got != 4 {
		t.Fatalf("control flag sets after reconnect = %d, want no-output and new-layouts applied twice (4): they die with the connection", got)
	}
}
