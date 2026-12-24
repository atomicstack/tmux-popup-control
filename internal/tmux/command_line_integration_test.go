package tmux

import (
	"os/exec"
	"strings"
	"testing"
	"time"

	testutil "github.com/atomicstack/tmux-popup-control/internal/testutil"
)

// A shell with OSC 133 integration tells tmux the command line it runs and
// its exit status. The default pane label shows the running command line in
// place of the bare process name, and marks a pane whose last command failed.
func TestPaneLabelShowsCommandLineIntegration(t *testing.T) {
	testutil.RequireTmux(t)
	socket, cleanup, logDir := testutil.StartTmuxServer(t)
	defer cleanup()
	t.Cleanup(func() { testutil.AssertNoServerCrash(t, logDir) })
	Shutdown()
	defer Shutdown()
	t.Setenv("TMUX_POPUP_CONTROL_PANE_FORMAT", "")
	t.Setenv("TMUX_POPUP_CONTROL_PANE_FILTER", "")

	const session = "command-line-integration"
	prompt := `printf '\033]133;A\033\\$ '; `
	// %09 is a tab: the snapshot is tab-separated, so it must not split the label.
	running := prompt + `printf 'make\n\033]133;C;cmdline_url=make%%20%%20test%%09-v%%20%%23S\033\\'; exec sleep 600`
	failed := prompt + `printf 'false\n\033]133;C;cmdline_url=false\033\\\033]133;D;3\033\\'; ` + prompt + `exec sleep 600`
	steps := [][]string{
		{"new-session", "-d", "-s", session, "-x", "200", "-y", "40", "sh", "-c", running},
		{"split-window", "-d", "-t", session, "sh", "-c", failed},
		{"split-window", "-d", "-t", session, "sleep", "600"},
		{"select-layout", "-t", session, "even-vertical"},
	}
	for _, step := range steps {
		if out, err := exec.Command("tmux", append([]string{"-S", socket}, step...)...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %v: %s", step, err, out)
		}
	}
	t.Cleanup(func() { _ = exec.Command("tmux", "-S", socket, "kill-session", "-t", session).Run() })

	// A split lands right after the active pane, so the plain pane is index 1.
	want := []string{
		`] make test\t-v #S  [`, // running: the command line; two spaces collapsed, the tab printed as "\t", "#S" literal
		"] sleep  [",            // no OSC 133: the process name alone
		"] sleep [exit 3]  [",   // finished with status 3: the process name and the exit status
	}
	var labels []string
	deadline := time.Now().Add(5 * time.Second)
	for {
		snap, err := FetchPanes(socket)
		if err != nil {
			t.Fatalf("FetchPanes: %v", err)
		}
		labels = labels[:0]
		for _, p := range snap.Panes {
			if p.Session == session {
				labels = append(labels, p.Label)
			}
		}
		ok := len(labels) == len(want)
		for i := 0; ok && i < len(want); i++ {
			ok = strings.Contains(labels[i], want[i])
		}
		if ok {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("labels:\n%s\nwant them to contain, in order:\n%s", strings.Join(labels, "\n"), strings.Join(want, "\n"))
		}
		time.Sleep(100 * time.Millisecond)
	}
}
