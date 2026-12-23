package tmux

import "strings"

// literalName escapes name for the tmux commands that expand formats in a
// name argument (new-session -s, new-window -n, rename-window, …), so tmux
// stores the name as given: without this "#S", "#{…}", "#(…)" and a trailing
// "#" are rewritten. "##" is tmux's escape for a literal "#". Targets (-t)
// are not expanded and must not be escaped.
func literalName(name string) string {
	return strings.ReplaceAll(name, "#", "##")
}
