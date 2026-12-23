package testutil

import (
	"context"
	"testing"
	"time"
)

// A pane whose program reports "blocked" with OSC 7501 must be findable from
// the collapsed session tree: the session's own row says so, and filtering the
// pane list for the state finds the pane.
func TestProgramStatusShownInTreeAndPaneListIntegration(t *testing.T) {
	socket, cleanup, logDir := StartTmuxServer(t)
	defer cleanup()
	t.Cleanup(func() { AssertNoServerCrash(t, logDir) })

	const reporting = "status-reporter"
	report := `printf '\033]7501;state=blocked:kind=permission:app=demo\033\\'; sleep 600`
	if err := TmuxCommand(socket, "new-session", "-d", "-s", reporting, "sh", "-c", report).Run(); err != nil {
		t.Fatalf("create reporting session: %v", err)
	}
	t.Cleanup(func() { _ = TmuxCommand(socket, "kill-session", "-t", reporting).Run() })

	bin := BuildBinary(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	noPreview := []string{"export TMUX_POPUP_CONTROL_NO_PREVIEW=1"}
	tree, _ := launchBinaryWithEnv(t, bin, socket, "ui-status-tree", "session:tree", noPreview)
	t.Cleanup(func() { _ = TmuxCommand(socket, "kill-session", "-t", "ui-status-tree").Run() })
	WaitForContent(t, ctx, socket, tree, reporting+" (1 windows) [1 blocked]")

	panes, _ := launchBinaryWithEnv(t, bin, socket, "ui-status-panes", "pane:switch", noPreview)
	t.Cleanup(func() { _ = TmuxCommand(socket, "kill-session", "-t", "ui-status-panes").Run() })
	WaitForContent(t, ctx, socket, panes, MenuReadyMarker)
	SendText(t, socket, panes, "blocked")
	WaitForContent(t, ctx, socket, panes, "[demo blocked (permission)]")
}
