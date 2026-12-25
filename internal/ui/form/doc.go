// Package form holds the text-input forms the UI shows for actions that need
// a typed value: renaming a session, window or pane, naming a new session or
// a snapshot, and choosing where a pane capture is written.
package form

import tea "charm.land/bubbletea/v2"

// Form is what every form offers the UI, whatever it asks for.
type Form interface {
	Title() string
	Help() string
	Value() string
	InputView() string
	Cursor() *tea.Cursor
	FocusCmd() tea.Cmd
	// SetCursorColumn moves the text cursor to a clicked screen column.
	SetCursorColumn(col int)
	// Update handles a message and reports whether the form was submitted
	// or cancelled.
	Update(msg tea.Msg) (cmd tea.Cmd, done bool, cancelled bool)
}

var (
	_ Form = (*SessionForm)(nil)
	_ Form = (*WindowRenameForm)(nil)
	_ Form = (*PaneRenameForm)(nil)
	_ Form = (*PaneCaptureForm)(nil)
	_ Form = (*SaveForm)(nil)
)
