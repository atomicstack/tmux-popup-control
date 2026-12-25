package menu

import (
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/atomicstack/tmux-popup-control/internal/format/table"
	"github.com/atomicstack/tmux-popup-control/internal/logging/events"
	"github.com/atomicstack/tmux-popup-control/internal/tmux"
)

func loadSessionMenu(Context) ([]Item, error) {
	return menuItemsFromIDs([]string{
		"kill",
		"detach",
		"rename",
		"new",
		"switch",
		"tree",
	}), nil
}

func loadSessionSwitchMenu(ctx Context) ([]Item, error) {
	return SessionSwitchMenuItems(ctx), nil
}

func loadSessionRenameMenu(ctx Context) ([]Item, error) {
	return SessionRenameItems(ctx.Sessions), nil
}

func loadSessionDetachMenu(ctx Context) ([]Item, error) {
	return SessionEntriesToItems(ctx.Sessions), nil
}

func loadSessionKillMenu(ctx Context) ([]Item, error) {
	return SessionEntriesToItems(ctx.Sessions), nil
}

var (
	killSessionsFn   = tmux.KillSessions
	detachSessionsFn = tmux.DetachSessions
	renameSessionFn  = tmux.RenameSession
	createSessionFn  = tmux.NewSession
)

func SessionNewAction(ctx Context, item Item) tea.Cmd {
	return func() tea.Msg {
		events.Session.NewPrompt(len(ctx.Sessions))
		return SessionPrompt{Context: ctx, Action: "session:new"}
	}
}

func SessionSwitchAction(ctx Context, item Item) tea.Cmd {
	target := ctx.sessionTarget(item.ID)
	return func() tea.Msg {
		events.Session.Switch(item.ID)
		if err := switchClientFn(ctx.SocketPath, ctx.ClientID, target); err != nil {
			return ActionResult{Err: err}
		}
		return ActionResult{Info: fmt.Sprintf("Switched to %s", item.Label)}
	}
}

func SessionRenameAction(ctx Context, item Item) tea.Cmd {
	target := strings.TrimSpace(item.ID)
	if target == "" {
		return failCmd("invalid session target")
	}
	// The item id is the tmux id for an unnamed session, which is not a
	// name to start editing from.
	initial := target
	if entry, ok := ctx.SessionEntryFor(target); ok {
		initial = entry.Name
	}
	return func() tea.Msg {
		events.Session.RenamePrompt(target)
		return SessionPrompt{
			Context: ctx,
			Action:  "session:rename",
			Target:  target,
			Initial: initial,
		}
	}
}

func SessionDetachAction(ctx Context, item Item) tea.Cmd {
	target := strings.TrimSpace(item.ID)
	label := strings.TrimSpace(item.Label)
	if target == "" {
		return failCmd("invalid session target")
	}
	tmuxTarget := ctx.sessionTarget(target)
	return runAction(
		func() { events.Session.Detach(target) },
		func() error { return detachSessionsFn(ctx.SocketPath, []string{tmuxTarget}) },
		fmt.Sprintf("Detached %s", label),
	)
}

func SessionKillAction(ctx Context, item Item) tea.Cmd {
	target := strings.TrimSpace(item.ID)
	label := strings.TrimSpace(item.Label)
	if target == "" {
		return failCmd("invalid session target")
	}
	tmuxTarget := ctx.sessionTarget(target)
	return runAction(
		func() { events.Session.Kill(target) },
		func() error { return killSessionsFn(ctx.SocketPath, []string{tmuxTarget}) },
		fmt.Sprintf("Killed %s", label),
	)
}

func SessionCreateCommand(req SessionRequest) tea.Cmd {
	return func() tea.Msg {
		name := strings.TrimSpace(req.Value)
		events.Session.Create(name)
		id, err := createSessionFn(req.Context.SocketPath, name)
		if err != nil {
			return ActionResult{Err: err}
		}
		// Switch by the new session's id: the name the user typed may
		// contain characters tmux cannot target by.
		target := strings.TrimSpace(id)
		if target == "" {
			target = name
		}
		if err := switchClientFn(req.Context.SocketPath, req.Context.ClientID, target); err != nil {
			return ActionResult{Err: fmt.Errorf("created session %s but failed to switch: %w", name, err)}
		}
		return ActionResult{Info: fmt.Sprintf("Created and switched to %s", name)}
	}
}

