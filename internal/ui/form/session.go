package form

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/atomicstack/tmux-popup-control/internal/logging/events"
	"github.com/atomicstack/tmux-popup-control/internal/menu"
)

type SessionForm struct {
	input      textinput.Model
	existing   map[string]struct{}
	ctx        menu.Context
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

func NewSessionForm(prompt menu.SessionPrompt) *SessionForm {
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

func (f *SessionForm) Context() menu.Context { return f.ctx }

func (f *SessionForm) Value() string { return strings.TrimSpace(f.input.Value()) }

func (f *SessionForm) InputView() string { return f.input.View() }

func (f *SessionForm) Cursor() *tea.Cursor { return f.input.Cursor() }

func (f *SessionForm) Error() string { return f.err }

func (f *SessionForm) ErrorIsWarning() bool { return f.errWarning }

func (f *SessionForm) Action() string { return f.action }

func (f *SessionForm) Target() string { return f.target }

func (f *SessionForm) Title() string { return f.title }

func (f *SessionForm) Help() string { return f.help }

func (f *SessionForm) IsRename() bool { return f.mode == sessionFormModeRename }

func (f *SessionForm) FocusCmd() tea.Cmd { return f.input.Focus() }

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

func (f *SessionForm) Request() menu.SessionRequest {
	return menu.SessionRequest{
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
				return menu.SessionCreateCommand(f.Request()), true, false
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
				return menu.SessionRenameCommand(f.Request()), true, false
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

func (f *SessionForm) SetSessions(entries []menu.SessionEntry) {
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
