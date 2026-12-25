package menu

import (
	"fmt"
	"slices"
	"testing"
)

func TestLoadKeybindingMenuParsesOutput(t *testing.T) {
	restore := listKeysFn
	t.Cleanup(func() { listKeysFn = restore })

	listKeysFn = func(string) (string, error) {
		return "bind-key -T prefix d detach-client\nbind-key -T prefix c new-window\n", nil
	}

	items, err := loadKeybindingMenu(Context{SocketPath: "/tmp/test.sock"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("expected 2 items, got %d", len(items))
	}
	if items[0].Label != "bind-key -T prefix d detach-client" {
		t.Fatalf("unexpected label: %q", items[0].Label)
	}
}

func TestLoadKeybindingMenuError(t *testing.T) {
	restore := listKeysFn
	t.Cleanup(func() { listKeysFn = restore })

	listKeysFn = func(string) (string, error) {
		return "", fmt.Errorf("connection refused")
	}

	items, err := loadKeybindingMenu(Context{})
	if err == nil {
		t.Fatalf("expected error, got nil")
	}
	if items != nil {
		t.Fatalf("expected nil items, got %v", items)
	}
}

func TestLoadKeybindingMenuEmptyOutput(t *testing.T) {
	restore := listKeysFn
	t.Cleanup(func() { listKeysFn = restore })

	listKeysFn = func(string) (string, error) {
		return "", nil
	}

	items, err := loadKeybindingMenu(Context{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(items) != 0 {
		t.Fatalf("expected 0 items, got %d", len(items))
	}
}

func TestRootItemsIncludesCustomizeMode(t *testing.T) {
	items := RootItems()
	for _, item := range items {
		if item.ID == "customize-mode" && item.Label == "customize-mode" {
			return
		}
	}
	t.Fatal("expected root items to include customize-mode")
}

func TestCustomizeModeActionRunsTmuxCustomizeMode(t *testing.T) {
	// The command goes over the control-mode connection, never a subprocess.
	var got []string
	orig := controlCommandFn
	controlCommandFn = func(socket string, args ...string) (string, error) {
		got = append([]string{socket}, args...)
		return "", nil
	}
	t.Cleanup(func() { controlCommandFn = orig })

	msg := CustomizeModeAction(Context{SocketPath: "/tmp/test.sock", CurrentPaneID: "%7"}, Item{ID: "customize-mode", Label: "customize-mode"})()
	result, ok := msg.(ActionResult)
	if !ok {
		t.Fatalf("expected ActionResult, got %T", msg)
	}
	if result.Err != nil {
		t.Fatalf("unexpected error: %v", result.Err)
	}
	if got := result.Info; got != "Executed customize-mode" {
		t.Fatalf("unexpected info message %q", got)
	}
	if want := []string{"/tmp/test.sock", "customize-mode", "-t", "%7"}; !slices.Equal(got, want) {
		t.Fatalf("control-mode command = %q, want %q", got, want)
	}
}
