package ui

import (
	"cmp"
	"fmt"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/atomicstack/tmux-popup-control/internal/cmdparse"
	"github.com/atomicstack/tmux-popup-control/internal/extract"
	"github.com/atomicstack/tmux-popup-control/internal/logging"
	"github.com/atomicstack/tmux-popup-control/internal/logging/events"
	"github.com/atomicstack/tmux-popup-control/internal/menu"
	"github.com/atomicstack/tmux-popup-control/internal/ui/command"
)

func (m *Model) handleEscapeKey() tea.Cmd {
	current := m.currentLevel()
	if current == nil {
		return tea.Quit
	}
	var revertCmd tea.Cmd
	if leave := behaviourOf(current).leave; leave != nil {
		revertCmd = leave(m, current)
	}

	m.clearPreview(current.ID)
	if len(m.stack) <= 1 {
		m.loading = true
		if revertCmd != nil {
			return func() tea.Msg { revertCmd(); return tea.Quit() }
		}
		return tea.Quit
	}
	parent := m.stack[len(m.stack)-2]
	m.stack = m.stack[:len(m.stack)-1]
	if parent != nil {
		// The entry that opened this level, when the parent lists it by
		// the level's id, is the reliable anchor: entering cleared the
		// parent's filter, so a remembered row may now be another entry.
		if idx := parent.IndexOf(current.ID); idx >= 0 {
			parent.Cursor = idx
		} else if parent.LastCursor >= 0 && parent.LastCursor < len(parent.Items) {
			parent.Cursor = parent.LastCursor
		} else if len(parent.Items) > 0 {
			parent.Cursor = len(parent.Items) - 1
		}
		parent.LastCursor = -1
		m.syncViewport(parent)
	}
	m.errMsg = ""
	m.forceClearInfo()
	parentPreviewCmd := m.ensurePreviewForLevel(parent)
	if revertCmd != nil && parentPreviewCmd != nil {
		return tea.Batch(revertCmd, parentPreviewCmd)
	}
	if revertCmd != nil {
		return revertCmd
	}
	return parentPreviewCmd
}

func (m *Model) handleEnterKey() tea.Cmd {
	if m.loading {
		return nil
	}
	current := m.currentLevel()
	if current != nil && current.Node != nil && current.Node.FilterCommand {
		filterText := strings.TrimSpace(current.Filter)
		if filterText == "" {
			return nil
		}
		beforeCursor := current.FilterCursorPos()
		current.SetFilter("", 0)
		m.kickPreviewBlinkOnFilterChange(current, beforeCursor)
		m.beginPending("command", filterText)
		return menu.RunCommand(m.socketPath, filterText)
	}
	if current == nil || len(current.Items) == 0 {
		return nil
	}
	behaviour := behaviourOf(current)
	if behaviour.enter != nil {
		return behaviour.enter(m, current)
	}
	ctx := m.menuContext()
	item := current.Items[current.Cursor]
	if item.Header {
		return nil
	}
	events.UI.MenuEnter(current.ID, item.ID, item.Label, current.Filter)
	if behaviour.enterItem != nil {
		if cmd, handled := behaviour.enterItem(m, current, item); handled {
			return cmd
		}
	}
	if findStateOf(current) == nil {
		// A find level keeps its query: it is the search itself, and the
		// results must survive a switch that fails.
		beforeCursor := current.FilterCursorPos()
		current.SetFilter("", 0)
		m.kickPreviewBlinkOnFilterChange(current, beforeCursor)
	}
	for _, kind := range []swapKind{windowSwap, paneSwap} {
		if cmd, ok := m.finishSwap(kind, ctx, item); ok {
			return cmd
		}
	}
	node := current.Node
	if node == nil {
		node, _ = m.registry.Find(current.ID)
	}
	if current.MultiSelect {
		if selected := current.SelectedItems(); len(selected) > 0 {
			ids := make([]string, 0, len(selected))
			labels := make([]string, 0, len(selected))
			for _, sel := range selected {
				ids = append(ids, sel.ID)
				labels = append(labels, sel.Label)
			}
			item = menu.Item{ID: strings.Join(ids, "\n"), Label: strings.Join(labels, ", ")}
			current.ClearSelection()
		}
	}
	if node != nil {
		if child, ok := node.Children[item.ID]; ok {
			// A flat entry opens the node its category menu would, with
			// the item that menu lists.
			if orig, ok := m.flatMenu.Original(item.ID); ok && node == m.flatMenu.Node {
				item = orig
			}
			if child.Loader != nil {
				if child.FilterCommand && m.commandItemsCache != nil {
					current.LastCursor = current.Cursor
					m.errMsg = ""
					m.forceClearInfo()
					m.stack = append(m.stack, m.buildLevel(child.ID, child, item.Label, m.commandItemsCache))
					return nil
				}
				current.LastCursor = current.Cursor
				m.prepareLevelEntry(child, false)
				m.beginPending(child.ID, item.Label)
				return m.loadMenuCmd(child.ID, item.Label, child.Loader)
			}
			if child.Action != nil {
				m.beginPending(child.ID, item.Label)
				return m.bus.Execute(ctx, command.Request{ID: child.ID, Label: item.Label, Handler: child.Action, Item: item})
			}
		}
		if node.Action != nil {
			m.beginPending(node.ID, item.Label)
			cmd := m.bus.Execute(ctx, command.Request{ID: node.ID, Label: item.Label, Handler: node.Action, Item: item})
			if behaviour.wrapAction != nil {
				return behaviour.wrapAction(m, cmd)
			}
			return cmd
		}
	}
	m.setInfo(fmt.Sprintf("Selected %s (no action defined yet)", item.Label))
	return nil
}

