package menu

import (
	"fmt"
	"strings"
)

// programStatusOrder lists the OSC 7501 states worth a mention on a row that
// stands for several panes, most urgent first. idle and done need nothing
// from the user and are left out.
var programStatusOrder = []string{"blocked", "error", "working"}

// ProgramStatusSummary counts the panes that are blocked, in error or
// working, e.g. "[1 blocked, 2 working]". It is empty when none are.
func ProgramStatusSummary(panes []PaneEntry) string {
	counts := make(map[string]int, len(programStatusOrder))
	for _, p := range panes {
		counts[p.ProgramState]++
	}
	var parts []string
	for _, state := range programStatusOrder {
		if n := counts[state]; n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n, state))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return "[" + strings.Join(parts, ", ") + "]"
}
