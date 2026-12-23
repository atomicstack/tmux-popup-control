package tmux

import (
	"os/exec"
	"strings"
	"testing"
	"time"

	testutil "github.com/atomicstack/tmux-popup-control/internal/testutil"
)

// A program reports what it is doing with OSC 7501 and tmux keeps it per
// pane (pane_program_state and friends). The pane snapshot carries it and the
// default pane label shows it, so a pane waiting on the user can be found.
func TestFetchPanesCarriesProgramStatusIntegration(t *testing.T) {
	testutil.RequireTmux(t)
	socket, cleanup, logDir := testutil.StartTmuxServer(t)
	defer cleanup()
	t.Cleanup(func() {
		testutil.AssertNoServerCrash(t, logDir)
	})
	Shutdown()
	defer Shutdown()
	t.Setenv("TMUX_POPUP_CONTROL_PANE_FORMAT", "")
	t.Setenv("TMUX_POPUP_CONTROL_PANE_FILTER", "")

	const session = "program-status-integration"
	report := `printf '\033]7501;state=blocked:kind=permission:app=demo\033\\'; sleep 600`
	if err := exec.Command("tmux", "-S", socket, "new-session", "-d", "-s", session, "sh", "-c", report).Run(); err != nil {
		t.Fatalf("new-session: %v", err)
	}
	t.Cleanup(func() { _ = exec.Command("tmux", "-S", socket, "kill-session", "-t", session).Run() })
	if err := exec.Command("tmux", "-S", socket, "split-window", "-d", "-t", session, "sleep", "600").Run(); err != nil {
		t.Fatalf("split-window: %v", err)
	}

	var reporting, quiet *Pane
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		snap, err := FetchPanes(socket)
		if err != nil {
			t.Fatalf("FetchPanes: %v", err)
		}
		reporting, quiet = nil, nil
		for i, p := range snap.Panes {
			if p.Session != session {
				continue
			}
			if p.Index == 0 {
				reporting = &snap.Panes[i]
			} else {
				quiet = &snap.Panes[i]
			}
		}
		if reporting != nil && reporting.ProgramState != "" {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if reporting == nil || quiet == nil {
		t.Fatalf("expected two panes in %s, got reporting=%v quiet=%v", session, reporting, quiet)
	}
	if reporting.ProgramState != "blocked" || reporting.ProgramKind != "permission" || reporting.ProgramName != "demo" {
		t.Fatalf("program status = %q / %q / %q, want blocked / permission / demo",
			reporting.ProgramState, reporting.ProgramKind, reporting.ProgramName)
	}
	if want := "[demo blocked (permission)]"; !strings.Contains(reporting.Label, want) {
		t.Fatalf("label %q does not show %q", reporting.Label, want)
	}
	if quiet.ProgramState != "" || strings.Contains(quiet.Label, "blocked") {
		t.Fatalf("pane without a report has status %q, label %q", quiet.ProgramState, quiet.Label)
	}
}
