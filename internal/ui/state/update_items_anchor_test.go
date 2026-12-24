package state

import (
	"testing"

	"github.com/atomicstack/tmux-popup-control/internal/menu"
)

// A live level is rebuilt whenever tmux state changes. The cursor must stay
// on the item it was on, not on the row number: otherwise an entry appearing
// above it silently moves the selection to a different session or window.
func TestUpdateItemsKeepsCursorOnTheSameItem(t *testing.T) {
	items := func(ids ...string) []menu.Item {
		out := make([]menu.Item, 0, len(ids))
		for _, id := range ids {
			out = append(out, menu.Item{ID: id, Label: id})
		}
		return out
	}
	l := NewLevel("window:kill", "kill", items("a", "b", "c"), nil)
	l.Cursor = 1 // b

	l.UpdateItems(items("new", "a", "b", "c"))
	if got := l.Items[l.Cursor].ID; got != "b" {
		t.Errorf("after an item appeared above, cursor is on %q, want b", got)
	}

	l.UpdateItems(items("new", "b", "c"))
	if got := l.Items[l.Cursor].ID; got != "b" {
		t.Errorf("after an item above vanished, cursor is on %q, want b", got)
	}

	// The item itself vanished: stay on the same row, clamped.
	l.UpdateItems(items("new", "c"))
	if l.Cursor != 1 {
		t.Errorf("after the selected item vanished, cursor = %d, want row 1", l.Cursor)
	}

	// With a filter, the anchor is looked up among the filtered items.
	l = NewLevel("window:kill", "kill", items("xa", "xb", "y"), nil)
	l.SetFilter("x", 1)
	l.Cursor = 1 // xb
	l.UpdateItems(items("xnew", "xa", "y", "xb"))
	if got := l.Items[l.Cursor].ID; got != "xb" {
		t.Errorf("filtered: cursor is on %q, want xb", got)
	}
}
