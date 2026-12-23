package ui

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2/tree"
	"github.com/atomicstack/tmux-popup-control/internal/menu"
)

// minimalEnumerator uses single-dash connectors with sharp corners.
func minimalEnumerator(children tree.Children, index int) string {
	if children.Length()-1 == index {
		return "└─"
	}
	return "├─"
}

// isTreeLevel returns true if the given level ID uses tree rendering.
func isTreeLevel(id string) bool {
	return id == "session:tree" || id == "window:pull-from-session" || id == windowMoveLevelID
}

// treeExpandIndicator returns ▼ or ▶ based on expand state, with a trailing space.
func treeExpandIndicator(state *menu.TreeState, id string) string {
	if state != nil && state.IsExpanded(id) {
		return "▼ "
	}
	return "▶ "
}

// buildTree constructs a lipgloss tree from the data model.
// The tree's DFS traversal order matches the flat item list from
// BuildTreeItems, so a counter-based ItemStyleFunc can map cursor
// position to the correct visual node.
func buildTree(
	sessions []menu.SessionEntry,
	windows []menu.WindowEntry,
	panes []menu.PaneEntry,
	state *menu.TreeState,
	windowCounts map[string]int,
	paneCounts map[string]int,
	status treeProgramStatus,
	style TreeStyle,
) *tree.Tree {
	states := treeNodeStates{}
	indicatorFor := func(id string) string {
		if style.labelIndicators() {
			return treeExpandIndicator(state, id)
		}
		return ""
	}
	isExpanded := func(id string) bool {
		return state != nil && state.IsExpanded(id)
	}

	winBySession := make(map[string][]menu.WindowEntry)
	for _, w := range windows {
		winBySession[w.Session] = append(winBySession[w.Session], w)
	}
	paneByWindow := make(map[string][]menu.PaneEntry)
	for _, p := range panes {
		key := fmt.Sprintf("%s\x00%d", p.Session, p.WindowIdx)
		paneByWindow[key] = append(paneByWindow[key], p)
	}

	hasPanes := len(paneCounts) > 0
	root := tree.New()
	for _, sess := range sessions {
		sid := menu.TreeSessionID(menu.TreeSessionKey(sess))
		indicator := indicatorFor(sid)
		wc := windowCounts[sess.Name]
		sessionSuffix := ""
		if sess.Current {
			sessionSuffix = " (current)"
		}
		label := fmt.Sprintf("%s%s (%d windows)%s%s", indicator, menu.SessionDisplayName(sess), wc, status.bySession[sess.Name], sessionSuffix)

		sessionNode := tree.Root(label)
		states[sessionNode] = isExpanded(sid)

		if isExpanded(sid) {
			for _, win := range winBySession[sess.Name] {
				wid := menu.TreeWindowID(menu.TreeWindowKey(win))
				wLabel := menu.TreeWindowLabel(win)
				currentSuffix := ""
				if win.Current {
					currentSuffix = " (current)"
				}
				if hasPanes {
					wIndicator := indicatorFor(wid)
					pk := fmt.Sprintf("%s\x00%d", sess.Name, win.Index)
					pc := paneCounts[pk]
					paneWord := "panes"
					if pc == 1 {
						paneWord = "pane"
					}
					wLabel = fmt.Sprintf("%s%s (%d %s)%s%s", wIndicator, wLabel, pc, paneWord, status.byWindow[pk], currentSuffix)

					windowNode := tree.Root(wLabel)
					states[windowNode] = isExpanded(wid)

					if isExpanded(wid) {
						for _, pane := range paneByWindow[fmt.Sprintf("%s\x00%d", sess.Name, win.Index)] {
							windowNode.Child(menu.TreePaneLabel(pane))
						}
					}
					sessionNode.Child(windowNode)
				} else {
					sessionNode.Child(wLabel + currentSuffix)
				}
			}
		}
		root.Child(sessionNode)
	}

	style.apply(root, states)

	return root
}

// treeProgramStatus holds the label suffix for each session (by name) and
// window (by session name, NUL, window index) that has a pane which is
// blocked, in error or working, e.g. " [1 blocked, 2 working]". A collapsed
// row hides its panes, so the row itself has to say so.
type treeProgramStatus struct {
	bySession map[string]string
	byWindow  map[string]string
}

