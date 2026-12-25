package menu

import (
	"slices"
	"testing"
	"time"

	"github.com/atomicstack/tmux-popup-control/internal/extract"
	"github.com/atomicstack/tmux-popup-control/internal/testutil"
	"github.com/atomicstack/tmux-popup-control/internal/tmux"
)

// extractedPaths loads the extract menu until it offers want (order ignored)
// or the deadline passes, and returns what it offered last.
func extractedPaths(t *testing.T, ctx Context, want []string) []string {
	t.Helper()
	slices.Sort(want)
	var got []string
	deadline := time.Now().Add(5 * time.Second)
	for {
		items, err := loadExtractMenu(ctx)
		got = got[:0]
		for _, item := range items {
			got = append(got, item.ID)
		}
		slices.Sort(got)
		if err == nil && slices.Equal(got, want) {
			return got
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s area offered %q (err %v), want %q", ctx.ExtractGrabArea, got, err, want)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// TestExtractAreasIntegration pins what each visible-screen grab area covers
// against a real tmux: pane is the originating pane alone, viewport is every
// pane the window shows, and neither reads the popup's own floating pane.
func TestExtractAreasIntegration(t *testing.T) {
	testutil.RequireTmux(t)
	socket, cleanup, _ := testutil.StartIsolatedTmuxServer(t)
	defer cleanup()
	t.Cleanup(tmux.Shutdown)

	origin := tmuxOut(t, socket, "new-window", "-P", "-F", "#{pane_id}", "printf '/origin/file.txt\\n'; sleep 600")
	tmuxOut(t, socket, "split-window", "-d", "-t", origin, "printf '/other/file.txt\\n'; sleep 600")
	popup := tmuxOut(t, socket, "new-pane", "-d", "-t", origin, "-P", "-F", "#{pane_id}", "printf '/popup/file.txt\\n'; sleep 600")

	t.Setenv("TMUX_POPUP_CONTROL_PANE_ID", origin)
	t.Setenv("TMUX_PANE", popup)
	ctx := Context{SocketPath: socket, ExtractCategory: extract.Path}

	ctx.ExtractGrabArea = extract.Pane
	extractedPaths(t, ctx, []string{"/origin/file.txt"})

	ctx.ExtractGrabArea = extract.Viewport
	extractedPaths(t, ctx, []string{"/origin/file.txt", "/other/file.txt"})

	ctx.ExtractGrabArea = extract.WindowHistory
	extractedPaths(t, ctx, []string{"/origin/file.txt", "/other/file.txt"})

	// a zoomed window shows the originating pane and nothing else.
	tmuxOut(t, socket, "resize-pane", "-Z", "-t", origin)
	ctx.ExtractGrabArea = extract.Viewport
	extractedPaths(t, ctx, []string{"/origin/file.txt"})
}
