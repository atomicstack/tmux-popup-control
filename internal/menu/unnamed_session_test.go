package menu

import (
	"strings"
	"testing"
)

// tmux allows a session with an empty name (new-session -s ”). Such a
// session has no name to use as a menu item id or to show as a label.
func unnamedContext() Context {
	return Context{
		IncludeCurrent: true,
		Sessions: []SessionEntry{
			{Name: "", ID: "$3", Label: UnnamedSessionLabel + ": 1 window", Windows: 1},
			{Name: "work", ID: "$4", Label: "work: 2 windows", Windows: 2},
		},
	}
}

func TestUnnamedSessionItemsUseTmuxIDAndPlaceholder(t *testing.T) {
	ctx := unnamedContext()
	for name, items := range map[string][]Item{
		"switch": SessionSwitchMenuItems(ctx),
		"rename": SessionRenameItems(ctx.Sessions),
		"kill":   SessionEntriesToItems(ctx.Sessions),
	} {
		if len(items) != 2 {
			t.Fatalf("%s: expected 2 items, got %d", name, len(items))
		}
		if items[0].ID != "$3" {
			t.Errorf("%s: unnamed session item id = %q, want its tmux id $3", name, items[0].ID)
		}
		if !strings.Contains(items[0].Label, UnnamedSessionLabel) {
			t.Errorf("%s: unnamed session label = %q, want it to contain %q", name, items[0].Label, UnnamedSessionLabel)
		}
		if items[1].ID != "work" || strings.Contains(items[1].Label, UnnamedSessionLabel) {
			t.Errorf("%s: named session changed: %+v", name, items[1])
		}
	}
}

func TestUnnamedSessionTreeLabel(t *testing.T) {
	ctx := unnamedContext()
	items := NewTreeState(false).BuildTreeItems(TreeItemsInput{Sessions: ctx.Sessions})
	if len(items) != 2 {
		t.Fatalf("expected 2 tree items, got %d", len(items))
	}
	if items[0].Label != UnnamedSessionLabel {
		t.Fatalf("unnamed session tree label = %q, want %q", items[0].Label, UnnamedSessionLabel)
	}
}

func TestUnnamedSessionKillTargetsSessionID(t *testing.T) {
	ctx := unnamedContext()
	item := SessionEntriesToItems(ctx.Sessions)[0]
	var got []string
	defer withStub(&killSessionsFn, func(_ string, targets []string) error { got = targets; return nil })()
	mustResult(t, SessionKillAction(ctx, item)())
	if len(got) != 1 || got[0] != "$3" {
		t.Fatalf("expected kill-session [$3], got %v", got)
	}
}

func TestUnnamedSessionRenameStartsEmpty(t *testing.T) {
	ctx := unnamedContext()
	item := SessionRenameItems(ctx.Sessions)[0]
	msg := SessionRenameAction(ctx, item)()
	prompt, ok := msg.(SessionPrompt)
	if !ok {
		t.Fatalf("expected a SessionPrompt, got %T (%v)", msg, msg)
	}
	if prompt.Target != "$3" || prompt.Initial != "" {
		t.Fatalf("prompt target/initial = %q/%q, want $3 and an empty name", prompt.Target, prompt.Initial)
	}
}
