package extract

import "strings"

// LastCommandOutput returns the output of the most recent command that
// printed anything, from a capture made with `tmux capture-pane -p -F`.
//
// That capture starts every line with the line's flags and a space ("-" when
// it has none). Shell integration (OSC 133) makes tmux flag the first line of
// a command's output with "O" and each prompt line with "P", so an output
// runs from an "O" line up to the next "P" line; a line flagged "W" continues
// on the next one. ok is false when no command output is marked, which is the
// case in any pane whose shell does not emit OSC 133.
func LastCommandOutput(flagged string) (output string, ok bool) {
	type line struct {
		flags, text string
	}
	raw := strings.Split(strings.TrimSuffix(flagged, "\n"), "\n")
	lines := make([]line, 0, len(raw))
	for _, l := range raw {
		flags, text, _ := strings.Cut(l, " ")
		lines = append(lines, line{flags, text})
	}
	end := len(lines)
	for start := len(lines) - 1; start >= 0; start-- {
		isPrompt := strings.Contains(lines[start].flags, "P")
		if strings.Contains(lines[start].flags, "O") && !isPrompt {
			var b strings.Builder
			for _, l := range lines[start:end] {
				b.WriteString(l.text)
				if !strings.Contains(l.flags, "W") {
					b.WriteByte('\n')
				}
			}
			// The rows below the last line written are part of the capture.
			if text := strings.TrimRight(b.String(), " \n"); text != "" {
				return text + "\n", true
			}
		}
		if isPrompt {
			end = start
		}
	}
	return "", false
}
