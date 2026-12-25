package state

import (
	"errors"
	"testing"

	"github.com/atomicstack/tmux-popup-control/internal/backend"
	"github.com/atomicstack/tmux-popup-control/internal/tmux"
)

func TestApplyStoresTheSnapshotOfTheEventKind(t *testing.T) {
	s := NewStores()

	if !s.Apply(backend.Event{Kind: backend.KindSessions, Sessions: tmux.SessionSnapshot{
		Sessions: []tmux.Session{{Name: "main", Label: "main", Clients: []string{"c1"}, Windows: 2}},
		Current:  "main",
	}}) {
		t.Fatal("a sessions event should be applied")
	}
	if got := s.Sessions.Entries(); len(got) != 1 || got[0].Name != "main" || s.Sessions.Current() != "main" || s.Sessions.IncludeCurrent() {
		t.Fatalf("sessions store = %+v, current %q", got, s.Sessions.Current())
	}

	s.Apply(backend.Event{Kind: backend.KindWindows, Windows: tmux.WindowSnapshot{
		Windows:   []tmux.Window{{ID: "main:1", Session: "main", Name: "one"}},
		CurrentID: "main:1", CurrentSession: "main", IncludeCurrent: true,
	}})
	if got := s.Windows.Entries(); len(got) != 1 || s.Windows.CurrentID() != "main:1" || s.Windows.CurrentSession() != "main" {
		t.Fatalf("windows store = %+v", got)
	}

	s.Apply(backend.Event{Kind: backend.KindPanes, Panes: tmux.PaneSnapshot{
		Panes:     []tmux.Pane{{ID: "main:1.0", PaneID: "%1"}},
		CurrentID: "main:1.0",
	}})
	if got := s.Panes.Entries(); len(got) != 1 || s.Panes.CurrentID() != "main:1.0" {
		t.Fatalf("panes store = %+v", got)
	}
}

func TestApplyIgnoresFailedFetches(t *testing.T) {
	s := NewStores()
	s.Sessions.SetCurrent("kept")
	if s.Apply(backend.Event{Kind: backend.KindSessions, Err: errors.New("boom")}) {
		t.Fatal("an event carrying an error should not be applied")
	}
	if got := s.Sessions.Current(); got != "kept" {
		t.Fatalf("current = %q, want it untouched", got)
	}
}