// moveCursor runs the supplied Level cursor-movement function against the
// current level, emitting the cursor event and syncing the viewport when the
// cursor moves. When the cursor does not move, the viewport is re-synced only if
// syncOnNoMove is set (the Home/End/Page handlers do; Up/Down do not). Returns
// whether the cursor moved.
func (m *Model) moveCursor(move func(*level) bool, syncOnNoMove bool) bool {
	current := m.currentLevel()
	if current == nil {
		return false
	}
	if move(current) {
		events.UI.MenuCursor(current.ID, current.Cursor)
		m.syncViewport(current)
		return true
	}
	if syncOnNoMove {
		m.syncViewport(current)
	}
	return false
}

func (m *Model) moveCursorUp() bool {
	return m.moveCursor(func(l *level) bool { return l.MoveCursorUp() }, false)
}

func (m *Model) moveCursorDown() bool {
	return m.moveCursor(func(l *level) bool { return l.MoveCursorDown() }, false)
}

func (m *Model) moveCursorPageUp() bool {
	maxVisible := m.maxVisibleItems()
	return m.moveCursor(func(l *level) bool { return l.MoveCursorPageUp(maxVisible) }, true)
}

func (m *Model) moveCursorPageDown() bool {
	maxVisible := m.maxVisibleItems()
	return m.moveCursor(func(l *level) bool { return l.MoveCursorPageDown(maxVisible) }, true)
}

func (m *Model) moveCursorHome() bool {
	return m.moveCursor(func(l *level) bool { return l.MoveCursorHome() }, true)
}

func (m *Model) moveCursorEnd() bool {
	return m.moveCursor(func(l *level) bool { return l.MoveCursorEnd() }, true)
}

func (m *Model) syncViewport(l *level) {
	if l == nil {
		return
	}
	l.EnsureCursorVisible(m.maxVisibleItems())
}

func (m *Model) syncFilterViewport(l *level) {
	if l == nil {
		return
	}
	maxVisible := m.maxVisibleItems()
	if maxVisible <= 0 {
		l.EnsureCursorVisible(maxVisible)
		return
	}
	anchorRow := (maxVisible - 1) / 3
	l.EnsureCursorVisibleWithAnchor(maxVisible, anchorRow)
}

