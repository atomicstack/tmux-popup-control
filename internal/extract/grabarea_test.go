package extract

import "testing"

func TestGrabAreaString(t *testing.T) {
	cases := map[GrabArea]string{
		Pane:          "pane",
		Viewport:      "viewport",
		PaneHistory:   "pane-history",
		WindowHistory: "window-history",
		LastOutput:    "last-output",
	}
	for a, want := range cases {
		if got := a.String(); got != want {
			t.Errorf("GrabArea(%d).String() = %q, want %q", a, got, want)
		}
	}

	// out-of-range value falls back to pane.
	if got := GrabArea(99).String(); got != "pane" {
		t.Errorf("GrabArea(99).String() = %q, want %q", got, "pane")
	}
}

func TestGrabAreaNextWraps(t *testing.T) {
	order := []GrabArea{Pane, PaneHistory, Viewport, WindowHistory, LastOutput, Pane}
	got := Pane
	for i := 1; i < len(order); i++ {
		got = got.Next()
		if got != order[i] {
			t.Fatalf("Next() step %d = %v, want %v", i, got, order[i])
		}
	}
}

func TestDefaultGrabArea(t *testing.T) {
	if DefaultGrabArea != Pane {
		t.Fatalf("DefaultGrabArea = %v, want Pane", DefaultGrabArea)
	}
}

// TestGrabAreasMatchesCycle ensures GrabAreas() is the single source of truth
// for the grab-area cycle order, and that callers cannot mutate package
// state through the returned slice.
func TestGrabAreasMatchesCycle(t *testing.T) {
	want := []GrabArea{Pane, PaneHistory, Viewport, WindowHistory, LastOutput}
	got := GrabAreas()
	if len(got) != len(want) {
		t.Fatalf("GrabAreas() = %v, want %v", got, want)
	}
	for i, a := range want {
		if got[i] != a {
			t.Fatalf("GrabAreas()[%d] = %v, want %v", i, got[i], a)
		}
	}

	// mutating the returned slice must not affect a second call.
	got[0] = WindowHistory
	second := GrabAreas()
	if second[0] != Pane {
		t.Fatalf("GrabAreas() copy semantics broken: mutating first result changed second call: %v", second)
	}
}

func TestParseGrabArea(t *testing.T) {
	for _, area := range GrabAreas() {
		got, ok := ParseGrabArea(" " + area.String() + " ")
		if !ok || got != area {
			t.Errorf("ParseGrabArea(%q) = %v, %v, want %v, true", area.String(), got, ok, area)
		}
	}
	if got, ok := ParseGrabArea("window"); !ok || got != Viewport {
		t.Errorf("ParseGrabArea(window) = %v, %v, want the viewport area, true", got, ok)
	}
	for _, name := range []string{"", "expanded", "Last-Output"} {
		if got, ok := ParseGrabArea(name); ok || got != DefaultGrabArea {
			t.Errorf("ParseGrabArea(%q) = %v, %v, want the default, false", name, got, ok)
		}
	}
}
