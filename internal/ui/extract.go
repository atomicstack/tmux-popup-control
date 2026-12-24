package ui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/atomicstack/tmux-popup-control/internal/clipboard"
	"github.com/atomicstack/tmux-popup-control/internal/extract"
	"github.com/atomicstack/tmux-popup-control/internal/logging"
	"github.com/atomicstack/tmux-popup-control/internal/menu"
	"github.com/atomicstack/tmux-popup-control/internal/tmux"
)

// extractLevelID identifies the extract (extrakto-style token picker) level.
const extractLevelID = "extract"

// extractInsertFn and extractCopyFn are injectable seams over the tmux
// package so tests can stub the actual tmux paste-buffer / set-buffer calls.
var (
	extractInsertFn = tmux.InsertText
	extractCopyFn   = tmux.CopyText
	// extractClipboardFn copies to the host's native system clipboard. a
	// failure here is logged but never blocks the copy (the tmux buffer is
	// the source of truth).
	extractClipboardFn = clipboard.Copy
)

// extractDoneMsg carries the result of an extractInsert/extractCopy action.
type extractDoneMsg struct{ err error }

// extractReloadMsg carries the result of an async re-extract triggered by
// ctrl-f cycling the active category. seq ties the reply back to the
// request that triggered it, so a stale reply from an earlier request
// (overtaken by a subsequent ctrl-f) can be detected and dropped.
type extractReloadMsg struct {
	items []menu.Item
	err   error
	seq   int
}

// extractReloadCmd re-captures+extracts the current category asynchronously,
// updating the current level in place (no new stack level, filter query
// preserved). Bumps m.extractSeq and stamps the request with it so
// handleExtractReloadMsg can ignore out-of-order replies from a rapid mode
// change (see internal/ui/preview.go for the same seq pattern).
func (m *Model) extractReloadCmd() tea.Cmd {
	m.extractSeq++
	seq := m.extractSeq
	ctx := m.menuContext() // carries the current ExtractCategory
	loader := m.extractLoader()
	return func() tea.Msg {
		items, err := loader(ctx)
		return extractReloadMsg{items: items, err: err, seq: seq}
	}
}

// extractLoader resolves the registered extract loader from the menu
// registry.
func (m *Model) extractLoader() menu.Loader {
	if node, ok := m.registry.Find(extractLevelID); ok && node.Loader != nil {
		return node.Loader
	}
	return func(menu.Context) ([]menu.Item, error) { return nil, nil }
}

// handleExtractReloadMsg applies the async re-extract result to the current
// level in place, guarding against a stale reload landing after a later
// ctrl-f (or a re-entry into the extract level) has superseded it. Entry into
// the extract level (handleEnterKey / applyRootMenuOverride) bumps
// m.extractSeq, so a reload dispatched during an earlier visit can never
// match m.extractSeq after the user navigates away and back in — even if the
// level ID check below still matches extractLevelID.
func (m *Model) handleExtractReloadMsg(msg tea.Msg) tea.Cmd {
	reload, ok := msg.(extractReloadMsg)
	if !ok {
		return nil
	}
	current := m.currentLevel()
	if current == nil || current.ID != extractLevelID {
		return nil
	}
	if reload.seq != m.extractSeq {
		// Stale reply from an earlier ctrl-f (overtaken by a later one) or
		// from a prior visit to this level (invalidated by the entry-time
		// seq bump).
		return nil
	}
	if reload.err != nil {
		// The mode and area have already changed, so the tokens on screen
		// belong to the previous ones: drop them and name the new pair.
		m.errMsg = reload.err.Error()
		current.UpdateItems(nil)
		current.Subtitle = extractSubtitle(m.extractCategory, m.extractGrabArea)
		m.syncViewport(current)
		return nil
	}
	m.errMsg = ""
	current.UpdateItems(reload.items)
	current.Subtitle = extractSubtitle(m.extractCategory, m.extractGrabArea)
	m.syncViewport(current)
	return nil
}

