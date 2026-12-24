package menu

import (
	"slices"
	"testing"
)

func TestBuildFlatMenuListsEveryActionUnderItsCategory(t *testing.T) {
	prev := listKeysFn
	listKeysFn = func(string) (string, error) {
		t.Error("the flat menu must not run the keybinding loader")
		return "", nil
	}
	t.Cleanup(func() { listKeysFn = prev })

	reg := BuildRegistry()
	flat, err := BuildFlatMenu(reg, Context{})
	if err != nil {
		t.Fatal(err)
	}

	labels := make([]string, 0, len(flat.Items))
	for _, item := range flat.Items {
		labels = append(labels, item.Label)
		if _, ok := flat.Node.Children[item.ID]; !ok {
			t.Errorf("flat entry %q (%s) has no node to open", item.Label, item.ID)
		}
	}
	// Entries with no fixed sub-actions stay single; categories are replaced
	// by their actions, in root order.
	if want := []string{"extract", "customize-mode", "keybinding", "command", "pane-rename"}; !slices.Equal(labels[:5], want) {
		t.Errorf("first entries = %v, want %v", labels[:5], want)
	}
	for _, category := range []string{"pane", "window", "plugins", "resurrect", "session"} {
		if slices.Contains(labels, category) {
			t.Errorf("category %q is listed as an entry of its own", category)
		}
	}
	for _, want := range []string{"window-layout", "window-push-to-session", "session-tree", "resurrect-restore-from", "plugins-install"} {
		if !slices.Contains(labels, want) {
			t.Errorf("no %q entry in %v", want, labels)
		}
	}

	idx := slices.IndexFunc(flat.Items, func(i Item) bool { return i.Label == "window-layout" })
	if idx < 0 {
		t.Fatal("no window-layout entry")
	}
	item := flat.Items[idx]
	if item.ID != "window:layout" {
		t.Errorf("window-layout id = %q, want window:layout", item.ID)
	}
	if node, _ := reg.Find("window:layout"); flat.Node.Children[item.ID] != node {
		t.Error("window-layout does not open the registry's window:layout node")
	}
	if orig, ok := flat.Original(item.ID); !ok || orig.ID != "layout" || orig.Label != "layout" {
		t.Errorf("Original(window:layout) = %+v, %v, want the nested item layout", orig, ok)
	}
	if _, ok := flat.Original("extract"); ok {
		t.Error("extract is a root entry and has no nested original")
	}
}

// Every level listing windows of other sessions must rebuild when windows
// change; window:link used to keep the list it was opened with.
func TestWindowLinkIsALiveLevel(t *testing.T) {
	if _, ok := LiveLevelItems("window:link"); !ok {
		t.Fatal("window:link is not in the live level table")
	}
}
