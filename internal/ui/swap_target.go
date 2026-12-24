package ui

import (
	"fmt"

	tea "charm.land/bubbletea/v2"

	"github.com/atomicstack/tmux-popup-control/internal/menu"
)

// Swapping takes two picks: the first on window:swap / pane:swap, the second
// on a target level listing everything else. swapKind describes one of the
// two flavours so both share the code below.
type swapKind struct {
	levelID  string // the target level
	actionID string // the id the swap runs under
	noun     string // "window" / "pane", for messages
	pending  func(*Model) **menu.Item
	all      func(*Model) []menu.Item
	command  func(menu.Context, menu.Item, menu.Item) tea.Cmd
}

var (
	windowSwap = swapKind{
		levelID: "window:swap-target", actionID: "window:swap", noun: "window",
		pending: func(m *Model) **menu.Item { return &m.pendingWindowSwap },
		all: func(m *Model) []menu.Item {
			entries := m.windows.Entries()
			items := make([]menu.Item, 0, len(entries))
			for _, entry := range entries {
				items = append(items, menu.Item{ID: entry.ID, Label: entry.Label})
			}
			return items
		},
		command: menu.WindowSwapCommand,
	}
	paneSwap = swapKind{
		levelID: "pane:swap-target", actionID: "pane:swap", noun: "pane",
		pending: func(m *Model) **menu.Item { return &m.pendingPaneSwap },
		all: func(m *Model) []menu.Item {
			entries := m.panes.Entries()
			items := make([]menu.Item, 0, len(entries))
			for _, entry := range entries {
				items = append(items, menu.Item{ID: entry.ID, Label: entry.Label})
			}
			return items
		},
		command: menu.PaneSwapCommand,
	}
)

// swapTargets splits all into the first pick (when it still exists) and the
// items it can be swapped with.
func swapTargets(all []menu.Item, firstID string) (targets []menu.Item, first menu.Item, found bool) {
	targets = make([]menu.Item, 0, len(all))
	for _, item := range all {
		if item.ID == firstID {
			first, found = item, true
			continue
		}
		targets = append(targets, item)
	}
	return targets, first, found
}

// startSwap pushes the target level for the first pick.
func (m *Model) startSwap(kind swapKind, first menu.Item) {
	parent := m.currentLevel()
	targets, current, found := swapTargets(kind.all(m), first.ID)
	label := first.Label
	if found {
		label = current.Label
	}
	if len(targets) == 0 {
		m.setInfo(fmt.Sprintf("No %ss available to swap with.", kind.noun))
		return
	}
	level := newLevel(kind.levelID, fmt.Sprintf("Swap %s with…", label), targets, nil)
	if parent != nil {
		parent.LastCursor = parent.Cursor
	}
	*kind.pending(m) = &menu.Item{ID: first.ID, Label: label}
	m.stack = append(m.stack, level)
}

func (m *Model) startWindowSwap(prompt menu.WindowSwapPrompt) { m.startSwap(windowSwap, prompt.First) }

func (m *Model) startPaneSwap(prompt menu.PaneSwapPrompt) { m.startSwap(paneSwap, prompt.First) }

// refreshSwapTargets keeps the target level in step with tmux: the list is
// rebuilt on every update, and when the first pick no longer exists the swap
// is abandoned and its target level closed.
func (m *Model) refreshSwapTargets(kind swapKind) {
	pending := kind.pending(m)
	if *pending == nil {
		return
	}
	targets, _, found := swapTargets(kind.all(m), (*pending).ID)
	lvl := m.findLevelByID(kind.levelID)
	if !found {
		*pending = nil
		if lvl != nil && lvl == m.currentLevel() && len(m.stack) > 1 {
			m.stack = m.stack[:len(m.stack)-1]
			m.setInfo(fmt.Sprintf("the %s to swap no longer exists.", kind.noun))
		}
		return
	}
	if lvl != nil {
		lvl.UpdateItems(targets)
		m.syncViewport(lvl)
	}
}

// finishSwap runs the swap when enter is pressed on a target level. It
// reports false when the current level is not kind's target level.
func (m *Model) finishSwap(kind swapKind, ctx menu.Context, second menu.Item) (tea.Cmd, bool) {
	pending := kind.pending(m)
	if current := m.currentLevel(); current == nil || current.ID != kind.levelID || *pending == nil {
		return nil, false
	}
	first := **pending
	*pending = nil
	m.stack = m.stack[:len(m.stack)-1]
	m.loading = true
	m.pendingID = kind.actionID
	m.pendingLabel = fmt.Sprintf("%s ↔ %s", first.Label, second.Label)
	m.errMsg = ""
	m.forceClearInfo()
	return kind.command(ctx, first, second), true
}
