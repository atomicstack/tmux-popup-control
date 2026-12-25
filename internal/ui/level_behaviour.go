package ui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/atomicstack/tmux-popup-control/internal/backend"
	"github.com/atomicstack/tmux-popup-control/internal/menu"
)

// levelBehaviour is what one menu level does differently from a plain list
// of items. Every hook is optional; a level with no entry in levelBehaviours
// gets the zero value, which is the plain list.
type levelBehaviour struct {
	// preview is the kind of preview panel the level shows.
	preview previewKind
	// build runs once when the level is created, after its items are set.
	build func(m *Model, lvl *level)
	// leave runs when escape closes the level. A returned command undoes
	// what the level changed in tmux (a previewed layout, say) and still
	// runs when leaving the level quits the program.
	leave func(m *Model, lvl *level) tea.Cmd
	// key sees every key press before the generic handling and reports
	// whether it consumed the key.
	key func(m *Model, msg tea.KeyPressMsg) (tea.Cmd, bool)
	// enter replaces the whole of enter handling for the level.
	enter func(m *Model, lvl *level) tea.Cmd
	// enterItem sees the item under the cursor before it is dispatched to
	// a child node or the level's action, and reports whether it took it.
	enterItem func(m *Model, lvl *level, item menu.Item) (tea.Cmd, bool)
	// wrapAction wraps the command that runs the level's action.
	wrapAction func(m *Model, cmd tea.Cmd) tea.Cmd
	// previewOn lists the backend updates that re-capture the level's
	// preview while it is the current level.
	previewOn []backend.Kind
	// fixedCursor marks a level whose cursor is not a selection, so clicks
	// and the wheel leave it alone.
	fixedCursor bool
	// promptHint replaces the filter prompt on a level that has no filter.
	promptHint string
	// subtitleInBottomBar puts the level's pre-styled Subtitle directly
	// above the input, as a control row, not dimmed above the list.
	subtitleInBottomBar bool
	// selectLine renders a multi-select row in the level's own way, without
	// the tick box column (so a click there is an ordinary click).
	selectLine func(m *Model, item menu.Item, opts itemLineOptions) styledLine
	// clearInfoOnItems drops the info line once a live update gives the
	// level something to list.
	clearInfoOnItems bool
}

// levelBehaviours is keyed by level id. It is filled in by init because the
// hooks refer to Model methods that in turn consult the table.
var levelBehaviours map[string]levelBehaviour

func init() {
	levelBehaviours = map[string]levelBehaviour{
		"session:switch":  {preview: previewKindSession, previewOn: []backend.Kind{backend.KindSessions, backend.KindPanes}, clearInfoOnItems: true},
		"window:switch":   {preview: previewKindWindow, previewOn: []backend.Kind{backend.KindWindows, backend.KindPanes}},
		"pane:switch":     {preview: previewKindPane, previewOn: []backend.Kind{backend.KindPanes}},
		"pane:join":       {preview: previewKindPane, previewOn: []backend.Kind{backend.KindPanes}},
		"plugins":         {preview: previewKindPlugin},
		menu.PaneFindID:   {preview: previewKindFind, subtitleInBottomBar: true},
		menu.WindowFindID: {preview: previewKindFind, subtitleInBottomBar: true},

		"session:tree": {
			preview:   previewKindTree,
			previewOn: []backend.Kind{backend.KindPanes},
			build: func(m *Model, lvl *level) {
				lvl.Data = menu.NewTreeState(strings.TrimSpace(m.menuArgs) == "expanded")
				m.treeSessions = m.sessions.Entries()
				m.treeWindows = m.windows.Entries()
				m.treePanes = m.panes.Entries()
				lvl.Cursor = m.initialSessionTreeCursor(lvl.Items)
			},
		},
		"window:pull-from-session": {
			preview: previewKindTree,
			build: func(m *Model, lvl *level) {
				lvl.Data = menu.NewTreeState(false)
				lvl.Cursor = 0
				m.populatePullTreeData()
			},
			// Enter on a session row expands or collapses it; only window
			// rows run the action.
			enterItem: func(m *Model, lvl *level, item menu.Item) (tea.Cmd, bool) {
				if !strings.HasPrefix(item.ID, menu.TreePrefixSession) {
					return nil, false
				}
				if ts, ok := lvl.Data.(*menu.TreeState); ok && ts != nil {
					ts.Toggle(item.ID)
					m.rebuildTreeItems(lvl, ts)
				}
				return nil, true
			},
		},
		"window:layout": {
			preview: previewKindLayout,
			// Escape puts back the layout the previews replaced.
			leave: func(m *Model, lvl *level) tea.Cmd {
				if revert, ok := layoutRevertFromData(lvl.Data); ok {
					return m.layoutMutationCmd(m.socketPath, revert.Layout, revert.Zoomed, lvl.ID, 0)
				}
				return nil
			},
			wrapAction: func(m *Model, cmd tea.Cmd) tea.Cmd { return m.serializeLayoutCommand(cmd) },
		},
		windowMoveLevelID: {
			// The cursor is the window being moved, and there is no filter:
			// the prompt row carries the key hint.
			fixedCursor: true,
			promptHint:  windowMoveHint,
			build:       func(m *Model, lvl *level) { m.initWindowMove(lvl) },
			key:         func(m *Model, msg tea.KeyPressMsg) (tea.Cmd, bool) { return m.handleWindowMoveKey(msg) },
		},
		extractLevelID: {
			subtitleInBottomBar: true,
			selectLine: func(m *Model, item menu.Item, opts itemLineOptions) styledLine {
				return m.buildExtractSelectLine(item, opts)
			},
			// prepareLevelEntry already reset the category and grab area;
			// only the bottom bar needs rendering.
			build: func(m *Model, lvl *level) {
				lvl.Subtitle = extractSubtitle(m.extractCategory, m.extractGrabArea)
			},
			// Extract owns its key routing (mode popup, shift+tab
			// multi-select, tab/ctrl-y copy, ctrl-f mode selector).
			key: func(m *Model, msg tea.KeyPressMsg) (tea.Cmd, bool) { return m.handleExtractKey(msg) },
			// Extract reads its own selection (marked items or cursor),
			// unlike the generic multi-select join.
			enter: func(m *Model, _ *level) tea.Cmd { return m.extractInsert() },
		},
		"resurrect:restore-from": {
			build: func(m *Model, lvl *level) { lvl.Subtitle = restoreRefreshDir(m.socketPath) },
			leave: func(m *Model, _ *level) tea.Cmd { m.stopRestoreRefresh(); return nil },
		},
		deleteSavedLevelID: {
			enterItem: func(m *Model, _ *level, item menu.Item) (tea.Cmd, bool) {
				m.startDeleteConfirm(item)
				return nil, true
			},
		},
		windowSwap.levelID: {leave: func(m *Model, _ *level) tea.Cmd { m.pendingWindowSwap = nil; return nil }},
		paneSwap.levelID:   {leave: func(m *Model, _ *level) tea.Cmd { m.pendingPaneSwap = nil; return nil }},
	}
}

// behaviourOf returns the behaviour of a level; the zero value for a plain
// list or a nil level.
func behaviourOf(lvl *level) levelBehaviour {
	if lvl == nil {
		return levelBehaviour{}
	}
	return levelBehaviours[lvl.ID]
}

// beginPending marks an action or a load as running: the spinner shows label
// until the message for id arrives, and any stale error or info line goes.
func (m *Model) beginPending(id, label string) {
	m.loading = true
	m.pendingID = id
	m.pendingLabel = label
	m.errMsg = ""
	m.forceClearInfo()
}
