package menu

import (
	"errors"
	"strings"

	"github.com/atomicstack/tmux-popup-control/internal/extract"
	"github.com/atomicstack/tmux-popup-control/internal/tmux"
)

// extractCaptureFn is swappable in tests.
var extractCaptureFn = tmux.CaptureVisible

// extractScrollbackFn is swappable in tests.
var extractScrollbackFn = tmux.CaptureScrollback

// extractFlaggedFn is swappable in tests.
var extractFlaggedFn = tmux.CaptureFlaggedScrollback

// errNoCommandOutput is what the last-output grab area reports for a pane
// whose shell does not mark its commands.
var errNoCommandOutput = errors.New("no command output found: this pane's shell does not mark its commands (OSC 133)")

// extractWindowPanesFn is swappable in tests.
var extractWindowPanesFn = tmux.WindowPaneIDs

// extractVisiblePanesFn is swappable in tests.
var extractVisiblePanesFn = tmux.VisiblePaneIDs

// captureForArea captures pane/window text for ctx.ExtractGrabArea:
//   - Pane: the originating pane's visible screen.
//   - Viewport: the visible screen of every pane the originating window
//     shows, joined in pane-index order.
//   - PaneHistory: the originating pane's full scrollback.
//   - WindowHistory: the full scrollback of every pane in the originating
//     window, joined in pane-index order.
//   - LastOutput: the output of the originating pane's most recent command
//     that printed anything, as marked by the shell with OSC 133.
func captureForArea(ctx Context) (string, error) {
	target := tmux.OriginPaneID()
	switch ctx.ExtractGrabArea {
	case extract.LastOutput:
		flagged, err := extractFlaggedFn(ctx.SocketPath, target)
		if err != nil {
			return "", err
		}
		output, ok := extract.LastCommandOutput(flagged)
		if !ok {
			return "", errNoCommandOutput
		}
		return output, nil
	case extract.PaneHistory:
		return extractScrollbackFn(ctx.SocketPath, target)
	case extract.Viewport:
		return captureEach(ctx, target, extractVisiblePanesFn, extractCaptureFn)
	case extract.WindowHistory:
		return captureEach(ctx, target, extractWindowPanesFn, extractScrollbackFn)
	default:
		// extract.Pane, and any unrecognized value.
		return extractCaptureFn(ctx.SocketPath, target)
	}
}

// captureEach captures every pane that panes lists for target and joins the
// results in that order.
func captureEach(ctx Context, target string, panes func(string, string) ([]string, error), capture func(string, string) (string, error)) (string, error) {
	ids, err := panes(ctx.SocketPath, target)
	if err != nil {
		return "", err
	}
	parts := make([]string, 0, len(ids))
	for _, id := range ids {
		text, err := capture(ctx.SocketPath, id)
		if err != nil {
			return "", err
		}
		parts = append(parts, text)
	}
	return strings.Join(parts, "\n"), nil
}

// loadExtractMenu captures pane/window text per ctx.ExtractGrabArea and
// returns the extracted tokens for ctx.ExtractCategory as selectable items.
// Each item's ID and Label are the raw token text.
func loadExtractMenu(ctx Context) ([]Item, error) {
	text, err := captureForArea(ctx)
	if err != nil {
		return nil, err
	}
	tokens := extract.Extract(text, ctx.ExtractCategory)
	items := make([]Item, 0, len(tokens))
	for _, tok := range tokens {
		items = append(items, Item{ID: tok.Text, Label: tok.Text})
	}
	return items, nil
}

// SetExtractCaptureForTest swaps extractCaptureFn for the duration of a test
// and returns a func that restores the original. Exported for use by tests in
// other packages (e.g. internal/ui).
func SetExtractCaptureForTest(fn func(string, string) (string, error)) func() {
	orig := extractCaptureFn
	extractCaptureFn = fn
	return func() { extractCaptureFn = orig }
}

// SetExtractFlaggedForTest swaps extractFlaggedFn (the flagged capture behind
// the last-output grab area) for the duration of a test and returns a func
// that restores the original.
func SetExtractFlaggedForTest(fn func(string, string) (string, error)) func() {
	orig := extractFlaggedFn
	extractFlaggedFn = fn
	return func() { extractFlaggedFn = orig }
}
