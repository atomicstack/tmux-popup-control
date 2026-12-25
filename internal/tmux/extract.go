package tmux

import (
	"cmp"
	"os"
	"slices"
	"strconv"
	"strings"

	gotmux "github.com/atomicstack/gotmuxcc/gotmuxcc"
)

// CaptureVisible returns the visible screen of target (no scrollback),
// joining wrapped lines like extrakto's `capture-pane -pJ`. It uses the
// shared control-mode client. Leaving StartLine/EndLine empty restricts the
// capture to the visible screen (no scrollback history).
func CaptureVisible(socketPath, target string) (string, error) {
	client, err := newTmux(socketPath)
	if err != nil {
		return "", err
	}
	return client.CapturePane(target, &gotmux.CaptureOptions{
		PreserveAndJoin: true, // -J: join wrapped lines
	})
}

// CaptureScrollback returns the full scrollback of target (joined wrapped
// lines), starting from the top of history. It uses the shared control-mode
// client.
func CaptureScrollback(socketPath, target string) (string, error) {
	client, err := newTmux(socketPath)
	if err != nil {
		return "", err
	}
	return client.CapturePane(target, &gotmux.CaptureOptions{
		PreserveAndJoin: true, // -J: join wrapped lines
		StartLine:       "-",  // start of history
	})
}

// CaptureFlaggedScrollback returns the full scrollback of target with each
// line's flags in front of it (`capture-pane -F`): "O" on the first line of a
// command's output and "P" on a prompt line when the shell marks them with
// OSC 133, "W" on a line that wraps into the next. Lines are not joined, since
// a joined line would carry the next line's flags in the middle of its text;
// extract.LastCommandOutput does the joining.
func CaptureFlaggedScrollback(socketPath, target string) (string, error) {
	client, err := newTmux(socketPath)
	if err != nil {
		return "", err
	}
	return client.Command("capture-pane", "-p", "-F", "-S", "-", "-t", target)
}

// WindowPaneIDs returns the pane ids of the window containing paneTarget,
// ordered by pane index ascending. The popup's own pane, a floating pane of
// that same window, is left out: its text is this program's interface.
func WindowPaneIDs(socketPath, paneTarget string) ([]string, error) {
	ids, _, err := windowPanes(socketPath, paneTarget)
	return ids, err
}

// VisiblePaneIDs returns the panes of paneTarget's window that are on
// screen, ordered by pane index: all of them (bar the popup's own), or
// paneTarget alone while the window is zoomed.
func VisiblePaneIDs(socketPath, paneTarget string) ([]string, error) {
	ids, zoomed, err := windowPanes(socketPath, paneTarget)
	if err != nil {
		return nil, err
	}
	if zoomed && slices.Contains(ids, paneTarget) {
		return []string{paneTarget}, nil
	}
	return ids, nil
}

// windowPanes lists the panes of paneTarget's window by pane index, without
// the popup's own pane, and reports whether the window is zoomed.
func windowPanes(socketPath, paneTarget string) ([]string, bool, error) {
	client, err := newTmux(socketPath)
	if err != nil {
		return nil, false, err
	}
	lines, err := client.ListPanesFormat(paneTarget, "", "#{pane_index}\t#{pane_id}\t#{window_zoomed_flag}")
	if err != nil {
		return nil, false, err
	}

	own := strings.TrimSpace(os.Getenv("TMUX_PANE"))
	type indexedPane struct {
		index int
		id    string
	}
	panes := make([]indexedPane, 0, len(lines))
	zoomed := false
	for _, line := range lines {
		fields := strings.Split(strings.TrimSpace(line), "\t")
		if len(fields) < 2 || fields[0] == "" || fields[1] == "" {
			continue
		}
		index, err := strconv.Atoi(fields[0])
		if err != nil {
			continue
		}
		if len(fields) > 2 && fields[2] == "1" {
			zoomed = true
		}
		if fields[1] == own && own != paneTarget {
			continue
		}
		panes = append(panes, indexedPane{index: index, id: fields[1]})
	}

	slices.SortStableFunc(panes, func(a, b indexedPane) int { return cmp.Compare(a.index, b.index) })

	ids := make([]string, len(panes))
	for i, p := range panes {
		ids[i] = p.id
	}
	return ids, zoomed, nil
}

// InsertText sets a paste buffer to text and pastes it into target without
// adding a trailing newline (-p writes to the paste buffer used by the next
// paste-buffer call).
func InsertText(socketPath, target, text string) error {
	client, err := newTmux(socketPath)
	if err != nil {
		return err
	}
	if _, err := client.Command("set-buffer", "--", text); err != nil {
		return err
	}
	_, err = client.Command("paste-buffer", "-p", "-t", target)
	return err
}

// CopyText stores text in a tmux paste buffer only; the system clipboard is
// handled separately by the caller (see internal/clipboard), not here.
func CopyText(socketPath, text string) error {
	client, err := newTmux(socketPath)
	if err != nil {
		return err
	}
	_, err = client.Command("set-buffer", "--", text)
	return err
}
