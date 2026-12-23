package ui

import (
	"strings"
	"testing"

	"github.com/atomicstack/tmux-popup-control/internal/menu"
)

// tmux allows a session with an empty name; the tree must still show a row
// the user can read for it.
func TestBuildTreeShowsPlaceholderForUnnamedSession(t *testing.T) {
	sessions := []menu.SessionEntry{{Name: "", ID: "$3"}, {Name: "work", ID: "$4"}}
	out := buildTree(sessions, nil, nil, menu.NewTreeState(false), map[string]int{"": 1, "work": 2}, nil, treeProgramStatus{}, TreeStyleClassic).String()
	if want := menu.UnnamedSessionLabel + " (1 windows)"; !strings.Contains(out, want) {
		t.Fatalf("tree does not show %q:\n%s", want, out)
	}
}
