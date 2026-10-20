package testutil

import (
	"context"
	"strings"
	"testing"
	"time"
)

// TestWindowSwitcherReflectsNewWindowPromptlyIntegration launches the window
// switcher, creates a window in the host session afterwards and expects it in
// the list well inside the 1.5s the old poller needed: the control-mode
// notification path lands in a few hundred milliseconds end to end.
func TestWindowSwitcherReflectsNewWindowPromptlyIntegration(t *testing.T) {
	socket, cleanup, logDir := StartIsolatedTmuxServer(t)
	defer cleanup()
	t.Cleanup(func() { AssertNoServerCrash(t, logDir) })
	installPlugin(t, socket)

	if err := TmuxCommand(socket, "new-session", "-d", "-s", "host", "-x", "160", "-y", "48", "sleep 300").Run(); err != nil {
		t.Fatalf("create host session: %v", err)
	}
	// The switcher omits the current window, so give it one entry to show.
	if err := TmuxCommand(socket, "new-window", "-d", "-t", "host:", "-n", "first-window", "sleep 300").Run(); err != nil {
		t.Fatalf("create first window: %v", err)
	}
	hostOut, err := TmuxCommand(socket, "display-message", "-p", "-t", "host:", "#{pane_id}").Output()
	if err != nil {
		t.Fatalf("host pane id: %v", err)
	}
	host := strings.TrimSpace(string(hostOut))

	launch := "#{E:@tmux-popup-control-launch} --root-menu window:switch"
	if out, err := TmuxCommand(socket, "run-shell", "-t", host, "-C", launch).CombinedOutput(); err != nil {
		t.Fatalf("launch: %v\n%s", err, out)
	}
	popup := waitForPopupPane(t, socket, host)

	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	WaitForContent(t, ctx, socket, popup, "first-window")

	start := time.Now()
	if err := TmuxCommand(socket, "new-window", "-d", "-t", "host:", "-n", "appeared-later", "sleep 300").Run(); err != nil {
		t.Fatalf("create second window: %v", err)
	}
	// A refresh driven by the %window-add notification: coalesced for 50ms,
	// at most 200ms behind the previous refresh, then one fetch and a render.
	// Polling alone could not show it before 1.5s.
	promptly, cancelPrompt := context.WithTimeout(ctx, time.Second)
	defer cancelPrompt()
	WaitForContent(t, promptly, socket, popup, "appeared-later")
	t.Logf("new window listed after %v", time.Since(start).Round(time.Millisecond))
}
