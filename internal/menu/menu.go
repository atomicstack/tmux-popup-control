package menu

import (
	tea "charm.land/bubbletea/v2"

	"github.com/atomicstack/tmux-popup-control/internal/extract"
)

// Item represents a selectable menu entry.
type Item struct {
	ID          string
	Label       string
	StyledLabel string // optional; when set, used for display instead of Label
	Header      bool   // non-selectable header row (e.g. column titles)
}

// Level describes a breadcrumb component for display purposes.
type Level struct {
	ID    string
	Title string
	Items []Item
}

// Context carries runtime data needed by loader functions.
type Context struct {
	SocketPath           string
	ClientID             string
	MenuArgs             string
	Sessions             []SessionEntry
	Current              string
	IncludeCurrent       bool
	Windows              []WindowEntry
	CurrentWindowID      string
	CurrentWindowLabel   string
	CurrentWindowSession string
	CurrentWindowLayout  string
	CurrentWindowZoomed  bool
	WindowIncludeCurrent bool
	Panes                []PaneEntry
	CurrentPaneID        string
	CurrentPaneLabel     string
	PaneIncludeCurrent   bool
	ExtractCategory      extract.Category
	ExtractGrabArea      extract.GrabArea
}

// WindowEntry represents a tmux window reference for menu loaders.
type WindowEntry struct {
	ID         string
	Label      string
	Name       string
	Session    string
	Index      int
	InternalID string
	SessionID  string
	Current    bool
	Layout     string
	Zoomed     bool
}

// PaneEntry represents a tmux pane reference for menu loaders.
type PaneEntry struct {
	ID        string
	Label     string
	PaneID    string
	SessionID string
	WindowID  string
	Session   string
	Window    string
	WindowIdx int
	Index     int
	Current   bool
	Title     string
	Command   string
	// OSC 7501 program status (see tmux.Pane); empty when none is reported.
	ProgramState string
	ProgramKind  string
	ProgramName  string
}

// SessionEntry represents a tmux session reference for menu loaders.
type SessionEntry struct {
	Name string
	// ID is the tmux session id ($N), the only reliable tmux target for a
	// session whose name contains ':' or '.'.
	ID       string
	Label    string
	Attached bool
	Current  bool
	Clients  []string
	Windows  int
}

// Loader populates submenu entries on demand.
type Loader func(Context) ([]Item, error)

type Action func(Context, Item) tea.Cmd

// ActionResult communicates the outcome of executing a menu action.
type ActionResult struct {
	Info   string
	Output string
	Err    error
}

// SessionPrompt requests interactive input for session operations.
type SessionPrompt struct {
	Context Context
	Action  string
	Target  string
	Initial string
}

// SessionRequest carries the inputs needed to create or rename a session.
type SessionRequest struct {
	Context Context
	Action  string
	Target  string
	Value   string
}

// RootItems returns the top-level menu entries.
func RootItems() []Item {
	return []Item{
		{ID: "extract", Label: "extract"},
		// "process" and "clipboard" are temporarily hidden from the root menu
		// while their submenus remain unimplemented. Their loaders stay wired
		// in CategoryLoaders so re-enabling is just restoring these entries.
		{ID: "customize-mode", Label: "customize-mode"},
		{ID: "keybinding", Label: "keybinding"},
		{ID: "command", Label: "command"},
		{ID: "pane", Label: "pane"},
		{ID: "window", Label: "window"},
		{ID: "plugins", Label: "plugins"},
		{ID: "resurrect", Label: "resurrect"},
		{ID: "session", Label: "session"},
	}
}

// CategoryLoaders lists submenu loaders keyed by root item ID.
func CategoryLoaders() map[string]Loader {
	return map[string]Loader{
		"extract":    loadExtractMenu,
		"process":    loadProcessMenu,
		"clipboard":  loadClipboardMenu,
		"keybinding": loadKeybindingMenu,
		"command":    loadCommandMenu,
		"pane":       loadPaneMenu,
		"window":     loadWindowMenu,
		"session":    loadSessionMenu,
		"plugins":    loadPluginsMenu,
		"resurrect":  loadResurrectMenu,
	}
}

