package tmux

import (
	"fmt"
	"slices"
	"strings"

	gotmux "github.com/atomicstack/gotmuxcc/gotmuxcc"
)

func SwitchClient(socketPath, clientID, target string) error {
	client, err := newTmux(socketPath)
	if err != nil {
		return err
	}

	opts := &gotmux.SwitchClientOptions{TargetSession: target}
	if id := strings.TrimSpace(clientID); isValidClientName(id) {
		opts.TargetClient = id
	}
	return client.SwitchClient(opts)
}

func SelectWindow(socketPath, target string) error {
	client, err := newTmux(socketPath)
	if err != nil {
		return err
	}

	return client.SelectWindow(target)
}

func KillWindow(socketPath, target string) error {
	client, err := newTmux(socketPath)
	if err != nil {
		return err
	}

	_, err = client.Command("kill-window", "-t", strings.TrimSpace(target))
	return err
}

func UnlinkWindows(socketPath string, targets []string) error {
	if len(targets) == 0 {
		return nil
	}
	client, err := newTmux(socketPath)
	if err != nil {
		return err
	}

	for _, target := range targets {
		t := strings.TrimSpace(target)
		if t == "" {
			continue
		}
		if err := client.UnlinkWindow(t); err != nil {
			return err
		}
	}
	return nil
}

func RenameWindow(socketPath, target, newName string) error {
	client, err := newTmux(socketPath)
	if err != nil {
		return err
	}

	window, err := findWindow(client, target)
	if err != nil {
		return err
	}
	if window == nil {
		// Fall back to renaming by target string via control-mode.
		_, err = client.Command("rename-window", "-t", target, literalName(newName))
		return err
	}
	return window.Rename(newName)
}

func LinkWindow(socketPath, source, targetSession string) error {
	client, err := newTmux(socketPath)
	if err != nil {
		return err
	}

	if err := client.LinkWindow(source, targetSession); err != nil {
		return fmt.Errorf("failed to link window %s to %s: %w", source, targetSession, err)
	}
	return nil
}

func MoveWindow(socketPath, source, targetSession string) error {
	client, err := newTmux(socketPath)
	if err != nil {
		return err
	}

	if err := client.MoveWindowToSession(source, targetSession); err != nil {
		return fmt.Errorf("failed to move window %s to %s: %w", source, targetSession, err)
	}
	return nil
}

// WindowPlacement selects how MoveWindowTo interprets its target.
type WindowPlacement int

const (
	// PlaceAt moves the window to the exact "session:index" target.
	PlaceAt WindowPlacement = iota
	// PlaceAfter inserts the window after the target window (-a).
	PlaceAfter
	// PlaceBefore inserts the window before the target window (-b).
	PlaceBefore
)

// MoveWindowTo runs move-window for source. With PlaceAfter/PlaceBefore,
// tmux shuffles later windows up to make room next to the target window.
func MoveWindowTo(socketPath, source, target string, placement WindowPlacement) error {
	client, err := newTmux(socketPath)
	if err != nil {
		return err
	}
	args := []string{"move-window"}
	switch placement {
	case PlaceAfter:
		args = append(args, "-a")
	case PlaceBefore:
		args = append(args, "-b")
	}
	args = append(args, "-s", source, "-t", target)
	if _, err := client.Command(args...); err != nil {
		return fmt.Errorf("failed to move window %s to %s: %w", source, target, err)
	}
	return nil
}

func SwapWindows(socketPath, first, second string) error {
	client, err := newTmux(socketPath)
	if err != nil {
		return err
	}

	if err := client.SwapWindows(first, second); err != nil {
		return fmt.Errorf("failed to swap windows %s and %s: %w", first, second, err)
	}
	return nil
}

func KillWindows(socketPath string, targets []string) error {
	if len(targets) == 0 {
		return nil
	}
	client, err := newTmux(socketPath)
	if err != nil {
		return err
	}

	for _, target := range targets {
		target = strings.TrimSpace(target)
		if target == "" {
			continue
		}
		if _, err := client.Command("kill-window", "-t", target); err != nil {
			return err
		}
	}
	return nil
}

func findWindow(client tmuxClient, target string) (windowHandle, error) {
	windows, err := client.ListAllWindows()
	if err != nil {
		return nil, err
	}
	for _, w := range windows {
		session := firstSession(w)
		if session == "" {
			session = strings.TrimSpace(w.Session)
		}
		candidates := []string{w.Id}
		if session != "" {
			candidates = append(candidates, fmt.Sprintf("%s:%d", session, w.Index))
		}
		if slices.Contains(candidates, target) {
			return newWindowHandle(w), nil
		}
	}
	return nil, nil
}

func firstSession(w *gotmux.Window) string {
	if len(w.ActiveSessionsList) > 0 {
		return w.ActiveSessionsList[0]
	}
	if len(w.LinkedSessionsList) > 0 {
		return w.LinkedSessionsList[0]
	}
	return ""
}
