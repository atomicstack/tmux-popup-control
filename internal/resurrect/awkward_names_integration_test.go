package resurrect

import (
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/atomicstack/tmux-popup-control/internal/testutil"
	"github.com/atomicstack/tmux-popup-control/internal/tmux"
)

// serverShape lists every window of every session as
// "session|window index|window name|pane count", sorted.
func serverShape(t *testing.T, socket string) []string {
	t.Helper()
	out, err := tmuxCmd(socket, "list-windows", "-a", "-F", "#{session_name}|#{window_index}|#{window_name}|#{window_panes}").Output()
	if err != nil {
		t.Fatalf("list-windows: %v", err)
	}
	var lines []string
	for line := range strings.SplitSeq(strings.TrimRight(string(out), "\n"), "\n") {
		if line != "" {
			lines = append(lines, line)
		}
	}
	sort.Strings(lines)
	return lines
}

// tmux allows ":" and "." in a session name, and an empty name. A restore
// must rebuild such sessions with all their windows and panes: a target built
// as "name:index" cannot address them.
func TestRestoreSessionsWithAwkwardNamesIntegration(t *testing.T) {
	testutil.RequireTmux(t)

	type variant struct {
		name     string
		contents bool
	}
	var variants []variant
	for _, name := range []string{"a.b:c", "1:2", "", "a/b", "/abs", "../up"} {
		variants = append(variants, variant{name, false}, variant{name, true})
	}
	for _, v := range variants {
		name := v.name
		t.Run(fmt.Sprintf("name=%s,contents=%v", name, v.contents), func(t *testing.T) {
			socket1, cleanup1, logDir1 := testutil.StartIsolatedTmuxServer(t)
			defer cleanup1()
			t.Cleanup(func() { testutil.AssertNoServerCrash(t, logDir1) })

			// None of these names can be written as a target, so the setup
			// addresses the new session by its id ($1).
			steps := [][]string{
				{"new-session", "-d", "-s", name, "-n", "one", "-x", "80", "-y", "24", "printf 'saved-marker\\n'; exec sleep 600"},
				{"new-window", "-d", "-t", "$1:", "-n", "two"},
				{"split-window", "-d", "-t", "$1:two"},
				{"kill-session", "-t", "tmux-popup-control-test"},
			}
			for _, step := range steps {
				if out, err := tmuxCmd(socket1, step...).CombinedOutput(); err != nil {
					t.Fatalf("%v: %v: %s", step, err, out)
				}
			}
			want := serverShape(t, socket1)
			if len(want) != 2 {
				t.Fatalf("setup: want 2 windows, got %q", want)
			}

			saveDir := t.TempDir()
			for ev := range Save(t.Context(), Config{SocketPath: socket1, SaveDir: saveDir, Name: "awkward", CapturePaneContents: v.contents}) {
				if ev.Err != nil {
					t.Fatalf("save error: %v", ev.Err)
				}
			}
			tmux.Shutdown()
			entries, err := ListSaves(saveDir)
			if err != nil || len(entries) == 0 {
				t.Fatalf("no save file: %v", err)
			}

			socket2, cleanup2, logDir2 := testutil.StartIsolatedTmuxServer(t)
			defer cleanup2()
			t.Cleanup(func() { testutil.AssertNoServerCrash(t, logDir2) })

			for ev := range Restore(t.Context(), Config{SocketPath: socket2, SaveDir: saveDir}, entries[0].Path) {
				if ev.Err != nil {
					t.Fatalf("restore error: %v", ev.Err)
				}
			}
			tmux.Shutdown()

			var got []string
			for _, line := range serverShape(t, socket2) {
				if !strings.HasPrefix(line, "tmux-popup-control-test|") {
					got = append(got, line)
				}
			}
			if strings.Join(got, "\n") != strings.Join(want, "\n") {
				t.Fatalf("restored:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
			}
			if !v.contents {
				return
			}
			// The first pane's saved text must come back in the pane of the
			// restored session, not in some other session's pane.
			ids, err := tmuxCmd(socket2, "list-panes", "-a", "-F", "#{session_name}|#{window_index}|#{pane_id}").Output()
			if err != nil {
				t.Fatalf("list-panes: %v", err)
			}
			var paneID string
			for line := range strings.SplitSeq(string(ids), "\n") {
				if id, ok := strings.CutPrefix(line, name+"|0|"); ok {
					paneID = id
				}
			}
			if paneID == "" {
				t.Fatalf("no pane for session %q window 0 in %q", name, ids)
			}
			deadline := time.Now().Add(5 * time.Second)
			for {
				text, _ := tmuxCmd(socket2, "capture-pane", "-p", "-S", "-", "-t", paneID).Output()
				if strings.Contains(string(text), "saved-marker") {
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("restored pane %s does not show the saved text; it shows:\n%s", paneID, text)
				}
				time.Sleep(50 * time.Millisecond)
			}
		})
	}
}