func SessionRenameCommand(req SessionRequest) tea.Cmd {
	return func() tea.Msg {
		target := strings.TrimSpace(req.Target)
		if target == "" {
			return ActionResult{Err: fmt.Errorf("session target required")}
		}
		name := strings.TrimSpace(req.Value)
		if name == "" {
			return ActionResult{Err: fmt.Errorf("session name required")}
		}
		events.Session.Rename(target, name)
		if err := renameSessionFn(req.Context.SocketPath, req.Context.sessionTarget(target), name); err != nil {
			return ActionResult{Err: err}
		}
		return ActionResult{Info: fmt.Sprintf("Renamed %s to %s", target, name)}
	}
}

func SessionCommandForAction(req SessionRequest) tea.Cmd {
	switch req.Action {
	case "session:rename":
		return SessionRenameCommand(req)
	default:
		return SessionCreateCommand(req)
	}
}

func loadSessionTreeMenu(ctx Context) ([]Item, error) {
	allExpanded := strings.TrimSpace(ctx.MenuArgs) == "expanded"
	treeState := NewTreeState(allExpanded)
	items := treeState.BuildTreeItems(TreeItemsInput{
		Sessions: ctx.Sessions,
		Windows:  ctx.Windows,
		Panes:    ctx.Panes,
	})
	return items, nil
}

// SessionTreeAction handles Enter on a tree item. It parses the item ID
// prefix to determine whether to switch session, window, or pane.
func SessionTreeAction(ctx Context, item Item) tea.Cmd {
	id := item.ID
	switch {
	case strings.HasPrefix(id, TreePrefixPane):
		// tree:p:%N (or a legacy display id for callers that built one).
		key := strings.TrimPrefix(id, TreePrefixPane)
		ref, ok := ctx.paneRef(key)
		if !ok {
			return func() tea.Msg { return ActionResult{Err: fmt.Errorf("unknown pane: %s", key)} }
		}
		label := strings.TrimSpace(item.Label)
		if label == "" {
			label = key
		}
		return func() tea.Msg {
			events.Session.Switch(ref.SessionID)
			if err := switchPaneFn(ctx.SocketPath, ctx.ClientID, ref); err != nil {
				return ActionResult{Err: err}
			}
			return ActionResult{Info: fmt.Sprintf("Switched to pane %s", label)}
		}
	case strings.HasPrefix(id, TreePrefixWindow):
		// tree:w:@N (or a legacy display id).
		key := strings.TrimPrefix(id, TreePrefixWindow)
		win, ok := ctx.WindowEntryFor(key)
		if !ok {
			return func() tea.Msg { return ActionResult{Err: fmt.Errorf("unknown window: %s", key)} }
		}
		sessionTarget := ctx.windowSessionTarget(win)
		windowTarget := win.InternalID
		if windowTarget == "" {
			windowTarget = win.ID
		}
		label := strings.TrimSpace(item.Label)
		if label == "" {
			label = win.ID
		}
		return func() tea.Msg {
			events.Session.Switch(win.Session)
			if err := switchClientFn(ctx.SocketPath, ctx.ClientID, sessionTarget); err != nil {
				return ActionResult{Err: err}
			}
			if err := selectWindowFn(ctx.SocketPath, windowTarget); err != nil {
				return ActionResult{Err: err}
			}
			return ActionResult{Info: fmt.Sprintf("Switched to window %s", label)}
		}
	case strings.HasPrefix(id, TreePrefixSession):
		// tree:s:$N (or a session name).
		key := strings.TrimPrefix(id, TreePrefixSession)
		target := ctx.sessionTarget(key)
		label := strings.TrimSpace(item.Label)
		if label == "" {
			label = key
		}
		return func() tea.Msg {
			events.Session.Switch(key)
			if err := switchClientFn(ctx.SocketPath, ctx.ClientID, target); err != nil {
				return ActionResult{Err: err}
			}
			return ActionResult{Info: fmt.Sprintf("Switched to %s", label)}
		}
	default:
		return func() tea.Msg { return ActionResult{Err: fmt.Errorf("unknown tree item: %s", id)} }
	}
}

