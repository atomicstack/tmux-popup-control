package extract

import "strings"

// GrabArea selects which region of pane/window content a grab captures.
type GrabArea int

const (
	// Pane is the originating pane's visible screen.
	Pane GrabArea = iota
	PaneHistory
	// Viewport is the visible screen of every pane the window shows.
	Viewport
	WindowHistory
	// LastOutput is the output of the pane's most recent command, which
	// tmux knows when the shell marks it with OSC 133.
	LastOutput
)

// DefaultGrabArea is the grab area shown when the extract view first opens.
const DefaultGrabArea = Pane

// grabAreaOrder is the cycle order.
var grabAreaOrder = []GrabArea{Pane, PaneHistory, Viewport, WindowHistory, LastOutput}

// GrabAreas returns the grab-area cycle order
// (pane→pane-history→viewport→window-history→last-output).
// Callers get a copy, so mutating the returned slice cannot corrupt the
// package-level cycle order used by Next().
func GrabAreas() []GrabArea { return append([]GrabArea(nil), grabAreaOrder...) }

func (a GrabArea) String() string {
	switch a {
	case Pane:
		return "pane"
	case PaneHistory:
		return "pane-history"
	case Viewport:
		return "viewport"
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
// it. "window" is the old name of the viewport area. An unknown name gives
// the default area and false.
func ParseGrabArea(name string) (GrabArea, bool) {
	name = strings.TrimSpace(name)
	if name == "window" {
		return Viewport, true
	}
	for _, area := range grabAreaOrder {
		if area.String() == name {
			return area, true
		}
	}
	return DefaultGrabArea, false
}