// extractSubtitle renders the combined extract bottom-bar line:
// "mode: <cat> <^f>   area: <area> <^g>   insert: <Enter>   copy: <Tab>". The
// active category/area names are coloured with the accent blue
// (SelectorValue); the angle-bracketed key names (^f, ^g, Enter, Tab) render a
// slightly lighter grey (SelectorHintKey) than the "mode:"/"area:"/hint labels,
// the "<"/">" brackets, and the gaps between segments, which are all dimmed
// (FilterPlaceholder). Pressing ctrl-f/ctrl-g opens the respective selector
// popup and advances it one step. Built from the same chrome constants extractAreaAnchorCol uses, so the
// popup's anchor column can never drift from this rendering. The returned
// string embeds ANSI escapes from lipgloss Style.Render calls, so callers
// placing it in a styledLine must mark that line raw (see
// viewVertical/renderBottomBarLines Subtitle handling).
func extractSubtitle(cat extract.Category, area extract.GrabArea) string {
	dim := styles.FilterPlaceholder
	// hotkey renders " <key>" (the ^f/^g selector hotkeys); hint renders
	// "label<key>" (the insert/copy action hints). In both, only the key name
	// takes the lighter SelectorHintKey grey; the brackets/labels stay dimmed.
	hotkey := func(key string) string {
		return dim.Render(extractHotkeyOpen) + styles.SelectorHintKey.Render(key) + dim.Render(extractAngleClose)
	}
	hint := func(label, key string) string {
		return dim.Render(label+extractAngleOpen) + styles.SelectorHintKey.Render(key) + dim.Render(extractAngleClose)
	}
	gap := dim.Render(extractSelectorGap)
	mode := dim.Render(extractModePrefix) + styles.SelectorValue.Render(cat.String()) + hotkey(extractModeKey)
	areaSeg := dim.Render(extractAreaPrefix) + styles.SelectorValue.Render(area.String()) + hotkey(extractAreaKey)
	insert := hint(extractInsertLabel, extractInsertKey)
	copyHint := hint(extractCopyLabel, extractCopyKey)
	return mode + gap + areaSeg + gap + insert + gap + copyHint
}

// extractSelectedText returns the text to act on for an insert/copy action:
// marked items if any are selected, else the item under the cursor. Item IDs
// are the raw token text (see internal/menu/extract.go loadExtractMenu).
// Tokens are joined with a newline for the All/Line categories (whole-line
// semantics) and a space otherwise. Returns ("", false) when there is
// nothing to act on (empty list or an out-of-range cursor).
func (m *Model) extractSelectedText() (string, bool) {
	current := m.currentLevel()
	if current == nil || len(current.Items) == 0 {
		return "", false
	}
	var toks []string
	if sel := current.SelectedItems(); len(sel) > 0 {
		for _, s := range sel {
			toks = append(toks, s.ID)
		}
	} else {
		if current.Cursor < 0 || current.Cursor >= len(current.Items) {
			return "", false
		}
		toks = append(toks, current.Items[current.Cursor].ID)
	}
	sep := " "
	if m.extractCategory == extract.All || m.extractCategory == extract.Line {
		sep = "\n"
	}
	return strings.Join(toks, sep), true
}

// extractInsert pastes the selected token(s) into the pane that launched the
// popup (tmux.OriginPaneID), then quits on success.
func (m *Model) extractInsert() tea.Cmd {
	text, ok := m.extractSelectedText()
	if !ok {
		return nil
	}
	sock := m.socketPath
	target := tmux.OriginPaneID()
	return func() tea.Msg { return extractDoneMsg{err: extractInsertFn(sock, target, text)} }
}

// extractCopy stores the selected token(s) in the tmux paste buffer and the
// system clipboard, then quits on success. The tmux buffer is the source of
// truth: a system-clipboard failure is logged but never blocks the copy.
func (m *Model) extractCopy() tea.Cmd {
	text, ok := m.extractSelectedText()
	if !ok {
		return nil
	}
	sock := m.socketPath
	return func() tea.Msg {
		// the tmux buffer is the source of truth; a system-clipboard failure
		// must not block the copy.
		if err := extractCopyFn(sock, text); err != nil {
			return extractDoneMsg{err: err}
		}
		if err := extractClipboardFn(text); err != nil {
			logging.Error(err)
		}
		return extractDoneMsg{err: nil}
	}
}

// handleExtractDoneMsg reports a failed insert/copy via m.errMsg (no quit) or
// quits the app on success.
func (m *Model) handleExtractDoneMsg(msg tea.Msg) tea.Cmd {
	done, ok := msg.(extractDoneMsg)
	if !ok {
		return nil
	}
	if done.err != nil {
		m.errMsg = done.err.Error()
		return nil
	}
	return tea.Quit
}