func (m *Model) handleKeyMsg(msg tea.Msg) tea.Cmd {
	keyMsg, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return nil
	}
	if m.mode == ModeCommandOutput {
		return m.handleCommandOutputKey(keyMsg)
	}
	if m.mode != ModeMenu {
		return nil
	}
	if m.confirmState != nil {
		return m.handleDeleteConfirmKey(keyMsg)
	}
	// A level may own some of its keys (see levelBehaviours); the ones it
	// does not take fall through to the normal handling below.
	if key := behaviourOf(m.currentLevel()).key; key != nil {
		if cmd, handled := key(m, keyMsg); handled {
			return cmd
		}
	}
	if m.handleFindKey(keyMsg.String()) {
		return nil
	}
	key := keyMsg.String()
	if cmd, handled := m.handleCompletionKey(key); handled {
		return cmd
	}
	switch key {
	case "tab":
		m.handleTabKey()
		return nil
	// Quit and escape come before filter input so they always work.
	case "ctrl+c":
		return tea.Quit
	case "esc":
		return m.handleEscapeKey()
	}
	if cmd, handled := m.handleTreeKey(key, false); handled {
		return cmd
	}
	if handled, cmd := m.handleTextInput(keyMsg); handled {
		return cmd
	}
	if cmd, handled := m.handleTreeKey(key, true); handled {
		return cmd
	}
	if key == "enter" {
		return m.handleEnterKey()
	}
	if move, ok := cursorKeys[key]; ok && move(m) {
		return m.ensurePreviewForCurrentLevel()
	}
	return nil
}

// cursorKeys maps a key to the cursor movement it makes; each reports whether
// the cursor moved.
var cursorKeys = map[string]func(*Model) bool{
	"up":     (*Model).moveCursorUp,
	"down":   (*Model).moveCursorDown,
	"pgup":   (*Model).moveCursorPageUp,
	"pgdown": (*Model).moveCursorPageDown,
	"home":   (*Model).moveCursorHome,
	"end":    (*Model).moveCursorEnd,
}

// handleCompletionKey gives the completion dropdown, while it is showing, the
// keys that move through it, accept it or dismiss it.
func (m *Model) handleCompletionKey(key string) (tea.Cmd, bool) {
	if !m.completionVisible() {
		return nil, false
	}
	switch key {
	case "up":
		m.completion.moveUp()
	case "down":
		m.completion.moveDown()
	case "pgup":
		m.completion.movePageUp()
	case "pgdown":
		m.completion.movePageDown()
	case "tab":
		return m.acceptCompletion(), true
	case "esc":
		m.dismissCompletionUntilInputChanges()
	default:
		return nil, false
	}
	return nil, true
}

// handleTabKey marks the item under the cursor on a multi-select level;
// elsewhere it completes what is being typed.
func (m *Model) handleTabKey() {
	current := m.currentLevel()
	if current == nil {
		return
	}
	if current.MultiSelect {
		m.toggleCursorSelection(current)
		return
	}
	if current.Node != nil && current.Node.FilterCommand && m.replaceCommandTokenUnderCursor() {
		return
	}
	if ghost := m.autoCompleteGhost(); ghost != "" {
		before := current.FilterCursorPos()
		current.SetFilter(current.Filter+ghost, len([]rune(current.Filter+ghost)))
		m.kickPreviewBlinkOnFilterChange(current, before)
		m.syncFilterViewport(current)
	}
}

// handleTreeKey handles the keys only a tree level has. The style-cycle key is
// taken before text input sees it; left and right expand and collapse only
// once text input has declined them (afterInput).
func (m *Model) handleTreeKey(key string, afterInput bool) (tea.Cmd, bool) {
	current := m.currentLevel()
	if current == nil || !isTreeLevel(current.ID) {
		return nil, false
	}
	if !afterInput {
		if key == treeStyleCycleKey {
			m.cycleTreeStyle()
			return nil, true
		}
		return nil, false
	}
	ts, ok := current.Data.(*menu.TreeState)
	if !ok || ts == nil {
		return nil, false
	}
	switch key {
	case "left":
		return m.treeCollapse(current, ts), true
	case "right":
		return m.treeExpand(current, ts), true
	}
	return nil, false
}

