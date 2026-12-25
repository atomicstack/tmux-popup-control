package ui

import (
	"slices"
	"testing"

	"github.com/atomicstack/tmux-popup-control/internal/backend"
	"github.com/atomicstack/tmux-popup-control/internal/menu"
	"github.com/atomicstack/tmux-popup-control/internal/tmux"
)

func levelItemIDs(l *level) []string {
	ids := make([]string, 0, len(l.Items))
	for _, item := range l.Items {
		ids = append(ids, item.ID)
	}
	return ids
}

// The list of swap targets shows tmux state, so it must follow backend
// updates like every other live level, and it must go away when the first
// window of the swap no longer exists.
func TestWindowSwapTargetLevelFollowsBackendUpdates(t *testing.T) {
	windows := func(ids ...string) backendEventMsg {
		snap := tmux.WindowSnapshot{}
		for _, id := range ids {
			snap.Windows = append(snap.Windows, tmux.Window{ID: id})
		}
		return backendEventMsg{event: backend.Event{Kind: backend.KindWindows, Windows: snap}}
	}
	m := NewModel(ModelConfig{})
	m.Update(windows("s:0", "s:1"))
	m.startWindowSwap(menu.WindowSwapPrompt{Context: m.menuContext(), First: menu.Item{ID: "s:0", Label: "s:0"}})
	if got := m.currentLevel(); got.ID != "window:swap-target" || !slices.Equal(levelItemIDs(got), []string{"s:1"}) {
		t.Fatalf("target level = %s %v, want window:swap-target [s:1]", got.ID, levelItemIDs(got))
	}

	m.Update(windows("s:0", "s:1", "s:2"))
	if got := levelItemIDs(m.currentLevel()); !slices.Equal(got, []string{"s:1", "s:2"}) {
		t.Errorf("targets after a window appeared = %v, want [s:1 s:2]", got)
	}

	depth := len(m.stack)
	m.Update(windows("s:1", "s:2"))
	if m.pendingWindowSwap != nil {
		t.Error("the swap is still pending although its first window is gone")
	}
	if len(m.stack) != depth-1 || m.currentLevel().ID == "window:swap-target" {
		t.Errorf("target level still shown after its first window vanished (level %s)", m.currentLevel().ID)
	}
}

func TestPaneSwapTargetLevelFollowsBackendUpdates(t *testing.T) {
	panes := func(ids ...string) backendEventMsg {
		snap := tmux.PaneSnapshot{}
		for _, id := range ids {
			snap.Panes = append(snap.Panes, tmux.Pane{ID: id})
		}
		return backendEventMsg{event: backend.Event{Kind: backend.KindPanes, Panes: snap}}
	}
	m := NewModel(ModelConfig{})
	m.Update(panes("s:0.0", "s:0.1"))
	m.startPaneSwap(menu.PaneSwapPrompt{Context: m.menuContext(), First: menu.Item{ID: "s:0.0", Label: "s:0.0"}})
	if got := m.currentLevel(); got.ID != "pane:swap-target" || !slices.Equal(levelItemIDs(got), []string{"s:0.1"}) {
		t.Fatalf("target level = %s %v, want pane:swap-target [s:0.1]", got.ID, levelItemIDs(got))
	}

	m.Update(panes("s:0.0", "s:0.1", "s:0.2"))
	if got := levelItemIDs(m.currentLevel()); !slices.Equal(got, []string{"s:0.1", "s:0.2"}) {
		t.Errorf("targets after a pane appeared = %v, want [s:0.1 s:0.2]", got)
	}

	depth := len(m.stack)
	m.Update(panes("s:0.1", "s:0.2"))
	if m.pendingPaneSwap != nil {
		t.Error("the swap is still pending although its first pane is gone")
	}
	if len(m.stack) != depth-1 || m.currentLevel().ID == "pane:swap-target" {
		t.Errorf("target level still shown after its first pane vanished (level %s)", m.currentLevel().ID)
	}
}
