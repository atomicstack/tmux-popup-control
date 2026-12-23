package tmux

import (
	"slices"
	"testing"
)

func TestLiteralNameEscapesFormats(t *testing.T) {
	for in, want := range map[string]string{
		"plain":          "plain",
		"w #S":           "w ##S",
		"#{pane_id} c#":  "##{pane_id} c##",
		"already ## two": "already #### two",
	} {
		if got := literalName(in); got != want {
			t.Errorf("literalName(%q) = %q, want %q", in, got, want)
		}
	}
}

// When the window is not in the cached session list RenameWindow falls back
// to a raw rename-window, which expands formats in the new name.
func TestRenameWindowFallbackSendsLiteralName(t *testing.T) {
	fake := &fakeClient{}
	withStubTmux(t, func(string) (tmuxClient, error) { return fake, nil })

	if err := RenameWindow("", "@99", "notes #S"); err != nil {
		t.Fatalf("RenameWindow: %v", err)
	}
	want := []string{"rename-window", "-t", "@99", "notes ##S"}
	if !slices.ContainsFunc(fake.commandCalls, func(call []string) bool { return slices.Equal(call, want) }) {
		t.Fatalf("commands = %v, want one equal to %v", fake.commandCalls, want)
	}
}