func (m *Model) replaceCommandTokenUnderCursor() bool {
	current := m.currentLevel()
	if current == nil || current.Node == nil || !current.Node.FilterCommand {
		return false
	}
	if current.Cursor < 0 || current.Cursor >= len(current.Items) {
		return false
	}

	filterRunes := []rune(current.Filter)
	if len(filterRunes) == 0 {
		replacement := current.Items[current.Cursor].ID
		before := current.FilterCursorPos()
		current.SetFilter(replacement, len([]rune(replacement)))
		m.kickPreviewBlinkOnFilterChange(current, before)
		m.clearCompletionSuppression()
		m.triggerCompletion()
		m.syncFilterViewport(current)
		return true
	}

	pos := min(current.FilterCursorPos(), len(filterRunes))
	if pos > 0 && (pos == len(filterRunes) || unicode.IsSpace(filterRunes[pos])) && !unicode.IsSpace(filterRunes[pos-1]) {
		pos--
	}
	if pos >= len(filterRunes) || unicode.IsSpace(filterRunes[pos]) {
		return false
	}

	start := pos
	for start > 0 && !unicode.IsSpace(filterRunes[start-1]) {
		start--
	}
	if start != 0 {
		return false
	}
	end := pos + 1
	for end < len(filterRunes) && !unicode.IsSpace(filterRunes[end]) {
		end++
	}

	replacement := []rune(current.Items[current.Cursor].ID)
	updated := make([]rune, 0, len(filterRunes)-(end-start)+len(replacement))
	updated = append(updated, filterRunes[:start]...)
	updated = append(updated, replacement...)
	updated = append(updated, filterRunes[end:]...)

	before := current.FilterCursorPos()
	current.SetFilter(string(updated), start+len(replacement))
	m.kickPreviewBlinkOnFilterChange(current, before)
	m.clearCompletionSuppression()
	m.triggerCompletion()
	m.syncFilterViewport(current)
	return true
}

func (m *Model) handleCategoryLoadedMsg(msg tea.Msg) tea.Cmd {
	update, ok := msg.(categoryLoadedMsg)
	if !ok {
		return nil
	}
	if update.id != m.pendingID {
		return nil
	}
	m.loading = false
	m.pendingID = ""
	m.pendingLabel = ""
	if update.err != nil {
		m.errMsg = update.err.Error()
		return nil
	}
	m.errMsg = ""
	node, _ := m.registry.Find(update.id)
	level := m.buildLevel(update.id, node, update.title, update.items)
	m.stack = append(m.stack, level)
	cmd := m.ensurePreviewForLevel(level)
	if update.id == "resurrect:restore-from" {
		cmd = tea.Batch(cmd, m.startRestoreRefreshIfNeeded())
	}
	if findStateOf(level) != nil {
		// A find level starts empty by design: nothing has been searched yet.
		m.clearInfo()
	} else if len(level.Items) == 0 {
		m.setInfo("No entries found.")
	} else if m.infoMsg != "" {
		m.clearInfo()
	}
	return cmd
}

// prepareLevelEntry resets the state a level's loader reads. Every way into
// a level calls it before the loader runs: enter on a menu item, and a
// direct invocation (--root-menu), which may also pass menu args.
func (m *Model) prepareLevelEntry(node *menu.Node, direct bool) {
	if node == nil || node.ID != extractLevelID {
		return
	}
	// Reset the category and grab area so the loader does not read stale
	// values from a previous visit, and bump extractSeq so a reload still in
	// flight from that visit is dropped (see handleExtractReloadMsg). A
	// direct invocation may name the grab area to open on in the menu args
	// (the last-output key binding).
	m.extractCategory = extract.DefaultCategory
	m.extractGrabArea = extract.DefaultGrabArea
	if direct {
		m.extractGrabArea, _ = extract.ParseGrabArea(m.menuArgs)
	}
	m.extractSeq++
}

