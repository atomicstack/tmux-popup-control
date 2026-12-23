package ui

import (
	"strings"
	"testing"

	"github.com/atomicstack/tmux-popup-control/internal/menu"
)

// A collapsed session or window hides its panes, so its own row says when
// one of them is blocked, in error or working (OSC 7501 program status).
func TestBuildTreeSummarisesProgramStatus(t *testing.T) {
	sessions := []menu.SessionEntry{{Name: "dev", ID: "$1", Current: true}, {Name: "quiet", ID: "$2"}}
	windows := []menu.WindowEntry{
		{ID: "dev:0", InternalID: "@1", Session: "dev", Index: 0, Label: "0: agents"},
		{ID: "dev:1", InternalID: "@2", Session: "dev", Index: 1, Label: "1: logs"},
		{ID: "quiet:0", InternalID: "@3", Session: "quiet", Index: 0, Label: "0: sh"},
	}
	panes := []menu.PaneEntry{
		{ID: "dev:0.0", PaneID: "%1", Session: "dev", WindowIdx: 0, Index: 0, Label: "a", ProgramState: "blocked"},
		{ID: "dev:0.1", PaneID: "%2", Session: "dev", WindowIdx: 0, Index: 1, Label: "b", ProgramState: "working"},
		{ID: "dev:1.0", PaneID: "%3", Session: "dev", WindowIdx: 1, Index: 0, Label: "c", ProgramState: "working"},
		{ID: "quiet:0.0", PaneID: "%4", Session: "quiet", WindowIdx: 0, Index: 0, Label: "d", ProgramState: "idle"},
	}
	ts := menu.NewTreeState(false)
	ts.SetExpanded(menu.TreeSessionID("$1"), true)
	windowCounts := map[string]int{"dev": 2, "quiet": 1}
	paneCounts := map[string]int{"dev\x000": 2, "dev\x001": 1, "quiet\x000": 1}

	// The renderer hands buildTree only the rows on screen, so the panes of
	// collapsed windows are missing here; the summary still counts them.
	status := newTreeProgramStatus(panes)
	got := "\n" + buildTree(sessions, windows, nil, ts, windowCounts, paneCounts, status, TreeStyleClassic).String()
	want := `
├─ ▼ dev (2 windows) [1 blocked, 2 working] (current)
│   ├─ ▶ 0: agents (2 panes) [1 blocked, 1 working]
│   └─ ▶ 1: logs (1 pane) [1 working]
└─ ▶ quiet (1 windows)`
	if strings.TrimRight(got, "\n") != want {
		t.Fatalf("tree:\n%s\nwant:\n%s", got, want)
	}
}
