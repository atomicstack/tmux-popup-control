package menu

import (
	"testing"

	"github.com/atomicstack/tmux-popup-control/internal/tmux"
)

func TestPaneEntriesFromTmuxCarryProgramStatus(t *testing.T) {
	entries := PaneEntriesFromTmux([]tmux.Pane{{ID: "s:0.0", PaneID: "%1", ProgramState: "blocked", ProgramKind: "permission", ProgramName: "demo"}})
	if len(entries) != 1 || entries[0].ProgramState != "blocked" || entries[0].ProgramKind != "permission" || entries[0].ProgramName != "demo" {
		t.Fatalf("program status not carried: %#v", entries)
	}
}

func TestProgramStatusSummary(t *testing.T) {
	cases := []struct {
		name   string
		states []string
		want   string
	}{
		{"nothing reported", []string{"", ""}, ""},
		{"idle and done are not worth a mention", []string{"idle", "done", ""}, ""},
		{"one blocked", []string{"blocked", ""}, "[1 blocked]"},
		{"most urgent first", []string{"working", "blocked", "working", "error", "idle"}, "[1 blocked, 1 error, 2 working]"},
	}
	for _, tc := range cases {
		panes := make([]PaneEntry, 0, len(tc.states))
		for _, state := range tc.states {
			panes = append(panes, PaneEntry{ProgramState: state})
		}
		if got := ProgramStatusSummary(panes); got != tc.want {
			t.Errorf("%s: summary = %q, want %q", tc.name, got, tc.want)
		}
	}
}
