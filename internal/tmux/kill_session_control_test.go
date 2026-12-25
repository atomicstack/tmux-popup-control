package tmux

import (
	"errors"
	"slices"
	"testing"

	gotmux "github.com/atomicstack/gotmuxcc/gotmuxcc"
)

// goneAfterKill makes has-session fail, as tmux does once a session is gone.
func goneAfterKill(parts ...string) (string, error) {
	if len(parts) > 0 && parts[0] == "has-session" {
		return "", errors.New("can't find session")
	}
	return "", nil
}

// Killing a session and confirming it is gone both go over the control-mode
// connection: no tmux subprocess is started.
func TestKillSessionsConfirmsOverControlMode(t *testing.T) {
	handle := &stubSessionHandle{id: "$3"}
	fake := &fakeClient{sessions: []*gotmux.Session{{Name: "dev", Id: "$3"}}, commandFn: goneAfterKill}
	fake.useSessionHandles(t, map[string]*stubSessionHandle{"dev": handle})
	withStubTmux(t, func(string) (tmuxClient, error) { return fake, nil })
	withStubCommander(t, func(name string, args ...string) commander {
		t.Errorf("started a subprocess: %s %v", name, args)
		return stubCommander{err: errors.New("no subprocess expected")}
	})

	if err := KillSessions("", []string{"$3"}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if handle.killCalls != 1 {
		t.Fatalf("kill calls = %d, want 1", handle.killCalls)
	}
	if !slices.ContainsFunc(fake.commandCalls, func(c []string) bool {
		return slices.Equal(c, []string{"has-session", "-t", "$3"})
	}) {
		t.Fatalf("has-session was not sent over control mode: %v", fake.commandCalls)
	}
}

// A session that survives the handle's kill is killed again by id, and an
// error is reported only if it is still there after that.
func TestKillSessionsRetriesASurvivingSession(t *testing.T) {
	restore := sessionRemovalTimeout
	sessionRemovalTimeout = 0
	t.Cleanup(func() { sessionRemovalTimeout = restore })

	handle := &stubSessionHandle{id: "$3"}
	killed := false
	fake := &fakeClient{sessions: []*gotmux.Session{{Name: "dev", Id: "$3"}}}
	fake.commandFn = func(parts ...string) (string, error) {
		switch parts[0] {
		case "kill-session":
			killed = true
		case "has-session":
			if killed {
				return "", errors.New("can't find session")
			}
		}
		return "", nil
	}
	fake.useSessionHandles(t, map[string]*stubSessionHandle{"dev": handle})
	withStubTmux(t, func(string) (tmuxClient, error) { return fake, nil })

	if err := KillSessions("", []string{"$3"}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !killed {
		t.Fatal("the surviving session was not killed again by id")
	}
}
