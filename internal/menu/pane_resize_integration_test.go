package menu

import (
	"testing"

	"github.com/atomicstack/tmux-popup-control/internal/testutil"
	"github.com/atomicstack/tmux-popup-control/internal/tmux"
)

// TestPaneResizeTargetsHostPaneIntegration pins that pane:resize resizes the
// pane the popup was launched from. The popup is a modal floating pane, and
// tmux resolves an untargeted command to it, so an untargeted resize-pane
// changed the size of the popup and left the user's pane alone.
func TestPaneResizeTargetsHostPaneIntegration(t *testing.T) {
	testutil.RequireTmux(t)
	socket, cleanup, _ := testutil.StartIsolatedTmuxServer(t)
	defer cleanup()
	t.Cleanup(tmux.Shutdown)

	host := tmuxOut(t, socket, "display-message", "-p", "-t", "tmux-popup-control-test:", "#{pane_id}")
	tmuxOut(t, socket, "split-window", "-d", "-h", "-t", host)
	popup := tmuxOut(t, socket, "new-pane", "-d", "-P", "-F", "#{pane_id}", "-t", host,
		"-O", "-x", "50%", "-y", "50%", "-X", "25%", "-Y", "25%")
	t.Setenv("TMUX_PANE", popup)
	t.Setenv("TMUX_POPUP_CONTROL_PANE_ID", host)

	hostBefore := tmuxOut(t, socket, "display-message", "-p", "-t", host, "#{pane_width}")
	popupBefore := tmuxOut(t, socket, "display-message", "-p", "-t", popup, "#{pane_width}x#{pane_height}")

	msg := PaneResizeAction(Context{SocketPath: socket, CurrentPaneID: host}, "left", "5")()
	if res, ok := msg.(ActionResult); !ok || res.Err != nil {
		t.Fatalf("pane:resize: %#v", msg)
	}

	if after := tmuxOut(t, socket, "display-message", "-p", "-t", popup, "#{pane_width}x#{pane_height}"); after != popupBefore {
		t.Errorf("popup pane resized from %s to %s", popupBefore, after)
	}
	if after := tmuxOut(t, socket, "display-message", "-p", "-t", host, "#{pane_width}"); after == hostBefore {
		t.Errorf("host pane width still %s after resizing left by 5", after)
	}
}
