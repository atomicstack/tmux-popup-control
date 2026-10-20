package tmux

import (
	"context"
	"errors"
	"strings"
	"testing"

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
		{"%session-changed $1 work", sessions},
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

// TestWatchChangesUnavailableWithoutNotificationAPI pins the behaviour the
// backend relies on until gotmuxcc exposes its notification stream: the
// watcher must be told, not handed a channel that never delivers.
func TestWatchChangesUnavailableWithoutNotificationAPI(t *testing.T) {
	withStubTmux(t, func(string) (tmuxClient, error) { return &fakeClient{}, nil })
	ch, err := WatchChanges(context.Background(), "sock")
	if !errors.Is(err, ErrNotificationsUnavailable) {
		t.Fatalf("WatchChanges error = %v, want ErrNotificationsUnavailable", err)
	}
	if ch != nil {
		t.Fatalf("WatchChanges returned a channel alongside the error")
	}
}
