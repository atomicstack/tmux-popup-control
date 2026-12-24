package tmux

import (
	"strings"
	"time"
)

// spawnAttempts bounds how often one pane-spawning command is tried. With
// spawnRetryDelay doubling after each failure the retries span about 1.5s.
const spawnAttempts = 6

const spawnRetryDelay = 50 * time.Millisecond

// transientSpawnFailure is how tmux reports forkpty() failing with ENXIO on
// macOS. The xnu pty driver returns it for a moment while ptys are being
// opened and closed elsewhere on the machine (just after boot, or while a
// large server is torn down); the same command succeeds when repeated.
const transientSpawnFailure = "fork failed: Device not configured"

var spawnRetrySleep = time.Sleep

// spawnCommand runs a tmux command that starts a pane process (new-session,
// new-window, split-window, respawn-pane), repeating it when the fork fails
// transiently. Repeating is safe: tmux removes the half-built pane, window or
// session on a failed fork, and a failed respawn leaves the pane in place
// without a process.
func spawnCommand(client tmuxClient, args ...string) (string, error) {
	delay := spawnRetryDelay
	for attempt := 1; ; attempt++ {
		out, err := client.Command(args...)
		if err == nil || attempt == spawnAttempts || !strings.Contains(err.Error(), transientSpawnFailure) {
			return out, err
		}
		spawnRetrySleep(delay)
		delay *= 2
	}
}
