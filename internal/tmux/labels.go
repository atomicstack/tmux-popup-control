package tmux

import (
	"context"
	"fmt"
	"strings"

	gotmux "github.com/atomicstack/gotmuxcc/gotmuxcc"
)

func fetchSessionLabels(ctx context.Context, client tmuxClient, envFormat string) map[string]string {
	labelExpr := strings.TrimSpace(envFormat)
	if labelExpr != "" {
		labelExpr = fmt.Sprintf("#S: %s", labelExpr)
	} else {
		labelExpr = defaultSessionFormat
	}
	format := fmt.Sprintf("#{session_name}\t%s", labelExpr)
	lines, err := client.ListSessionsFormatContext(ctx, format)
	if err != nil {
		return map[string]string{}
	}
	labels := make(map[string]string, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		namePart, labelPart, _ := strings.Cut(line, "\t")
		name := strings.TrimSpace(namePart)
		if name == "" {
			continue
		}
		label := name
		if trimmed := strings.TrimSpace(labelPart); trimmed != "" {
			label = trimmed
		}
		labels[name] = label
	}
	return labels
}

// UnnamedSessionLabel stands in for the name of a session whose name is
// empty, which tmux allows (new-session -s ”).
const UnnamedSessionLabel = "(no name)"

func defaultLabelForSession(s *gotmux.Session) string {
	name := s.Name
	if name == "" {
		name = UnnamedSessionLabel
	}
	label := fmt.Sprintf("%s: %d window", name, s.Windows)
	if s.Windows != 1 {
		label += "s"
	}
	if s.Attached > 0 {
		label += " (attached)"
	}
	return label
}
