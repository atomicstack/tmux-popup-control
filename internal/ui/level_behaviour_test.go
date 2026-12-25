package ui

import (
	"testing"

	"github.com/atomicstack/tmux-popup-control/internal/menu"
)

// A behaviour keyed by an id no level ever has would silently never run.
func TestLevelBehavioursNameRealLevels(t *testing.T) {
	reg := menu.BuildRegistry()
	generated := map[string]bool{windowSwap.levelID: true, paneSwap.levelID: true}
	for id := range levelBehaviours {
		if _, ok := reg.Find(id); !ok && !generated[id] {
			t.Errorf("behaviour for %q, which is neither a menu node nor a generated level", id)
		}
	}
}

func TestBehaviourOfPlainLevelIsZero(t *testing.T) {
	if b := behaviourOf(nil); b.preview != previewKindNone || b.build != nil || b.leave != nil || b.key != nil || b.enter != nil || b.enterItem != nil || b.wrapAction != nil {
		t.Error("a nil level should have no behaviour")
	}
	if got := previewKindForLevel("window:kill"); got != previewKindNone {
		t.Errorf("window:kill preview kind = %v, want none", got)
	}
	if got := previewKindForLevel("window:layout"); got != previewKindLayout {
		t.Errorf("window:layout preview kind = %v, want layout", got)
	}
}

func TestBeginPendingClearsStaleMessages(t *testing.T) {
	m := NewModel(ModelConfig{})
	m.errMsg = "old failure"
	m.beginPending("window:kill", "two windows")
	if !m.loading || m.pendingID != "window:kill" || m.pendingLabel != "two windows" || m.errMsg != "" {
		t.Errorf("pending state = loading %v id %q label %q err %q", m.loading, m.pendingID, m.pendingLabel, m.errMsg)
	}
}
