package ui

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
)

// A cell segment takes the cell's background only when the cell has one. An
// unset background must not wipe the segment's own.
func TestPluginInstallCellStyledSegmentKeepsOwnBackground(t *testing.T) {
	own := lipgloss.NewStyle().Background(lipgloss.Color("#ff0000"))
	want := own.Render("x")
	if !strings.Contains(want, "\x1b[") {
		t.Skip("colour output is disabled in this environment")
	}
	if got := pluginInstallCellStyledSegment("x", own, lipgloss.NewStyle()); got != want {
		t.Errorf("segment with an unset cell background = %q, want its own background kept: %q", got, want)
	}

	cell := lipgloss.NewStyle().Background(lipgloss.Color("#0000ff"))
	if got, want := pluginInstallCellStyledSegment("x", own, cell), own.Background(lipgloss.Color("#0000ff")).Render("x"); got != want {
		t.Errorf("segment in a coloured cell = %q, want the cell background %q", got, want)
	}
}

// The tick on a finished save or restore is drawn by the UI from the event's
// kind; the resurrect package sends plain text.
func TestResurrectSuccessLineGetsATick(t *testing.T) {
	if got := styledResurrectLine(logEntry{message: "restored 2 session(s)", kind: "success"}); !strings.HasPrefix(got, "restored 2 session(s) ") || !strings.Contains(got, "✓") {
		t.Errorf("success line = %q, want the message followed by a tick", got)
	}
	if got := styledResurrectLine(logEntry{message: "plain", kind: "info"}); got != "plain" {
		t.Errorf("info line = %q, want it unchanged", got)
	}
}
