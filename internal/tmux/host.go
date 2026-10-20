package tmux

import (
	"context"
	"os"
	"strings"
)

// hostPaneID returns the pane ID (e.g. "%4") of the pane that was active
// when the popup was opened. the main.tmux launcher captures #{pane_id} before opening
// display-popup and passes it as TMUX_POPUP_CONTROL_PANE_ID.
func hostPaneID() string {
	return strings.TrimSpace(os.Getenv("TMUX_POPUP_CONTROL_PANE_ID"))
}

// OriginPaneID returns the pane ID that launched the popup. Exported wrapper
// around hostPaneID for consumers outside this package (the extract feature).
func OriginPaneID() string {
	return hostPaneID()
}

// hostSessionID returns the session ID of the popup's host session in
// tmux's "$N" format (e.g. "$1"). It checks TMUX_POPUP_CONTROL_SESSION_ID
// (set by the main.tmux launcher) first, then falls back to parsing the TMUX env var.
func hostSessionID() string {
	if id := strings.TrimSpace(os.Getenv("TMUX_POPUP_CONTROL_SESSION_ID")); id != "" {
		if !strings.HasPrefix(id, "$") {
			id = "$" + id
		}
		return id
	}
	parts := strings.Split(os.Getenv("TMUX"), ",")
	if len(parts) >= 3 {
		if id := strings.TrimSpace(parts[2]); id != "" {
			return "$" + id
		}
	}
	return ""
}

// hostSession resolves hostSessionID to the session's current name. ok is
// false when the host session is unknown or gone; the name alone cannot say
// so, because tmux allows a session with an empty name.
func hostSession(ctx context.Context, client tmuxClient) (id, name string, ok bool) {
	id = hostSessionID()
	if id == "" {
		return "", "", false
	}
	sessions, err := client.ListSessionsContext(ctx)
	if err != nil {
		return "", "", false
	}
	for _, s := range sessions {
		if s.Id == id {
			return id, s.Name, true
		}
	}
	return "", "", false
}

// hostSessionName resolves hostSessionID to the session's current name.
func hostSessionName(ctx context.Context, client tmuxClient) string {
	_, name, _ := hostSession(ctx, client)
	return name
}

// currentSession is the popup's host session, or failing that the session of
// the first attached client. The host session is known by id; the fallback
// only knows a name, so id is empty for it. ok is false when neither is known.
func currentSession(ctx context.Context, client tmuxClient) (id, name string, ok bool) {
	if id, name, ok := hostSession(ctx, client); ok {
		return id, name, true
	}
	if clients, err := client.ListClientsContext(ctx); err == nil {
		for _, c := range clients {
			if c != nil && !c.ControlMode && c.Session != "" {
				return "", c.Session, true
			}
		}
	}
	return "", "", false
}

// currentSessionName is the name of currentSession, empty when unknown.
func currentSessionName(ctx context.Context, client tmuxClient) string {
	_, name, _ := currentSession(ctx, client)
	return name
}