// ActionHandlers maps submenu identifiers to their execution logic.
func ActionHandlers() map[string]Action {
	return map[string]Action{
		"customize-mode":           CustomizeModeAction,
		"session:new":              SessionNewAction,
		"session:switch":           SessionSwitchAction,
		"session:rename":           SessionRenameAction,
		"session:detach":           SessionDetachAction,
		"session:kill":             SessionKillAction,
		"session:tree":             SessionTreeAction,
		"resurrect:save":           ResurrectSaveAction,
		"resurrect:save-as":        ResurrectSaveAsAction,
		"resurrect:restore":        ResurrectRestoreAction,
		"resurrect:restore-from":   ResurrectRestoreFromAction,
		"resurrect:delete-saved":   ResurrectDeleteSavedAction,
		"window:switch":            WindowSwitchAction,
		"window:link":              WindowLinkAction,
		"window:pull-from-session": WindowPullFromSessionAction,
		"window:push-to-session":   WindowPushToSessionAction,
		"window:swap":              WindowSwapAction,
		"window:rename":            WindowRenameAction,
		"window:kill":              WindowKillAction,
		"window:layout":            WindowLayoutAction,
		"keybinding":               KeybindingAction,
		"pane:switch":              PaneSwitchAction,
		PaneFindID:                 PaneSwitchAction,
		WindowFindID:               WindowSwitchAction,
		"pane:break":               PaneBreakAction,
		"pane:join":                PaneJoinAction,
		"pane:swap":                PaneSwapAction,
		"pane:kill":                PaneKillAction,
		"pane:rename":              PaneRenameAction,
		"pane:capture":             PaneCaptureAction,
		"pane:resize:left":         PaneResizeLeftAction,
		"pane:resize:right":        PaneResizeRightAction,
		"pane:resize:up":           PaneResizeUpAction,
		"pane:resize:down":         PaneResizeDownAction,
		"plugins:install":          PluginsInstallAction,
		"plugins:update":           PluginsUpdateAction,
		"plugins:uninstall":        PluginsUninstallAction,
	}
}

// ActionLoaders enumerates loaders for nested submenu actions.
func ActionLoaders() map[string]Loader {
	return map[string]Loader{
		"session:switch":           loadSessionSwitchMenu,
		"session:rename":           loadSessionRenameMenu,
		"session:detach":           loadSessionDetachMenu,
		"session:kill":             loadSessionKillMenu,
		"session:tree":             loadSessionTreeMenu,
		"resurrect:restore-from":   loadResurrectRestoreFromMenu,
		"resurrect:delete-saved":   loadResurrectDeleteSavedMenu,
		"window:switch":            loadWindowSwitchMenu,
		"window:link":              loadWindowLinkMenu,
		"window:pull-from-session": loadWindowPullFromSessionMenu,
		"window:push-to-session":   loadWindowPushToSessionMenu,
		"window:swap":              loadWindowSwapMenu,
		"window:move":              loadWindowMoveMenu,
		"window:rename":            loadWindowRenameMenu,
		"window:kill":              loadWindowKillMenu,
		"window:layout":            loadWindowLayoutMenu,
		"pane:switch":              loadPaneSwitchMenu,
		PaneFindID:                 loadFindMenu,
		WindowFindID:               loadFindMenu,
		"pane:break":               loadPaneBreakMenu,
		"pane:join":                loadPaneJoinMenu,
		"pane:swap":                loadPaneSwapMenu,
		"pane:kill":                loadPaneKillMenu,
		"pane:rename":              loadPaneRenameMenu,
		"pane:resize":              loadPaneResizeMenu,
		"pane:resize:left":         loadPaneResizeLeftMenu,
		"pane:resize:right":        loadPaneResizeRightMenu,
		"pane:resize:up":           loadPaneResizeUpMenu,
		"pane:resize:down":         loadPaneResizeDownMenu,
		"plugins:update":           loadPluginsUpdateMenu,
		"plugins:uninstall":        loadPluginsUninstallMenu,
	}
}

func WindowEntriesToItems(entries []WindowEntry) []Item {
	items := make([]Item, 0, len(entries))
	for _, entry := range entries {
		items = append(items, Item{ID: entry.ID, Label: entry.Label})
	}
	return items
}

// menuItemsFromIDs builds menu items using each id as both the ID and
// the display label. IDs must be strictly kebab-case (e.g. "push-to-session").
func menuItemsFromIDs(ids []string) []Item {
	items := make([]Item, 0, len(ids))
	for _, id := range ids {
		items = append(items, Item{ID: id, Label: id})
	}
	return items
}
