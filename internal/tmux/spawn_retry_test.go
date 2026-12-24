package tmux

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	testutil "github.com/atomicstack/tmux-popup-control/internal/testutil"
)

// the error a restore reported on 2026-12-24 (and on 2026-10-28): macOS
// forkpty() fails with ENXIO for a moment while ptys are being torn down
// elsewhere on the machine.
const transientForkFailure = `failed to run command: tmux error for "respawn-pane -k -t $1:0": respawn pane failed: fork failed: Device not configured`

func withInstantSpawnRetry(t *testing.T) {
	t.Helper()
	prev := spawnRetrySleep
	spawnRetrySleep = func(time.Duration) {}
	t.Cleanup(func() { spawnRetrySleep = prev })
}

// failingSpawns fails the first n calls of the named tmux command with the
// transient fork failure and answers every other call with output.
func failingSpawns(command string, n int, output string) func(...string) (string, error) {
	return func(parts ...string) (string, error) {
		if parts[0] == command && n > 0 {
			n--
			return "", errors.New(transientForkFailure)
		}
		return output, nil
	}
}

func countCalls(fake *fakeClient, command string) int {
	count := 0
	for _, call := range fake.commandCalls {
		if call[0] == command {
			count++
		}
	}
	return count
}

func TestSpawnCommandsRetryTransientForkFailure(t *testing.T) {
	cases := []struct {
		command string
		output  string
		run     func() error
	}{
		{"respawn-pane", "", func() error {
			return RespawnPane(PaneSpec{Target: "$1:0", Dir: "/tmp"})
		}},
		{"split-window", "%1\n", func() error {
			return SplitPane(PaneSpec{Target: "$1:0", Dir: "/tmp"})
		}},
		{"new-window", "", func() error {
			return CreateWindow(WindowSpec{Session: "$1", Index: 1, Name: "w", Dir: "/tmp"})
		}},
		{"new-session", "$1:@1:0\n", func() error {
			_, err := CreateSession(SessionSpec{Name: "s", Dir: "/tmp"})
			return err
		}},
	}
	for _, tc := range cases {
		t.Run(tc.command, func(t *testing.T) {
			withInstantSpawnRetry(t)
			fake := &fakeClient{commandFn: failingSpawns(tc.command, 2, tc.output)}
			withStubTmux(t, func(string) (tmuxClient, error) { return fake, nil })

			if err := tc.run(); err != nil {
				t.Fatalf("a fork failure that clears on retry must not fail %s: %v", tc.command, err)
			}
			if got := countCalls(fake, tc.command); got != 3 {
				t.Fatalf("%s ran %d times, want 3 (two failures, one success)", tc.command, got)
			}
		})
	}
}

func TestSpawnCommandGivesUpOnPersistentForkFailure(t *testing.T) {
	withInstantSpawnRetry(t)
	fake := &fakeClient{commandFn: failingSpawns("respawn-pane", 1000, "")}
	withStubTmux(t, func(string) (tmuxClient, error) { return fake, nil })

	err := RespawnPane(PaneSpec{Target: "$1:0"})
	if err == nil || !strings.Contains(err.Error(), "fork failed: Device not configured") {
		t.Fatalf("expected the fork failure to be returned, got %v", err)
	}
	if got := countCalls(fake, "respawn-pane"); got != spawnAttempts {
		t.Fatalf("respawn-pane ran %d times, want %d", got, spawnAttempts)
	}
}

func TestSpawnCommandDoesNotRetryOtherErrors(t *testing.T) {
	withInstantSpawnRetry(t)
	fake := &fakeClient{commandErr: errors.New("can't find pane: $1:0")}
	withStubTmux(t, func(string) (tmuxClient, error) { return fake, nil })

	if err := RespawnPane(PaneSpec{Target: "$1:0"}); err == nil {
		t.Fatal("expected an error")
	}
	if got := countCalls(fake, "respawn-pane"); got != 1 {
		t.Fatalf("respawn-pane ran %d times, want 1", got)
	}
}

// flakySpawnClient is a real control-mode client whose first respawn-pane is
// answered with the transient fork failure instead of reaching tmux. The
// kernel race itself cannot be provoked on demand, so the failure is injected
// at the client; everything after it runs against a real server.
type flakySpawnClient struct {
	tmuxClient
	failures int
}

func (c *flakySpawnClient) Command(parts ...string) (string, error) {
	if parts[0] == "respawn-pane" && c.failures > 0 {
		c.failures--
		return "", errors.New(transientForkFailure)
	}
	return c.tmuxClient.Command(parts...)
}

func TestRespawnPaneSurvivesTransientForkFailureIntegration(t *testing.T) {
	testutil.RequireTmux(t)
	socket, cleanup, logDir := testutil.StartTmuxServer(t)
	defer cleanup()
	t.Cleanup(func() {
		testutil.AssertNoServerCrash(t, logDir)
	})
	Shutdown()
	defer Shutdown()
	withInstantSpawnRetry(t)

	sessionID, err := CreateSession(SessionSpec{SocketPath: socket, Name: "flaky"})
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	t.Cleanup(func() {
		_ = exec.Command("tmux", "-S", socket, "kill-session", "-t", sessionID).Run()
	})

	realClient, err := newTmux(socket)
	if err != nil {
		t.Fatalf("newTmux: %v", err)
	}
	flaky := &flakySpawnClient{tmuxClient: realClient, failures: 1}
	prev := newTmux
	newTmux = func(string) (tmuxClient, error) { return flaky, nil }
	t.Cleanup(func() { newTmux = prev })

	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("EvalSymlinks: %v", err)
	}
	marker := filepath.Join(dir, "respawned")
	command := "touch " + marker + "; exec sleep 600"
	if err := RespawnPane(PaneSpec{SocketPath: socket, Target: sessionID + ":0", Dir: dir, Command: command}); err != nil {
		t.Fatalf("RespawnPane after one transient fork failure: %v", err)
	}
	if flaky.failures != 0 {
		t.Fatal("the injected failure was never hit")
	}

	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, statErr := os.Stat(marker); statErr == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the respawned pane never ran its command (no %s)", marker)
		}
		time.Sleep(50 * time.Millisecond)
	}
	paths := tmuxLines(t, socket, "list-panes", "-t", sessionID+":0", "-F", "#{pane_start_path}")
	if len(paths) != 1 || paths[0] != dir {
		t.Fatalf("pane start path = %q, want %q", paths, dir)
	}
}