// newTreeProgramStatus summarises the OSC 7501 program status of panes. It
// must be given every pane, not only the ones on screen: the panes of a
// collapsed session are exactly the ones its row speaks for.
func newTreeProgramStatus(panes []menu.PaneEntry) treeProgramStatus {
	sessionPanes := make(map[string][]menu.PaneEntry)
	windowPanes := make(map[string][]menu.PaneEntry)
	for _, p := range panes {
		if p.ProgramState == "" {
			continue
		}
		sessionPanes[p.Session] = append(sessionPanes[p.Session], p)
		key := fmt.Sprintf("%s\x00%d", p.Session, p.WindowIdx)
		windowPanes[key] = append(windowPanes[key], p)
	}
	suffixes := func(groups map[string][]menu.PaneEntry) map[string]string {
		out := make(map[string]string, len(groups))
		for key, group := range groups {
			if summary := menu.ProgramStatusSummary(group); summary != "" {
				out[key] = " " + summary
			}
		}
		return out
	}
	return treeProgramStatus{bySession: suffixes(sessionPanes), byWindow: suffixes(windowPanes)}
}

// treeCollapse collapses the current node (or moves to parent and collapses it).
func (m *Model) treeCollapse(current *level, ts *menu.TreeState) tea.Cmd {
	if current.Cursor < 0 || current.Cursor >= len(current.Items) {
		return nil
	}
	item := current.Items[current.Cursor]
	if menu.TreeIsExpandable(item.ID) && ts.IsExpanded(item.ID) {
		ts.SetExpanded(item.ID, false)
		m.rebuildTreeItems(current, ts)
		return nil
	}
	// Move cursor to parent node and collapse it.
	kind := menu.TreeItemKind(item.ID)
	switch kind {
	case "pane":
		// Parent is the window — find it above and collapse.
		for i := current.Cursor - 1; i >= 0; i-- {
			if menu.TreeItemKind(current.Items[i].ID) == "window" {
				ts.SetExpanded(current.Items[i].ID, false)
				current.Cursor = i
				m.rebuildTreeItems(current, ts)
				return nil
			}
		}
	case "window":
		// Parent is the session — find it above and collapse.
		for i := current.Cursor - 1; i >= 0; i-- {
			if menu.TreeItemKind(current.Items[i].ID) == "session" {
				ts.SetExpanded(current.Items[i].ID, false)
				current.Cursor = i
				m.rebuildTreeItems(current, ts)
				return nil
			}
		}
	}
	return nil
}

// treeExpand expands the current node (cursor stays on it) or moves to
// first child if already expanded.
func (m *Model) treeExpand(current *level, ts *menu.TreeState) tea.Cmd {
	if current.Cursor < 0 || current.Cursor >= len(current.Items) {
		return nil
	}
	item := current.Items[current.Cursor]
	if !menu.TreeIsExpandable(item.ID) {
		return nil
	}
	if !ts.IsExpanded(item.ID) {
		ts.SetExpanded(item.ID, true)
		m.rebuildTreeItems(current, ts)
		// Cursor stays on the expanded item.
		return nil
	}
	// Already expanded — move to first child.
	if current.Cursor+1 < len(current.Items) {
		current.Cursor++
		m.syncViewport(current)
	}
	return nil
}

// rebuildTreeItems regenerates the flat item list from tree state.
// For tree levels, we bypass the generic filter (which would strip ancestor
// nodes) and use FilterTreeItems which preserves the ancestor chain.
func (m *Model) rebuildTreeItems(current *level, ts *menu.TreeState) {
	previousItems := current.Items
	hadItems := len(current.Items) > 0
	previousAutoCursor := 0
	if hadItems {
		previousAutoCursor = m.initialSessionTreeCursor(previousItems)
	}
	cursorID := ""
	if current.Cursor >= 0 && current.Cursor < len(current.Items) {
		cursorID = current.Items[current.Cursor].ID
	}
	sessions, windows, panes := m.treeDataForLevel(current)
	input := menu.TreeItemsInput{
		Sessions: sessions,
		Windows:  windows,
		Panes:    panes,
	}
	var items []menu.Item
	if current.Filter != "" {
		items = ts.FilterTreeItems(input, current.Filter)
	} else {
		items = ts.BuildTreeItems(input)
	}
	// Set both Full and Items directly to bypass the generic FilterItems
	// which would strip ancestor nodes that don't match the filter query.
	current.Full = items
	current.Items = items
	newAutoCursor := 0
	if len(current.Items) > 0 {
		newAutoCursor = m.initialSessionTreeCursor(current.Items)
	}
	startupCursor := current.ID == "session:tree" &&
		current.Filter == "" &&
		len(current.Items) > 0 &&
		(!hadItems ||
			(current.Cursor == previousAutoCursor &&
				treeItemDepth(current.Items[newAutoCursor].ID) > treeItemDepth(previousItems[previousAutoCursor].ID)))
	if startupCursor {
		current.Cursor = newAutoCursor
		m.syncViewport(current)
		return
	}
	// Restore cursor to the same item if possible.
	if cursorID != "" {
		for i, it := range current.Items {
			if it.ID == cursorID {
				current.Cursor = i
				break
			}
		}
	}
	if current.Cursor >= len(current.Items) {
		if len(current.Items) > 0 {
			current.Cursor = len(current.Items) - 1
		} else {
			current.Cursor = 0
		}
	}
	m.syncViewport(current)
}