// buildLevel makes the level with the given id from its loaded items and runs the
// per-level setup. It is the one place a level is built, whichever way it was
// entered; the caller decides whether to push it or make it the root.
func (m *Model) buildLevel(id string, node *menu.Node, title string, items []menu.Item) *level {
	lvl := newLevel(id, title, items, node)
	if build := levelBehaviours[id].build; build != nil {
		build(m, lvl)
	}
	m.initFindLevel(lvl)
	m.applyNodeSettings(lvl)
	m.syncViewport(lvl)
	return lvl
}

func (m *Model) applyNodeSettings(l *level) {
	if l == nil {
		return
	}
	if l.Node == nil {
		if node, ok := m.registry.Find(l.ID); ok {
			l.Node = node
		}
	}
	if l.Node != nil {
		l.MultiSelect = l.Node.MultiSelect
	}
}

func (m *Model) findLevelByID(id string) *level {
	for _, lvl := range m.stack {
		if lvl.ID == id {
			m.applyNodeSettings(lvl)
			return lvl
		}
	}
	return nil
}

func (m *Model) applyRootMenuOverride(requested string) {
	trimmed := strings.TrimSpace(requested)
	if trimmed == "" {
		m.rootMenuID = ""
		m.rootTitle = defaultRootTitle
		return
	}
	if m.registry == nil {
		return
	}
	id := strings.ToLower(trimmed)
	node, ok := m.registry.Find(id)
	if !ok {
		m.errMsg = fmt.Sprintf("Unknown root menu %q", trimmed)
		m.rootMenuID = ""
		m.rootTitle = defaultRootTitle
		return
	}

	// If the node is a rename action (session:rename or window:rename) and
	// menuArgs provides a target, defer the rename form until backend data
	// is available. The form needs session/window entries for duplicate
	// name validation and for resolving the initial value.
	if m.menuArgs != "" && (id == "session:rename" || id == "window:rename") {
		m.loading = true
		m.pendingID = node.ID
		m.deferredRename = node
		m.rootMenuID = node.ID
		title := node.ID
		if idx := strings.LastIndex(title, ":"); idx >= 0 {
			title = title[:idx]
		}
		m.rootTitle = headerSegmentCleaner.Replace(title)
		return
	}

	// If the node is a leaf action with no loader, defer it until backend
	// data is available. Executing immediately would use an empty context
	// (e.g. CurrentPaneID not yet populated by the backend poller).
	if node.Loader == nil && node.Action != nil {
		m.loading = true
		m.pendingID = node.ID
		m.deferredAction = node
		m.rootMenuID = node.ID
		title := node.ID
		if idx := strings.LastIndex(title, ":"); idx >= 0 {
			title = title[:idx]
		}
		m.rootTitle = headerSegmentCleaner.Replace(title)
		return
	}

	m.prepareLevelEntry(node, true)

	items := []menu.Item(nil)
	if node.Loader != nil {
		loaded, err := node.Loader(m.menuContext())
		if err != nil {
			logging.Error(err)
			m.errMsg = fmt.Sprintf("Failed to load %s menu: %v", id, err)
		} else {
			items = loaded
			m.errMsg = ""
			if node.FilterCommand {
				m.commandItemsCache = items
				labels := make([]string, 0, len(items))
				for _, item := range items {
					labels = append(labels, item.Label)
				}
				m.commandSchemas = cmdparse.BuildCatalogRegistry(labels)
			}
		}
	} else {
		m.errMsg = ""
	}

	title := headerSegmentCleaner.Replace(node.ID)
	title = strings.TrimSpace(title)
	root := m.buildLevel(node.ID, node, title, items)
	m.stack = []*level{root}
	m.rootMenuID = node.ID

	m.rootTitle = cmp.Or(headerSegmentForLevel(root), title, node.ID)
}

func (m *Model) currentLevel() *level {
	if len(m.stack) == 0 {
		return nil
	}
	return m.stack[len(m.stack)-1]
}
