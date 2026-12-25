package tmux

import (
	"cmp"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"time"

	gotmux "github.com/atomicstack/gotmuxcc/gotmuxcc"
)

// NewSession creates a detached session and returns its tmux id ($N) so the
// caller can switch to it without relying on the name, which may contain
// characters tmux cannot target by.
func NewSession(socketPath, name string) (string, error) {
	client, err := newTmux(socketPath)
	if err != nil {
		return "", err
	}

	session, err := client.NewSession(&gotmux.SessionOptions{Name: name})
	if err != nil {
		return "", err
	}
	if session == nil {
		return "", nil
	}
	return strings.TrimSpace(session.Id), nil
}

func RenameSession(socketPath, target, newName string) error {
	client, err := newTmux(socketPath)
	if err != nil {
		return err
	}

	trimmedTarget := strings.TrimSpace(target)
	if trimmedTarget == "" {
		return fmt.Errorf("session target required")
	}
	session, err := findSession(client, trimmedTarget)
	if err != nil {
		return err
	}
	if session == nil {
		return fmt.Errorf("session %s not found", trimmedTarget)
	}
	return session.Rename(newName)
}

func DetachSessions(socketPath string, targets []string) error {
	if len(targets) == 0 {
		return nil
	}
	client, err := newTmux(socketPath)
	if err != nil {
		return err
	}

	for _, target := range targets {
		trimmed := strings.TrimSpace(target)
		if trimmed == "" {
			continue
		}
		hasClient, err := sessionHasClient(client, trimmed)
		if err != nil {
			return err
		}
		if !hasClient {
			continue
		}
		session, err := findSession(client, trimmed)
		if err != nil {
			return err
		}
		if session == nil {
			continue
		}
		if err := session.Detach(); err != nil {
			return err
		}
	}
	return nil
}

func KillSessions(socketPath string, targets []string) error {
	if len(targets) == 0 {
		return nil
	}
	client, err := newTmux(socketPath)
	if err != nil {
		return err
	}

	for _, target := range targets {
		trimmed := strings.TrimSpace(target)
		if trimmed == "" {
			continue
		}
		session, err := findSession(client, trimmed)
		if err != nil {
			return err
		}
		if session == nil {
			continue
		}
		id := session.ID()
		if err := session.Kill(); err != nil {
			return err
		}
		if waitForSessionRemoval(client, id) {
			continue
		}
		// The kill was acknowledged but the session is still listed: send
		// it again by id. A session that vanished meanwhile is not an error.
		if _, err := client.Command("kill-session", "-t", id); err != nil && sessionExists(client, id) {
			return fmt.Errorf("failed to kill session %s [%s]: %w", trimmed, id, err)
		}
		if !waitForSessionRemoval(client, id) {
			return fmt.Errorf("session %s [%s] still exists after kill", trimmed, id)
		}
	}
	return nil
}

// sessionRemovalTimeout is how long a kill is given to take effect.
var sessionRemovalTimeout = 2 * time.Second

func waitForSessionRemoval(client tmuxClient, id string) bool {
	return pollUntil(sessionRemovalTimeout, 20*time.Millisecond, func() bool {
		return !sessionExists(client, id)
	}) || !sessionExists(client, id)
}

// sessionExists asks tmux, over the control-mode connection, whether the
// session with this id is still there.
func sessionExists(client tmuxClient, id string) bool {
	_, err := client.Command("has-session", "-t", id)
	return err == nil
}

// pollUntil repeatedly invokes done until it returns true or the timeout
// elapses, sleeping interval between attempts. It returns true if done
// succeeded within the timeout. The condition is always checked at least once.
func pollUntil(timeout, interval time.Duration, done func() bool) bool {
	deadline := time.Now().Add(timeout)
	for {
		if done() {
			return true
		}
		if !time.Now().Before(deadline) {
			return false
		}
		time.Sleep(interval)
	}
}

func ResolveSocketPath(flagValue string) (string, error) {
	if socket := cmp.Or(flagValue, os.Getenv("TMUX_POPUP_CONTROL_SOCKET"), os.Getenv("TMUX_POPUP_SOCKET")); socket != "" {
		return socket, nil
	}
	if tmuxEnv := os.Getenv("TMUX"); tmuxEnv != "" {
		if first, _, _ := strings.Cut(tmuxEnv, ","); first != "" {
			return first, nil
		}
	}
	baseDir := cmp.Or(os.Getenv("TMUX_TMPDIR"), "/tmp")
	u, err := user.Current()
	if err != nil {
		return "", err
	}
	return filepath.Join(baseDir, fmt.Sprintf("tmux-%s", u.Uid), "default"), nil
}

// findSession resolves a session target to a handle. A "$N" target is matched
// against session ids; anything else is treated as the complete session name
// (names may legitimately contain ':' on tmux next-3.8, so nothing is cut).
func findSession(client tmuxClient, target string) (sessionHandle, error) {
	deadline := time.Now().Add(500 * time.Millisecond)
	for {
		var session *gotmux.Session
		var err error
		if strings.HasPrefix(target, "$") {
			session, err = sessionByID(client, target)
		} else {
			session, err = client.GetSessionByName(target)
		}
		if err != nil {
			return nil, err
		}
		if handle := newSessionHandle(session); handle != nil {
			return handle, nil
		}
		if time.Now().After(deadline) {
			return nil, nil
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// sessionByID looks a session up by its tmux id ($N).
func sessionByID(client tmuxClient, id string) (*gotmux.Session, error) {
	sessions, err := client.ListSessions()
	if err != nil {
		return nil, err
	}
	for _, s := range sessions {
		if s != nil && strings.TrimSpace(s.Id) == id {
			return s, nil
		}
	}
	return nil, nil
}

func sessionHasClient(client tmuxClient, session string) (bool, error) {
	clients, err := client.ListClients()
	if err != nil {
		return false, err
	}
	for _, c := range clients {
		if c == nil {
			continue
		}
		if strings.TrimSpace(c.Session) == session {
			return true, nil
		}
	}
	return false, nil
}
