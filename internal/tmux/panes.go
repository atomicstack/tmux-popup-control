package tmux

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	gotmux "github.com/atomicstack/gotmuxcc/gotmuxcc"
)

func RenamePane(socketPath, target, newTitle string) error {
	trimmedTarget := strings.TrimSpace(target)
	if trimmedTarget == "" {
		return fmt.Errorf("pane target required")
	}
	trimmedTitle := strings.TrimSpace(newTitle)
	if trimmedTitle == "" {
		return fmt.Errorf("pane title required")
	}
	client, err := newTmux(socketPath)
	if err != nil {
		return err
	}

	return client.RenamePane(trimmedTarget, trimmedTitle)
}

func KillPanes(socketPath string, targets []string) error {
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
		if _, err := client.Command("kill-pane", "-t", t); err != nil {
			return err
		}
	}
	return nil
}

func SwapPanes(socketPath, first, second string) error {
	if strings.TrimSpace(first) == "" || strings.TrimSpace(second) == "" {
		return fmt.Errorf("pane ids required")
	}
	client, err := newTmux(socketPath)
	if err != nil {
		return err
	}

	return client.SwapPanes(first, second)
}

func MovePane(socketPath, source, target string) error {
	if strings.TrimSpace(source) == "" {
		return fmt.Errorf("pane source required")
	}
	client, err := newTmux(socketPath)
	if err != nil {
		return err
	}

	return client.MovePane(source, target)
}

// JoinPane joins source into target's window as a split (tmux `join-pane`).
// This is the correct command for the pane:join action: tmux's `move-pane`
// (see MovePane) was repurposed in tmux next-3.7 to reposition *floating*
// panes and rejects ordinary panes with "pane is not floating".
func JoinPane(socketPath, source, target string) error {
	if strings.TrimSpace(source) == "" {
		return fmt.Errorf("pane source required")
	}
	if strings.TrimSpace(target) == "" {
		return fmt.Errorf("pane target required")
	}
	client, err := newTmux(socketPath)
	if err != nil {
		return err
	}

	return client.JoinPane(source, target)
}

func BreakPane(socketPath, source, destination string) error {
	if strings.TrimSpace(source) == "" {
		return fmt.Errorf("pane source required")
	}
	client, err := newTmux(socketPath)
	if err != nil {
		return err
	}

	return client.BreakPane(source, destination)
}

// errNoHostPane is returned by operations on the popup's host window when the
// launcher did not record a host pane to target.
var errNoHostPane = errors.New("no host pane to target (TMUX_POPUP_CONTROL_PANE_ID is unset)")

// SelectLayout applies a layout to the window the popup was opened over. It
// targets the host pane: an untargeted select-layout over the control
// connection acts on the control client's own session instead.
func SelectLayout(socketPath, layout string) error {
	if strings.TrimSpace(layout) == "" {
		return fmt.Errorf("layout required")
	}
	host := hostPaneID()
	if host == "" {
		return errNoHostPane
	}
	client, err := newTmux(socketPath)
	if err != nil {
		return err
	}
	_, err = client.Command("select-layout", "-t", host, layout)
	return err
}

// ZoomWindow zooms the host pane (`resize-pane -Z`), restoring a zoom that
// select-layout undid. The host pane was the visible, zoomed pane when the
// popup opened.
func ZoomWindow(socketPath string) error {
	host := hostPaneID()
	if host == "" {
		return errNoHostPane
	}
	client, err := newTmux(socketPath)
	if err != nil {
		return err
	}
	_, err = client.Command("resize-pane", "-Z", "-t", host)
	return err
}

// ResizePane resizes the host pane, the one the popup was launched from. The
// popup is a modal floating pane and tmux resolves an untargeted command to
// it, so without the target resize-pane would resize the popup itself.
func ResizePane(socketPath, direction string, amount int) error {
	if amount <= 0 {
		return fmt.Errorf("amount must be positive")
	}
	flag := ""
	switch direction {
	case "left":
		flag = "-L"
	case "right":
		flag = "-R"
	case "up":
		flag = "-U"
	case "down":
		flag = "-D"
	default:
		return fmt.Errorf("unknown direction %q", direction)
	}
	host := hostPaneID()
	if host == "" {
		return errNoHostPane
	}
	client, err := newTmux(socketPath)
	if err != nil {
		return err
	}

	_, err = client.Command("resize-pane", "-t", host, flag, strconv.Itoa(amount))
	return err
}

// SwitchPane moves the user's client to the pane identified by ref: it
// switches the client to the pane's session, selects the window and then the
// pane. Every target is a tmux id, never a name, because session and window
// names may contain ':' and '.' on tmux next-3.8. When the session id is not
// known the pane id doubles as the switch-client target (tmux resolves a %N
// target to the pane's session).
func SwitchPane(socketPath, clientID string, ref PaneRef) error {
	paneID := strings.TrimSpace(ref.PaneID)
	if paneID == "" {
		return fmt.Errorf("pane id required")
	}
	client, err := newTmux(socketPath)
	if err != nil {
		return err
	}

	sessionTarget := strings.TrimSpace(ref.SessionID)
	if sessionTarget == "" {
		sessionTarget = paneID
	}
	switchOpts := &gotmux.SwitchClientOptions{TargetSession: sessionTarget}
	if id := strings.TrimSpace(clientID); isValidClientName(id) {
		switchOpts.TargetClient = id
	}
	if err := client.SwitchClient(switchOpts); err != nil {
		return err
	}
	if windowID := strings.TrimSpace(ref.WindowID); windowID != "" {
		if err := client.SelectWindow(windowID); err != nil {
			return err
		}
	}
	return client.SelectPane(paneID)
}
