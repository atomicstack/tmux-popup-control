package form

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/atomicstack/tmux-popup-control/internal/logging/events"
	"github.com/atomicstack/tmux-popup-control/internal/menu"
)

type PaneRenameForm struct {
	input  textinput.Model
	ctx    menu.Context
	target string
	help   string
	title  string
}

func NewPaneRenameForm(prompt menu.PanePrompt) *PaneRenameForm {
	ti := textinput.New()
	styleFormInput(&ti)
	ti.Placeholder = "pane-title"
	ti.CharLimit = 128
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
	return &PaneRenameForm{
		input:  ti,
		ctx:    prompt.Context,
		target: prompt.Target,
		help:   "Press Enter to rename. Esc to cancel.",
		title:  title,
	}
}

func (f *PaneRenameForm) Context() menu.Context { return f.ctx }

func (f *PaneRenameForm) Target() string { return f.target }

func (f *PaneRenameForm) Title() string { return f.title }

func (f *PaneRenameForm) Help() string { return f.help }

func (f *PaneRenameForm) Value() string { return strings.TrimSpace(f.input.Value()) }

func (f *PaneRenameForm) InputView() string { return f.input.View() }

func (f *PaneRenameForm) Cursor() *tea.Cursor { return f.input.Cursor() }

func (f *PaneRenameForm) FocusCmd() tea.Cmd { return f.input.Focus() }

func (f *PaneRenameForm) ActionID() string { return "pane:rename" }

func (f *PaneRenameForm) PendingLabel() string {
	name := f.Value()
	if name == "" {
		return f.ActionID()
	}
	return fmt.Sprintf("%s → %s", f.target, name)
}

func (f *PaneRenameForm) Update(msg tea.Msg) (tea.Cmd, bool, bool) {
	if m, ok := msg.(tea.KeyPressMsg); ok {
		switch m.String() {
		case "ctrl+u":
			if f.input.Value() != "" {
				f.input.SetValue("")
				f.input.CursorStart()
			}
			return nil, false, false
		case "esc":
			events.Pane.CancelRename(f.target, events.PaneReasonEscape)
			return nil, false, true
		case "enter":
			title := f.Value()
			if title == "" {
				events.Pane.CancelRename(f.target, events.PaneReasonEmpty)
				return nil, false, true
			}
			if strings.ContainsAny(title, "\n\r\t") {
				return nil, false, false
			}
			events.Pane.SubmitRename(f.target, title)
			return menu.PaneRenameCommand(menu.RenameRequest{
				Context: f.ctx,
				Target:  f.target,
				Value:   title,
			}), true, false
		}
	}
	updated, cmd := f.input.Update(msg)
	f.input = updated
	return cmd, false, false
}

func (f *PaneRenameForm) SyncContext(ctx menu.Context) {
	f.ctx = ctx
}

// PaneCaptureForm handles the capture-to-file form UI.
type PaneCaptureForm struct {
	input      textinput.Model
	ctx        menu.Context
	escSeqs    bool
	preview    string
	previewErr string
	seq        int
}

// NewPaneCaptureForm creates a PaneCaptureForm from a menu.PaneCapturePrompt.
func NewPaneCaptureForm(prompt menu.PaneCapturePrompt) *PaneCaptureForm {
	ti := textinput.New()
	styleFormInput(&ti)
	ti.Placeholder = "file path"
	ti.CharLimit = 256
	ti.SetWidth(60)
	if prompt.Template != "" {
		ti.SetValue(prompt.Template)
		ti.CursorEnd()
	}
	ti.Focus()
	return &PaneCaptureForm{
		input: ti,
		ctx:   prompt.Context,
	}
}

func (f *PaneCaptureForm) Context() menu.Context { return f.ctx }

func (f *PaneCaptureForm) Value() string { return f.input.Value() }

func (f *PaneCaptureForm) InputView() string { return f.input.View() }

func (f *PaneCaptureForm) Cursor() *tea.Cursor { return f.input.Cursor() }

func (f *PaneCaptureForm) EscSeqs() bool { return f.escSeqs }

func (f *PaneCaptureForm) Preview() string { return f.preview }

func (f *PaneCaptureForm) PreviewErr() string { return f.previewErr }

func (f *PaneCaptureForm) Seq() int { return f.seq }

func (f *PaneCaptureForm) FocusCmd() tea.Cmd { return f.input.Focus() }

func (f *PaneCaptureForm) ActionID() string { return "pane:capture" }

func (f *PaneCaptureForm) Title() string {
	return "capture to file"
}

func (f *PaneCaptureForm) Help() string {
	return "tab: toggle escape sequences · enter: save · esc: cancel"
}

func (f *PaneCaptureForm) PendingLabel() string {
	v := f.Value()
	if v == "" {
		return f.ActionID()
	}
	return v
}

func (f *PaneCaptureForm) SetPreview(path, errMsg string) {
	f.preview = path
	f.previewErr = errMsg
}

func (f *PaneCaptureForm) SyncContext(ctx menu.Context) {
	f.ctx = ctx
}

func (f *PaneCaptureForm) CheckboxView() string {
	if f.escSeqs {
		return "■ capture escape sequences"
	}
	return "□ capture escape sequences"
}

// Update processes a key message and returns (cmd, done, cancel).
func (f *PaneCaptureForm) Update(msg tea.Msg) (tea.Cmd, bool, bool) {
	if m, ok := msg.(tea.KeyPressMsg); ok {
		switch m.String() {
		case "tab":
			f.escSeqs = !f.escSeqs
			return nil, false, false
		case "ctrl+u":
			if f.input.Value() != "" {
				f.input.SetValue("")
				f.input.CursorStart()
				f.seq++
			}
			return nil, false, false
		case "esc":
			events.Pane.CaptureCancel(events.PaneReasonEscape)
			return nil, false, true
		case "enter":
			v := f.Value()
			if v == "" {
				events.Pane.CaptureCancel(events.PaneReasonEmpty)
				return nil, false, true
			}
			events.Pane.CaptureSubmit(v)
			return nil, true, false
		}
	}
	prevVal := f.input.Value()
	updated, cmd := f.input.Update(msg)
	f.input = updated
	if f.input.Value() != prevVal {
		f.seq++
	}
	return cmd, false, false
}

// ExpandPreviewCmd returns a tea.Cmd that expands the current template and
// sends back a menu.PaneCapturePreviewMsg.
func (f *PaneCaptureForm) ExpandPreviewCmd() tea.Cmd {
	return menu.PaneCapturePreviewCommand(f.ctx, f.Value(), f.seq)
}
