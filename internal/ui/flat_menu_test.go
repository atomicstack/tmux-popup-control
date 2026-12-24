package ui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/atomicstack/tmux-popup-control/internal/menu"
)

func flatModel(t *testing.T) *Model {
	t.Helper()
	return NewModel(ModelConfig{Width: 80, Height: 40, MenuStyle: "flat", SocketPath: "x"})
}

func selectFlatEntry(t *testing.T, m *Model, id string) {
	t.Helper()
	root := m.currentLevel()
	idx := root.IndexOf(id)
	if idx < 0 {
		t.Fatalf("no %q entry in the flat menu", id)
	}
	root.Cursor = idx
}

// TestFlatMenuListsActionsAtTheRoot verifies the flat menu style: the root
// level lists category-action entries, and the nested default is unchanged.
func TestFlatMenuListsActionsAtTheRoot(t *testing.T) {
	root := flatModel(t).currentLevel()
	if root.ID != "root" {
		t.Fatalf("level = %q, want root", root.ID)
	}
	labels := make([]string, 0, len(root.Items))
	for _, item := range root.Items {
		labels = append(labels, item.Label)
	}
	for _, want := range []string{"extract", "command", "window-layout", "pane-switch", "session-tree"} {
		if !slices.Contains(labels, want) {
			t.Errorf("flat root has no %q entry: %v", want, labels)
		}
	}
	if slices.Contains(labels, "window") {
		t.Errorf("flat root still lists the window category: %v", labels)
	}

	nested := NewModel(ModelConfig{Width: 80, Height: 40, SocketPath: "x"}).currentLevel()
	if len(nested.Items) != len(menu.RootItems()) {
		t.Errorf("nested root has %d items, want %d", len(nested.Items), len(menu.RootItems()))
	}
}

// TestFlatMenuEnterOpensTheActionLevel verifies that enter on a flat entry
// opens the same level nested navigation would, that the header names the
// whole path, and that escape returns to the flat list on the same entry.
func TestFlatMenuEnterOpensTheActionLevel(t *testing.T) {
	h := NewHarness(flatModel(t))
	selectFlatEntry(t, h.Model(), "window:switch")
	h.Send(tea.KeyPressMsg{Code: tea.KeyEnter})

	current := h.Model().currentLevel()
	if current.ID != "window:switch" {
		t.Fatalf("level after enter = %q, want window:switch", current.ID)
	}
	if len(h.Model().stack) != 2 {
		t.Fatalf("stack depth = %d, want 2: no intermediate window level", len(h.Model().stack))
	}
	if got := h.Model().headerSegments(); !slices.Equal(got, []string{"window", "switch"}) {
		t.Errorf("header segments = %v, want [window switch]", got)
	}

	h.Send(tea.KeyPressMsg{Code: tea.KeyEscape})
	root := h.Model().currentLevel()
	if root.ID != "root" {
		t.Fatalf("level after escape = %q, want root", root.ID)
	}
	if got := root.Items[root.Cursor].ID; got != "window:switch" {
		t.Errorf("cursor after escape is on %q, want window:switch", got)
	}
}

// TestFlatMenuLeafActionGetsTheNestedItem verifies that a leaf action run
// from the flat list is dispatched exactly as from its category menu.
func TestFlatMenuLeafActionGetsTheNestedItem(t *testing.T) {
	m := flatModel(t)
	selectFlatEntry(t, m, "resurrect:save")
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("enter on resurrect-save returned no command")
	}
	if m.pendingID != "resurrect:save" || m.pendingLabel != "save" {
		t.Errorf("pending = %q / %q, want resurrect:save / save", m.pendingID, m.pendingLabel)
	}
}

// TestFlatMenuFiltersAcrossCategories verifies that one filter narrows
// actions from every category.
func TestFlatMenuFiltersAcrossCategories(t *testing.T) {
	h := NewHarness(flatModel(t))
	for _, r := range "kill" {
		h.Send(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	view := ansi.Strip(h.View())
	for _, want := range []string{"pane-kill", "window-kill", "session-kill"} {
		if !strings.Contains(view, want) {
			t.Errorf("filtered flat menu does not show %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, "window-layout") {
		t.Errorf("filter kept window-layout:\n%s", view)
	}
}

// TestFlatMenuEscapeReturnsToTheFilteredEntry verifies that an entry reached
// by filtering is still under the cursor after escape, although entering it
// cleared the filter and so changed every row's position.
func TestFlatMenuEscapeReturnsToTheFilteredEntry(t *testing.T) {
	h := NewHarness(flatModel(t))
	for _, r := range "winswi" {
		h.Send(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	root := h.Model().currentLevel()
	if got := root.Items[root.Cursor].ID; got != "window:switch" {
		t.Fatalf("filter winswi selects %q, want window:switch", got)
	}
	h.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	if got := h.Model().currentLevel().ID; got != "window:switch" {
		t.Fatalf("level after enter = %q, want window:switch", got)
	}
	h.Send(tea.KeyPressMsg{Code: tea.KeyEscape})
	root = h.Model().currentLevel()
	if got := root.Items[root.Cursor].ID; got != "window:switch" {
		t.Errorf("cursor after escape is on %q, want window:switch", got)
	}
}
