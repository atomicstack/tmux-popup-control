package form

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/atomicstack/tmux-popup-control/internal/menu"
)

func TestPaneRenameFormEnterReturnsCommand(t *testing.T) {
	form := NewPaneRenameForm(menu.PanePrompt{
		Context: menu.Context{
			SocketPath: "sock",
			Panes: []menu.PaneEntry{
				{ID: "s:1.0", PaneID: "%1", Label: "pane-label"},
			},
		},
		Target:  "s:1.0",
		Initial: "old-title",
	})
	cmd, done, cancel := form.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cancel {
		t.Fatal("enter should not cancel")
	}
	if !done {
		t.Fatal("enter should submit")
	}
	if cmd == nil {
		t.Fatal("expected submit command from pane rename form")
	}
}

func TestPaneCaptureFormToggleEscSeqs(t *testing.T) {
	form := NewPaneCaptureForm(menu.PaneCapturePrompt{
		Context:  menu.Context{CurrentPaneID: "%1"},
		Template: "test.log",
	})
	if form.EscSeqs() {
		t.Fatal("escSeqs should default to false")
	}
	form.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	if !form.EscSeqs() {
		t.Fatal("escSeqs should be true after tab")
	}
	form.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	if form.EscSeqs() {
		t.Fatal("escSeqs should be false after second tab")
	}
}

func TestPaneCaptureFormEscCancels(t *testing.T) {
	form := NewPaneCaptureForm(menu.PaneCapturePrompt{
		Context:  menu.Context{CurrentPaneID: "%1"},
		Template: "test.log",
	})
	_, done, cancel := form.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if !cancel {
		t.Fatal("esc should cancel")
	}
	if done {
		t.Fatal("esc should not signal done")
	}
}

func TestPaneCaptureFormEnterSubmits(t *testing.T) {
	form := NewPaneCaptureForm(menu.PaneCapturePrompt{
		Context:  menu.Context{CurrentPaneID: "%1"},
		Template: "test.log",
	})
	_, done, cancel := form.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if !done {
		t.Fatal("enter should signal done")
	}
	if cancel {
		t.Fatal("enter should not cancel")
	}
	if form.Value() != "test.log" {
		t.Errorf("Value() = %q, want %q", form.Value(), "test.log")
	}
}

func TestPaneCaptureFormCtrlUClears(t *testing.T) {
	form := NewPaneCaptureForm(menu.PaneCapturePrompt{
		Context:  menu.Context{CurrentPaneID: "%1"},
		Template: "test.log",
	})
	form.Update(tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	if form.Value() != "" {
		t.Errorf("Value() = %q after ctrl+u, want empty", form.Value())
	}
}

func TestPaneCaptureFormSeqIncrementsOnInput(t *testing.T) {
	form := NewPaneCaptureForm(menu.PaneCapturePrompt{
		Context:  menu.Context{CurrentPaneID: "%1"},
		Template: "test.log",
	})
	seq0 := form.Seq()
	form.Update(tea.KeyPressMsg{Code: 'a', Text: "a"})
	if form.Seq() <= seq0 {
		t.Error("seq should increment on input change")
	}
}

func TestSessionRenameFormEnterReturnsCommand(t *testing.T) {
	form := NewSessionForm(menu.SessionPrompt{
		Context: menu.Context{SocketPath: "sock"},
		Action:  "session:rename",
		Target:  "main",
		Initial: "main",
	})
	form.input.SetValue("renamed")

	cmd, done, cancel := form.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cancel {
		t.Fatal("enter should not cancel")
	}
	if !done {
		t.Fatal("enter should submit")
	}
	if cmd == nil {
		t.Fatal("expected submit command from session rename form")
	}
}

func TestWindowRenameFormEnterReturnsCommand(t *testing.T) {
	form := NewWindowRenameForm(menu.WindowPrompt{
		Context: menu.Context{SocketPath: "sock"},
		Target:  "s1:1",
		Initial: "main",
	})
	cmd, done, cancel := form.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cancel {
		t.Fatal("enter should not cancel")
	}
	if !done {
		t.Fatal("enter should submit")
	}
	if cmd == nil {
		t.Fatal("expected submit command from window rename form")
	}
}
