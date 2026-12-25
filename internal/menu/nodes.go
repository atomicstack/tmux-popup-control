package menu

// NodeSpec declares one menu node: what it loads, what it runs, and how its
// level behaves. The registry, the live level table and the flat menu are all
// derived from nodeSpecs, so a node is described in exactly one place.
type NodeSpec struct {
	ID string
	// Loader lists the node's items when it is opened as a level.
	Loader Loader
	// Action runs when an item of the node's level is chosen or, for a node
	// with no Loader, when the node itself is chosen.
	Action Action
	// MultiSelect lets tab mark several items on the node's level.
	MultiSelect bool
	// FilterCommand makes the typed text a tmux command line, not a filter.
	FilterCommand bool
	// ContentSearch makes the typed text a search over pane contents.
	ContentSearch bool
	// Live, when set, rebuilds the level's items from a fresh Context each
	// time its Source changes. Levels with bespoke refresh logic
	// (session:tree, window:pull-from-session, window:move, the restore
	// picker) leave it unset and are refreshed by the UI.
	Live *LiveSpec
}

// LiveSpec says which backend data a live level is rebuilt from, and how.
type LiveSpec struct {
	Source LiveSource
	Items  func(Context) []Item
}

func live(src LiveSource, items func(Context) []Item) *LiveSpec {
	return &LiveSpec{Source: src, Items: items}
}

// nodeSpecs is the menu. Rows are grouped by category; within a category the
// order of live rows is the order they refresh in.
var nodeSpecs = []NodeSpec{
	{ID: "extract", Loader: loadExtractMenu, MultiSelect: true},
	{ID: "customize-mode", Action: CustomizeModeAction},
	{ID: "keybinding", Loader: loadKeybindingMenu, Action: KeybindingAction},
	{ID: "command", Loader: loadCommandMenu, FilterCommand: true},
	// process and clipboard are wired but hidden from the root until their
	// submenus are implemented (see RootItems).
	{ID: "process", Loader: loadProcessMenu},
	{ID: "clipboard", Loader: loadClipboardMenu},

	{ID: "pane", Loader: loadPaneMenu},
	{ID: "pane:switch", Loader: loadPaneSwitchMenu, Action: PaneSwitchAction, Live: live(LivePanes, PaneSwitchItems)},
	{ID: "pane:break", Loader: loadPaneBreakMenu, Action: PaneBreakAction, Live: live(LivePanes, PaneBreakItems)},
	{ID: "pane:join", Loader: loadPaneJoinMenu, Action: PaneJoinAction, MultiSelect: true, Live: live(LivePanes, PaneJoinItems)},
	{ID: "pane:swap", Loader: loadPaneSwapMenu, Action: PaneSwapAction, Live: live(LivePanes, PaneSwapItems)},
	{ID: "pane:kill", Loader: loadPaneKillMenu, Action: PaneKillAction, MultiSelect: true, Live: live(LivePanes, PaneKillItems)},
	{ID: "pane:rename", Loader: loadPaneRenameMenu, Action: PaneRenameAction, Live: live(LivePanes, func(c Context) []Item { return PaneEntriesToItems(c.Panes) })},
	{ID: "pane:capture", Action: PaneCaptureAction},
	{ID: PaneFindID, Loader: loadFindMenu, Action: PaneSwitchAction, ContentSearch: true},
	{ID: "pane:resize", Loader: loadPaneResizeMenu},
	{ID: "pane:resize:left", Loader: loadPaneResizeLeftMenu, Action: PaneResizeLeftAction},
	{ID: "pane:resize:right", Loader: loadPaneResizeRightMenu, Action: PaneResizeRightAction},
	{ID: "pane:resize:up", Loader: loadPaneResizeUpMenu, Action: PaneResizeUpAction},
	{ID: "pane:resize:down", Loader: loadPaneResizeDownMenu, Action: PaneResizeDownAction},

	{ID: "window", Loader: loadWindowMenu},
	{ID: "window:switch", Loader: loadWindowSwitchMenu, Action: WindowSwitchAction, Live: live(LiveWindows, WindowSwitchItems)},
	{ID: "window:swap", Loader: loadWindowSwapMenu, Action: WindowSwapAction, Live: live(LiveWindows, WindowSwapItems)},
	{ID: "window:kill", Loader: loadWindowKillMenu, Action: WindowKillAction, MultiSelect: true, Live: live(LiveWindows, WindowSwapItems)},
	{ID: "window:link", Loader: loadWindowLinkMenu, Action: WindowLinkAction, Live: live(LiveWindows, WindowLinkItems)},
	{ID: "window:rename", Loader: loadWindowRenameMenu, Action: WindowRenameAction},
	{ID: "window:layout", Loader: loadWindowLayoutMenu, Action: WindowLayoutAction},
	{ID: "window:move", Loader: loadWindowMoveMenu},
	{ID: "window:pull-from-session", Loader: loadWindowPullFromSessionMenu, Action: WindowPullFromSessionAction},
	{ID: WindowFindID, Loader: loadFindMenu, Action: WindowSwitchAction, ContentSearch: true},

	{ID: "session", Loader: loadSessionMenu},
	{ID: "session:switch", Loader: loadSessionSwitchMenu, Action: SessionSwitchAction, Live: live(LiveSessions, SessionSwitchMenuItems)},
	{ID: "session:rename", Loader: loadSessionRenameMenu, Action: SessionRenameAction, Live: live(LiveSessions, func(c Context) []Item { return SessionRenameItems(c.Sessions) })},
	{ID: "session:detach", Loader: loadSessionDetachMenu, Action: SessionDetachAction, Live: live(LiveSessions, func(c Context) []Item { return SessionEntriesToItems(c.Sessions) })},
	{ID: "session:kill", Loader: loadSessionKillMenu, Action: SessionKillAction, Live: live(LiveSessions, func(c Context) []Item { return SessionEntriesToItems(c.Sessions) })},
	{ID: "session:new", Action: SessionNewAction},
	{ID: "session:tree", Loader: loadSessionTreeMenu, Action: SessionTreeAction},
	// Listed after the session rows: it lists sessions, so it refreshes
	// with them.
	{ID: "window:push-to-session", Loader: loadWindowPushToSessionMenu, Action: WindowPushToSessionAction, Live: live(LiveSessions, WindowPushToSessionItems)},

	{ID: "plugins", Loader: loadPluginsMenu},
	{ID: "plugins:install", Action: PluginsInstallAction},
	{ID: "plugins:update", Loader: loadPluginsUpdateMenu, Action: PluginsUpdateAction, MultiSelect: true},
	{ID: "plugins:uninstall", Loader: loadPluginsUninstallMenu, Action: PluginsUninstallAction, MultiSelect: true},

	{ID: "resurrect", Loader: loadResurrectMenu},
	{ID: "resurrect:save", Action: ResurrectSaveAction},
	{ID: "resurrect:save-as", Action: ResurrectSaveAsAction},
	{ID: "resurrect:restore", Action: ResurrectRestoreAction},
	{ID: "resurrect:restore-from", Loader: loadResurrectRestoreFromMenu, Action: ResurrectRestoreFromAction},
	{ID: "resurrect:delete-saved", Loader: loadResurrectDeleteSavedMenu, Action: ResurrectDeleteSavedAction},
}
