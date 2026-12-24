package tmux

import (
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"

	testutil "github.com/atomicstack/tmux-popup-control/internal/testutil"
)

// tmux expands formats in the name given to new-session -s and new-window
// -n, so a saved name such as "w #S" used to come back from a restore as
// "w <session name>". The names a restore replays must be stored as given.
func TestRestoreNamesKeepFormatCharactersIntegration(t *testing.T) {
	testutil.RequireTmux(t)
	socket, cleanup, logDir := testutil.StartTmuxServer(t)
	defer cleanup()
	t.Cleanup(func() {
		testutil.AssertNoServerCrash(t, logDir)
	})
	Shutdown()
	defer Shutdown()

	const (
		sessionName = "lit #S #{pane_id} c#"
		windowName  = "win #S #{window_id} #T x#"
	)
	if _, err := CreateSession(SessionSpec{SocketPath: socket, Name: sessionName}); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	sessions := tmuxLines(t, socket, "list-sessions", "-F", "#{session_id}\t#{session_name}")
	var sessionID string
	for _, line := range sessions {
		if id, name, ok := strings.Cut(line, "\t"); ok && name == sessionName {
			sessionID = id
		}
	}
	if sessionID == "" {
		t.Fatalf("no session named %q after CreateSession; sessions: %q", sessionName, sessions)
	}
	t.Cleanup(func() {
		_ = exec.Command("tmux", "-S", socket, "kill-session", "-t", sessionID).Run()
	})

	spec := WindowSpec{SocketPath: socket, Session: sessionName, Index: 7, Name: windowName, Dir: os.TempDir()}
	if err := CreateWindow(spec); err != nil {
		t.Fatalf("CreateWindow: %v", err)
	}
	windows := tmuxLines(t, socket, "list-windows", "-t", sessionID, "-F", "#{window_name}")
	if !slices.Contains(windows, windowName) {
		t.Fatalf("no window named %q after CreateWindow; windows: %q", windowName, windows)
	}
}

func tmuxLines(t *testing.T, socket string, args ...string) []string {
	t.Helper()
	out, err := exec.Command("tmux", append([]string{"-S", socket}, args...)...).Output()
	if err != nil {
		t.Fatalf("tmux %v: %v", args, err)
	}
	return strings.Split(strings.TrimRight(string(out), "\n"), "\n")
}
