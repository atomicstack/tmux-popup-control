package state

import (
	"github.com/atomicstack/tmux-popup-control/internal/backend"
	"github.com/atomicstack/tmux-popup-control/internal/menu"
)

// Stores is the model's copy of tmux state: one store per snapshot kind.
type Stores struct {
	Sessions *SessionStore
	Windows  *WindowStore
	Panes    *PaneStore
}

// NewStores returns empty stores.
func NewStores() Stores {
	return Stores{Sessions: NewSessionStore(), Windows: NewWindowStore(), Panes: NewPaneStore()}
}

// Apply stores the snapshot a backend event carries and reports whether it
// did: an event that reports a failed fetch carries none and changes nothing.
func (s Stores) Apply(evt backend.Event) bool {
	if evt.Err != nil {
		return false
	}
	switch evt.Kind {
	case backend.KindSessions:
		s.Sessions.SetEntries(menu.SessionEntriesFromTmux(evt.Sessions.Sessions))
		s.Sessions.SetCurrent(evt.Sessions.Current)
		s.Sessions.SetIncludeCurrent(evt.Sessions.IncludeCurrent)
	case backend.KindWindows:
		s.Windows.SetEntries(menu.WindowEntriesFromTmux(evt.Windows.Windows))
		s.Windows.SetCurrent(evt.Windows.CurrentID, evt.Windows.CurrentLabel, evt.Windows.CurrentSession)
		s.Windows.SetIncludeCurrent(evt.Windows.IncludeCurrent)
	case backend.KindPanes:
		s.Panes.SetEntries(menu.PaneEntriesFromTmux(evt.Panes.Panes))
		s.Panes.SetCurrent(evt.Panes.CurrentID, evt.Panes.CurrentLabel)
		s.Panes.SetIncludeCurrent(evt.Panes.IncludeCurrent)
	default:
		return false
	}
	return true
}