func treeItemDepth(id string) int {
	switch menu.TreeItemKind(id) {
	case "pane":
		return 3
	case "window":
		return 2
	case "session":
		return 1
	default:
		return 0
	}
}

// syncTreeFilter rebuilds tree items after filter text changes.
// Must be called after any filter modification on a tree level.
func (m *Model) syncTreeFilter(current *level) {
	if current == nil || !isTreeLevel(current.ID) {
		return
	}
	ts, ok := current.Data.(*menu.TreeState)
	if !ok || ts == nil {
		return
	}
	m.rebuildTreeItems(current, ts)
}

func (m *Model) initialSessionTreeCursor(items []menu.Item) int {
	if len(items) == 0 {
		return 0
	}

	candidates := make([]string, 0, 3)

	if paneID := strings.TrimSpace(m.panes.CurrentID()); paneID != "" {
		for _, pane := range m.panes.Entries() {
			if pane.ID != paneID {
				continue
			}
			session := strings.TrimSpace(pane.Session)
			if session == "" {
				break
			}
			candidates = append(candidates, menu.TreePaneID(menu.TreePaneKey(pane)))
			break
		}
	}

	windowSession := strings.TrimSpace(m.windows.CurrentSession())
	windowID := strings.TrimSpace(m.windows.CurrentID())
	if windowID != "" {
		for _, window := range m.windows.Entries() {
			if window.ID != windowID {
				continue
			}
			session := strings.TrimSpace(window.Session)
			if session == "" {
				session = windowSession
			}
			if session == "" {
				break
			}
			candidates = append(candidates, menu.TreeWindowID(menu.TreeWindowKey(window)))
			break
		}
	}

	if session := strings.TrimSpace(m.sessions.Current()); session != "" {
		key := session
		for _, entry := range m.sessions.Entries() {
			if entry.Name == session {
				key = menu.TreeSessionKey(entry)
				break
			}
		}
		candidates = append(candidates, menu.TreeSessionID(key))
	}

	for _, candidate := range candidates {
		if i := slices.IndexFunc(items, func(item menu.Item) bool { return item.ID == candidate }); i >= 0 {
			return i
		}
	}

	return 0
}

// populatePullTreeData fills pullTreeSessions and pullTreeWindows
// from the model's stores, excluding the current session.
func (m *Model) populatePullTreeData() {
	session := m.sessionName
	if session == "" {
		session = m.sessions.Current()
	}
	allSessions := m.sessions.Entries()
	m.pullTreeSessions = make([]menu.SessionEntry, 0, len(allSessions))
	for _, s := range allSessions {
		if s.Name != session {
			m.pullTreeSessions = append(m.pullTreeSessions, s)
		}
	}
	allWindows := m.windows.Entries()
	m.pullTreeWindows = make([]menu.WindowEntry, 0, len(allWindows))
	for _, w := range allWindows {
		if w.Session != session {
			m.pullTreeWindows = append(m.pullTreeWindows, w)
		}
	}
}

// treeDataForLevel returns the source sessions, windows, and panes
// for the given tree level. pull-from-session uses its own filtered
// data (no panes, excluding the current session).
func (m *Model) treeDataForLevel(current *level) ([]menu.SessionEntry, []menu.WindowEntry, []menu.PaneEntry) {
	if current.ID == "window:pull-from-session" {
		return m.pullTreeSessions, m.pullTreeWindows, nil
	}
	return m.treeSessions, m.treeWindows, m.treePanes
}

type treeRenderOptions struct {
	LevelID        string
	Items          []menu.Item
	State          *menu.TreeState
	CursorIdx      int
	Width          int
	ViewportOffset int
	MaxVisible     int
	Move           *menu.WindowMoveState
}

