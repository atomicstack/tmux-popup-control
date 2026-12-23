package menu

import (
	"fmt"
	"slices"
	"strings"

	"charm.land/bubbles/v2/textinput"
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

type SessionForm struct {
	input      textinput.Model
	existing   map[string]struct{}
	ctx        Context
	err        string
	errWarning bool // true when err is a hint (e.g. empty field), not a hard error
	dirty      bool // true after the user's first interaction
	mode       sessionFormMode
	target     string
	action     string
	title      string
	help       string
}

type sessionFormMode int

const (
	sessionFormModeCreate sessionFormMode = iota
	sessionFormModeRename
)

func NewSessionForm(prompt SessionPrompt) *SessionForm {
	ti := textinput.New()
	styleFormInput(&ti)
	ti.Placeholder = "session-name"
	ti.CharLimit = 64
	ti.SetWidth(40)
	ti.Focus()
	if prompt.Initial != "" {
		ti.SetValue(prompt.Initial)
	}
	mode := sessionFormModeCreate
	title := "new"
	help := "Press Enter to create. Esc to cancel."
	target := strings.TrimSpace(prompt.Target)
	if prompt.Action == "session:rename" {
		mode = sessionFormModeRename
		if target != "" {
			title = fmt.Sprintf("rename %s", target)
		} else {
			title = "rename"
		}
		help = "Press Enter to rename. Esc to cancel."
	}
	form := &SessionForm{
		input:    ti,
		existing: map[string]struct{}{},
		ctx:      prompt.Context,
		mode:     mode,
		target:   target,
		action:   prompt.Action,
		title:    title,
		help:     help,
		dirty:    prompt.Initial != "",
	}
	form.SetSessions(prompt.Context.Sessions)
	return form
}

func (f *SessionForm) Context() Context     { return f.ctx }
func (f *SessionForm) Value() string        { return strings.TrimSpace(f.input.Value()) }
func (f *SessionForm) InputView() string    { return f.input.View() }
func (f *SessionForm) Cursor() *tea.Cursor  { return f.input.Cursor() }
func (f *SessionForm) Error() string        { return f.err }
func (f *SessionForm) ErrorIsWarning() bool { return f.errWarning }
func (f *SessionForm) Action() string       { return f.action }
func (f *SessionForm) Target() string       { return f.target }
func (f *SessionForm) Title() string        { return f.title }
func (f *SessionForm) Help() string         { return f.help }
func (f *SessionForm) IsRename() bool       { return f.mode == sessionFormModeRename }
func (f *SessionForm) FocusCmd() tea.Cmd    { return f.input.Focus() }

func (f *SessionForm) ActionID() string {
	if f.action != "" {
		return f.action
	}
	return "session:new"
}

func (f *SessionForm) PendingLabel() string {
	name := f.Value()
	if name == "" {
		return f.ActionID()
	}
	if f.ActionID() == "session:rename" && f.target != "" {
		return fmt.Sprintf("%s → %s", f.target, name)
	}
	return name
}

func (f *SessionForm) Request() SessionRequest {
	return SessionRequest{
		Context: f.ctx,
		Action:  f.ActionID(),
		Target:  f.target,
		Value:   f.Value(),
	}
}

func (f *SessionForm) Update(msg tea.Msg) (tea.Cmd, bool, bool) {
	switch m := msg.(type) {
	case tea.KeyPressMsg:
		switch m.String() {
		case "ctrl+u":
			if f.input.Value() != "" {
				f.dirty = true
				f.input.SetValue("")
				f.input.CursorStart()
				f.err = f.validate()
			}
			return nil, false, false
		case "esc":
			if f.mode == sessionFormModeRename {
				events.Session.CancelRename(f.target, events.SessionReasonEscape)
			} else {
				events.Session.CancelNew(events.SessionReasonEscape)
			}
			return nil, false, true
		case "enter":
			f.dirty = true
			value := f.Value()
			switch f.mode {
			case sessionFormModeCreate:
				if err, _ := f.validateName(value); err != "" {
					f.err = f.validate()
					return nil, false, false
				}
				f.err = ""
				events.Session.SubmitNew(value)
				return SessionCreateCommand(f.Request()), true, false
			case sessionFormModeRename:
				if value == "" {
					events.Session.CancelRename(f.target, events.SessionReasonEmpty)
					return nil, false, true
				}
				if err, _ := f.validateName(value); err != "" {
					f.err = f.validate()
					return nil, false, false
				}
				f.err = ""
				events.Session.SubmitRename(f.target, value)
				return SessionRenameCommand(f.Request()), true, false
			}
		}
	}

	updated, cmd := f.input.Update(msg)
	if f.input.Value() != updated.Value() {
		f.dirty = true
	}
	f.input = updated
	f.err = f.validate()
	return cmd, false, false
}

func (f *SessionForm) SetSessions(entries []SessionEntry) {
	f.existing = make(map[string]struct{}, len(entries))
	targetLower := strings.ToLower(strings.TrimSpace(f.target))
	for _, entry := range entries {
		trim := strings.ToLower(strings.TrimSpace(entry.Name))
		if trim == "" {
			continue
		}
		if f.mode == sessionFormModeRename && trim == targetLower {
			continue
		}
		f.existing[trim] = struct{}{}
	}
	if f.dirty {
		f.err = f.validate()
	}
}

func (f *SessionForm) validate() string {
	msg, warning := f.validateName(f.Value())
	f.errWarning = warning
	return msg
}

func (f *SessionForm) validateName(name string) (string, bool) {
	trimmed := strings.TrimSpace(name)
	lower := strings.ToLower(trimmed)
	// Reject control characters and colons that break tmux target parsing.
	if strings.ContainsAny(trimmed, "\n\r\t:") {
		return "name must not contain control characters or colons", false
	}
	switch f.mode {
	case sessionFormModeRename:
		if trimmed == "" {
			return "", false
		}
		if _, exists := f.existing[lower]; exists {
			return "Session already exists", false
		}
		return "", false
	default:
		if trimmed == "" {
			if !f.dirty {
				return "", false
			}
			return "Session name required", true
		}
		if _, exists := f.existing[lower]; exists {
			return "Session already exists", false
		}
		return "", false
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

func sessionDisplayLabel(entry SessionEntry) string {
	label := strings.TrimSpace(entry.Label)
	if label == "" {
		label = entry.Name
	}
	if entry.Current {
		if !strings.HasPrefix(label, "[ current ]") {
			label = "[ current ] " + label
		}
	}
	return label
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
