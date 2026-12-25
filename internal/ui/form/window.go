package form

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/atomicstack/tmux-popup-control/internal/logging/events"
	"github.com/atomicstack/tmux-popup-control/internal/menu"
)

type WindowRenameForm struct {
	input  textinput.Model
	ctx    menu.Context
	target string
	help   string
	title  string
}

func NewWindowRenameForm(prompt menu.WindowPrompt) *WindowRenameForm {
	ti := textinput.New()
	styleFormInput(&ti)
	ti.Placeholder = "window-name"
	ti.CharLimit = 64
	ti.SetWidth(40)
	if prompt.Initial != "" {
		ti.SetValue(prompt.Initial)
		ti.CursorEnd()
	}
	ti.Focus()
	title := fmt.Sprintf("Rename %s", prompt.Target)
	if prompt.Initial != "" {
		title = fmt.Sprintf("Rename %s", prompt.Initial)
	}
	form := &WindowRenameForm{
		input:  ti,
		ctx:    prompt.Context,
		target: prompt.Target,
		help:   "Press Enter to rename. Esc to cancel.",
		title:  title,
	}
	return form
}

func (f *WindowRenameForm) Context() menu.Context { return f.ctx }

func (f *WindowRenameForm) Target() string { return f.target }

func (f *WindowRenameForm) Title() string { return f.title }

func (f *WindowRenameForm) Help() string { return f.help }

func (f *WindowRenameForm) Value() string { return strings.TrimSpace(f.input.Value()) }

func (f *WindowRenameForm) InputView() string { return f.input.View() }

func (f *WindowRenameForm) Cursor() *tea.Cursor { return f.input.Cursor() }

func (f *WindowRenameForm) FocusCmd() tea.Cmd { return f.input.Focus() }

func (f *WindowRenameForm) ActionID() string { return "window:rename" }

func (f *WindowRenameForm) PendingLabel() string {
	name := f.Value()
	if name == "" {
		return f.ActionID()
	}
	return fmt.Sprintf("%s → %s", f.target, name)
}

func (f *WindowRenameForm) Update(msg tea.Msg) (tea.Cmd, bool, bool) {
	switch m := msg.(type) {
	case tea.KeyPressMsg:
		switch m.String() {
		case "ctrl+u":
			if f.input.Value() != "" {
				f.input.SetValue("")
				f.input.CursorStart()
			}
			return nil, false, false
		case "esc":
			events.Window.CancelRename(f.target, events.ReasonEscape)
			return nil, false, true
		case "enter":
			name := f.Value()
			if name == "" {
				events.Window.CancelRename(f.target, events.ReasonEmpty)
				return nil, false, true
			}
			if strings.ContainsAny(name, "\n\r\t") {
				return nil, false, false
			}
			events.Window.SubmitRename(f.target, name)
			return menu.WindowRenameCommand(menu.RenameRequest{
				Context: f.ctx,
				Target:  f.target,
				Value:   name,
			}), true, false
		}
	}
	updated, cmd := f.input.Update(msg)
	f.input = updated
	return cmd, false, false
}
