package menu

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/atomicstack/tmux-popup-control/internal/extract"
	"github.com/atomicstack/tmux-popup-control/internal/testutil"
	"github.com/atomicstack/tmux-popup-control/internal/tmux"
)

// osc133Session prints what a shell with OSC 133 integration would: two
// prompt / command / output cycles and a third, empty prompt.
const osc133Session = `p() { printf '\033]133;A\033\\$ '; }
c() { printf '%s\n\033]133;C\033\\' "$1"; }
d() { printf '\033]133;D;%s\033\\' "$1"; }
p; c 'ls old'; printf '/old/first.txt\n'; d 0
p; c 'ls new'; printf '/new/one.txt /new/two.txt\nplain words\n'; d 0
p; sleep 600`

// TestExtractLastOutputIntegration pins the last-output grab area against a
// real tmux: only the tokens of the most recent command's output are offered,
// not those of earlier commands or of the prompts.
func TestExtractLastOutputIntegration(t *testing.T) {
	testutil.RequireTmux(t)
	socket, cleanup, _ := testutil.StartIsolatedTmuxServer(t)
	defer cleanup()
	t.Cleanup(tmux.Shutdown)

	marked := tmuxOut(t, socket, "new-window", "-d", "-P", "-F", "#{pane_id}", "sh", "-c", osc133Session)
	plain := tmuxOut(t, socket, "new-window", "-d", "-P", "-F", "#{pane_id}", "printf '$ ls\\n/plain/file.txt\\n'; sleep 600")

	t.Setenv("TMUX_POPUP_CONTROL_PANE_ID", marked)
	ctx := Context{SocketPath: socket, ExtractGrabArea: extract.LastOutput, ExtractCategory: extract.Path}
	var got []string
	deadline := time.Now().Add(5 * time.Second)
	for {
		items, err := loadExtractMenu(ctx)
		got = got[:0]
		for _, item := range items {
			got = append(got, item.ID)
		}
		if err == nil && len(got) == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("paths from the last output = %q (err %v), want /new/one.txt and /new/two.txt", got, err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if joined := strings.Join(got, " "); !strings.Contains(joined, "/new/one.txt") || !strings.Contains(joined, "/new/two.txt") {
		t.Fatalf("paths from the last output = %q", got)
	}

	// A pane with no OSC 133 marks has no "last output" to offer.
	t.Setenv("TMUX_POPUP_CONTROL_PANE_ID", plain)
	if _, err := loadExtractMenu(ctx); !errors.Is(err, errNoCommandOutput) {
		t.Fatalf("unmarked pane: error = %v, want errNoCommandOutput", err)
	}
}