// TODO(chunk-D3): menu.SessionEntry/WindowEntry/PaneEntry partly mirror
// tmux.Session/Window/Pane and are converted here and in window.go/pane.go.
// They are NOT pure 1:1 copies — each is a narrowed projection plus
// label-synthesis (see WindowEntriesFromTmux) and slice cloning — and
// internal/state imports internal/menu for them, so collapsing them into one
// shared model package would invert the state->menu dependency and relocate
// the label logic. That is a cross-cutting change deemed too risky for this
// stabilising final chunk and is deferred by design. A safe future change:
// introduce an internal/model package holding the entry types, move the
// FromTmux/label-synthesis there, and have both menu and state depend on it.
func SessionEntriesFromTmux(sessions []tmux.Session) []SessionEntry {
	entries := make([]SessionEntry, 0, len(sessions))
	for _, sess := range sessions {
		entry := SessionEntry{
			Name:     sess.Name,
			ID:       sess.ID,
			Label:    sess.Label,
			Attached: sess.Attached,
			Current:  sess.Current,
			Clients:  slices.Clone(sess.Clients),
			Windows:  sess.Windows,
		}
		entries = append(entries, entry)
	}
	return entries
}

// UnnamedSessionLabel is shown in place of an empty session name.
const UnnamedSessionLabel = tmux.UnnamedSessionLabel

// sessionItemID is the menu item id for a session: its name, which is what
// users filter on, or its tmux id when tmux let it have no name.
func sessionItemID(entry SessionEntry) string {
	if entry.Name != "" {
		return entry.Name
	}
	return entry.ID
}

// SessionDisplayName is the session's name, or a placeholder when it is empty.
func SessionDisplayName(entry SessionEntry) string {
	if entry.Name == "" {
		return UnnamedSessionLabel
	}
	return entry.Name
}

func SessionEntriesToItems(entries []SessionEntry) []Item {
	items := make([]Item, 0, len(entries))
	for _, entry := range entries {
		items = append(items, Item{ID: sessionItemID(entry), Label: entry.Label})
	}
	return items
}

func SessionRenameItems(entries []SessionEntry) []Item {
	ordered := make([]SessionEntry, 0, len(entries))
	var current *SessionEntry
	for _, entry := range entries {
		if entry.Current {
			copy := entry
			current = &copy
			continue
		}
		ordered = append(ordered, entry)
	}
	if current != nil {
		ordered = append(ordered, *current)
	}
	return sessionTableItems(ordered)
}

// SessionSwitchMenuItems produces the formatted table used on the session switch screen.
func SessionSwitchMenuItems(ctx Context) []Item {
	entries := make([]SessionEntry, 0, len(ctx.Sessions))
	for _, entry := range ctx.Sessions {
		if entry.Current && !ctx.IncludeCurrent {
			continue
		}
		entries = append(entries, entry)
	}
	if len(entries) == 0 {
		return nil
	}
	return sessionTableItems(entries)
}

func sessionTableItems(entries []SessionEntry) []Item {
	if len(entries) == 0 {
		return nil
	}
	rows := make([][]string, 0, len(entries))
	ids := make([]string, 0, len(entries))
	for _, entry := range entries {
		name := SessionDisplayName(entry)
		windows := fmt.Sprintf("%d windows", entry.Windows)
		status := sessionStatus(entry)
		current := ""
		if entry.Current {
			current = "current"
		}
		rows = append(rows, []string{name, windows, status, current})
		ids = append(ids, sessionItemID(entry))
	}
	return tableItems(rows, ids, []table.Alignment{table.AlignLeft, table.AlignRight, table.AlignLeft, table.AlignLeft})
}

func sessionStatus(entry SessionEntry) string {
	if !entry.Attached {
		return ""
	}
	status := "attached"
	if count := len(entry.Clients); count > 1 {
		status = fmt.Sprintf("attached (%d)", count)
	}
	return status
}