// renderTreeView renders the tree as styled lines for display.
// The items parameter determines which nodes are visible — only
// sessions/windows/panes whose IDs appear in items are rendered.
func (m *Model) renderTreeView(opts treeRenderOptions) []styledLine {
	if len(opts.Items) == 0 {
		return nil
	}

	// Build a set of item IDs to determine which nodes are visible.
	idSet := make(map[string]bool, len(opts.Items))
	for _, it := range opts.Items {
		idSet[it.ID] = true
	}

	// Select source data based on tree level type.
	var allSessions []menu.SessionEntry
	var allWindows []menu.WindowEntry
	var allPanes []menu.PaneEntry
	renderState := opts.State
	switch opts.LevelID {
	case "window:pull-from-session":
		allSessions = m.pullTreeSessions
		allWindows = m.pullTreeWindows
	case windowMoveLevelID:
		// The pinned window is spliced into its slot by the move state;
		// every session stays expanded so all slots are visible.
		if opts.Move != nil {
			input := opts.Move.TreeInput()
			allSessions, allWindows = input.Sessions, input.Windows
		}
		renderState = menu.NewTreeState(true)
	default:
		allSessions = m.treeSessions
		allWindows = m.treeWindows
		allPanes = m.treePanes
	}

	// Filter source data to only include entries present in items.
	sessions := filterTreeSessions(allSessions, idSet)
	windows := filterTreeWindows(allWindows, idSet)
	panes := filterTreePanes(allPanes, idSet)

	// When a filter is active, override expand state so all matching
	// nodes are visible (FilterTreeItems already computed the correct set).
	if current := m.currentLevel(); current != nil && current.Filter != "" {
		renderState = menu.NewTreeState(true)
	}

	// Build window/pane counts from the full (unfiltered) lists so
	// counts are always correct regardless of expand/collapse state.
	windowCounts := make(map[string]int, len(allSessions))
	for _, w := range allWindows {
		windowCounts[w.Session]++
	}
	paneCounts := make(map[string]int)
	for _, p := range allPanes {
		paneCounts[fmt.Sprintf("%s\x00%d", p.Session, p.WindowIdx)]++
	}

	t := buildTree(
		sessions,
		windows,
		panes,
		renderState,
		windowCounts,
		paneCounts,
		newTreeProgramStatus(allPanes),
		m.treeStyle,
	)

	rendered := t.String()
	if rendered == "" {
		return nil
	}

	const indicator = "▌"
	rawLines := strings.Split(rendered, "\n")
	start := opts.ViewportOffset
	start = max(start, 0)
	start = min(start, len(rawLines))
	end := len(rawLines)
	if opts.MaxVisible > 0 && start+opts.MaxVisible < end {
		end = start + opts.MaxVisible
	}
	visibleLines := rawLines[start:end]
	scrollCells := renderScrollbar(len(rawLines), len(visibleLines), start)
	rowWidth := opts.Width
	if scrollCells != nil && rowWidth > 0 {
		rowWidth = opts.Width - 1
	}
	result := make([]styledLine, 0, len(visibleLines))
	m.hit.treeLabelX = make(map[int]int, len(visibleLines))
	for i, line := range visibleLines {
		absoluteIdx := start + i
		if absoluteIdx < len(opts.Items) && menu.TreeIsExpandable(opts.Items[absoluteIdx].ID) {
			// Everything before the name is connectors and the expand arrow;
			// a click there toggles the node (see clickListRow).
			lead := strings.IndexFunc(line, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) })
			if lead >= 0 {
				m.hit.treeLabelX[absoluteIdx] = len([]rune(indicator+" ")) + len([]rune(line[:lead]))
			}
		}
		fullText := indicator + " " + line
		if rowWidth > 0 {
			if pad := rowWidth - len([]rune(fullText)); pad > 0 {
				fullText += strings.Repeat(" ", pad)
			}
		}
		lineStyle := styles.Item
		indicatorStyle := styles.ItemIndicator
		if absoluteIdx == opts.CursorIdx {
			lineStyle = styles.SelectedItem
			indicatorStyle = styles.SelectedItemIndicator
		}
		sl := styledLine{
			text:          fullText,
			style:         lineStyle,
			prefixStyle:   indicatorStyle,
			highlightFrom: 1,
		}
		if scrollCells != nil {
			sl.suffix = scrollbarStyle.Render(string(scrollCells[i]))
		}
		result = append(result, sl)
	}
	return result
}

// filterTreeSessions returns only sessions whose tree IDs are in idSet.
func filterTreeSessions(sessions []menu.SessionEntry, idSet map[string]bool) []menu.SessionEntry {
	result := make([]menu.SessionEntry, 0, len(sessions))
	for _, s := range sessions {
		if idSet[menu.TreeSessionID(menu.TreeSessionKey(s))] {
			result = append(result, s)
		}
	}
	return result
}

// filterTreeWindows returns only windows whose tree IDs are in idSet.
func filterTreeWindows(windows []menu.WindowEntry, idSet map[string]bool) []menu.WindowEntry {
	result := make([]menu.WindowEntry, 0, len(windows))
	for _, w := range windows {
		if idSet[menu.TreeWindowID(menu.TreeWindowKey(w))] {
			result = append(result, w)
		}
	}
	return result
}

// filterTreePanes returns only panes whose tree IDs are in idSet.
func filterTreePanes(panes []menu.PaneEntry, idSet map[string]bool) []menu.PaneEntry {
	result := make([]menu.PaneEntry, 0, len(panes))
	for _, p := range panes {
		if idSet[menu.TreePaneID(menu.TreePaneKey(p))] {
			result = append(result, p)
		}
	}
	return result
}
