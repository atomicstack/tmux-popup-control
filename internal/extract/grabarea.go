package extract

import "strings"

// GrabArea selects which region of pane/window content a grab captures.
type GrabArea int

const (
	// Pane is the originating pane's visible screen.
	Pane GrabArea = iota
	PaneHistory
	// Window is the visible screen of every pane the window shows.
	Window
	WindowHistory
	// LastOutput is the output of the pane's most recent command, which
	// tmux knows when the shell marks it with OSC 133.
	LastOutput
)

// DefaultGrabArea is the grab area shown when the extract view first opens.
const DefaultGrabArea = Pane

// grabAreaOrder is the cycle order.
var grabAreaOrder = []GrabArea{Pane, PaneHistory, Window, WindowHistory, LastOutput}

// GrabAreas returns the grab-area cycle order
// (pane→pane-history→window→window-history→last-output).
// Callers get a copy, so mutating the returned slice cannot corrupt the
// package-level cycle order used by Next().
func GrabAreas() []GrabArea { return append([]GrabArea(nil), grabAreaOrder...) }

func (a GrabArea) String() string {
	switch a {
	case Pane:
		return "pane"
	case PaneHistory:
		return "pane-history"
	case Window:
		return "window"
	case WindowHistory:
		return "window-history"
	case LastOutput:
		return "last-output"
	default:
		return "pane"
	}
}

// Next returns the next grab area in cycle order, wrapping after
// LastOutput.
func (a GrabArea) Next() GrabArea {
	for i, o := range grabAreaOrder {
		if o == a {
			return grabAreaOrder[(i+1)%len(grabAreaOrder)]
		}
	}
	return DefaultGrabArea
}

// ParseGrabArea returns the grab area with the given name, as String prints
// it. "viewport" is the old name of the pane area. An unknown name gives
// the default area and false.
func ParseGrabArea(name string) (GrabArea, bool) {
	name = strings.TrimSpace(name)
	if name == "viewport" {
		return Pane, true
	}
	for _, area := range grabAreaOrder {
		if area.String() == name {
			return area, true
		}
	}
	return DefaultGrabArea, false
}
