package resurrect

import "time"

// currentVersion is bumped when the save file gains fields a restore depends
// on. Version 3 records floating panes and stores tmux next-3.9 JSON layouts.
const currentVersion = 3

type SaveKind string

const (
	SaveKindManual SaveKind = "manual"
	SaveKindAuto   SaveKind = "auto"
)

// Config is passed to Save/Restore by the caller.
type Config struct {
	SocketPath          string
	SaveDir             string // resolved by caller via ResolveDir()
	CapturePaneContents bool
	Name                string // empty for auto-timestamped
	Kind                SaveKind
	ClientID            string // terminal client name for switch-client
}

// SaveFile is the top-level JSON structure written to disk.
type SaveFile struct {
	Version           int       `json:"version"`
	Timestamp         time.Time `json:"timestamp"`
	Name              string    `json:"name"`
	Kind              SaveKind  `json:"kind"`
	HasPaneContents   bool      `json:"has_pane_contents"`
	ClientSession     string    `json:"client_session"`
	ClientLastSession string    `json:"client_last_session"`
	Sessions          []Session `json:"sessions"`
}

// Session represents one tmux session in the save file.
type Session struct {
	Name     string   `json:"name"`
	Path     string   `json:"path,omitempty"`
	Created  int64    `json:"created"`
	Attached bool     `json:"attached"`
	Windows  []Window `json:"windows"`
}

// Window represents one tmux window in the save file.
type Window struct {
	Index     int    `json:"index"`
	Name      string `json:"name"`
	Layout    string `json:"layout"`
	Active    bool   `json:"active"`
	Alternate bool   `json:"alternate"`
	// AutomaticRename is kept for the file format; saves always write
	// false and restore does not read it.
	AutomaticRename bool   `json:"automatic_rename"`
	Panes           []Pane `json:"panes"`
}

// Pane represents one tmux pane in the save file.
type Pane struct {
	Index      int    `json:"index"`
	WorkingDir string `json:"working_dir"`
	Title      string `json:"title"`
	Command    string `json:"command"`
	Width      int    `json:"width"`
	Height     int    `json:"height"`
	Active     bool   `json:"active"`
	// Floating marks a floating pane (tmux next-3.8+). With a JSON layout the
	// layout string itself carries the floating cell; the mark lets a restore
	// onto a tmux without JSON layouts know which panes the v1 layout omits.
	Floating bool `json:"floating,omitempty"`
}

// ProgressKind says what a progress line is about, so the UI can colour it.
type ProgressKind string

const (
	ProgressInfo    ProgressKind = "info"
	ProgressError   ProgressKind = "error"
	ProgressSession ProgressKind = "session"
	ProgressWindow  ProgressKind = "window"
	ProgressPane    ProgressKind = "pane"
	// ProgressSuccess marks a step that finished a whole operation; the UI
	// shows it with a tick.
	ProgressSuccess ProgressKind = "success"
)

// ProgressEvent is sent on the channel during save/restore.
type ProgressEvent struct {
	Step    int
	Total   int
	Message string
	Kind    ProgressKind
	ID      string // entity name/ID for UI colouring
	Done    bool
	Err     error
}

// SaveEntry represents one save file in the listing.
type SaveEntry struct {
	Path            string
	Name            string // snapshot name or empty for auto
	Kind            SaveKind
	Timestamp       time.Time
	HasPaneContents bool
	Size            int64
	SessionCount    int
	WindowCount     int
	PaneCount       int
}
