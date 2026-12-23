package tmux

import (
	"testing"

	gotmux "github.com/atomicstack/gotmuxcc/gotmuxcc"
)

// tmux allows a session with an empty name. When the popup's own session is
// unknown the current name is also empty, and comparing the two used to mark
// the unnamed session as current, which hides it from the switch menu.
func TestFetchSessionsUnnamedSessionIsNotCurrentWhenCurrentUnknown(t *testing.T) {
	fake := &fakeClient{
		sessions: []*gotmux.Session{{Name: "", Id: "$3", Windows: 1}, {Name: "work", Id: "$4", Windows: 1}},
	}
	withStubTmux(t, func(string) (tmuxClient, error) { return fake, nil })
	t.Setenv("TMUX_POPUP_CONTROL_SESSION_FORMAT", "")
	t.Setenv("TMUX_POPUP_CONTROL_SWITCH_CURRENT", "")
	t.Setenv("TMUX_POPUP_CONTROL_SESSION_ID", "")
	t.Setenv("TMUX", "")
	t.Setenv("TMUX_PANE", "")

	snap, err := FetchSessions("sock")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	for _, s := range snap.Sessions {
		if s.Current {
			t.Fatalf("session %q (%s) marked current although the current session is unknown", s.Name, s.ID)
		}
	}
}

// The popup's host session is known by id, so an unnamed host session is
// still the current one.
func TestFetchSessionsUnnamedHostSessionIsCurrent(t *testing.T) {
	fake := &fakeClient{
		sessions: []*gotmux.Session{{Name: "", Id: "$3", Windows: 1}, {Name: "work", Id: "$4", Windows: 1}},
	}
	withStubTmux(t, func(string) (tmuxClient, error) { return fake, nil })
	t.Setenv("TMUX_POPUP_CONTROL_SESSION_FORMAT", "")
	t.Setenv("TMUX_POPUP_CONTROL_SWITCH_CURRENT", "")
	t.Setenv("TMUX_POPUP_CONTROL_SESSION_ID", "$3")
	t.Setenv("TMUX_PANE", "")

	snap, err := FetchSessions("sock")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(snap.Sessions) != 2 || !snap.Sessions[0].Current || snap.Sessions[1].Current {
		t.Fatalf("expected only the unnamed host session $3 to be current, got %#v", snap.Sessions)
	}
}

func TestDefaultLabelForUnnamedSession(t *testing.T) {
	got := defaultLabelForSession(&gotmux.Session{Name: "", Windows: 1})
	if want := UnnamedSessionLabel + ": 1 window"; got != want {
		t.Fatalf("label = %q, want %q", got, want)
	}
}
