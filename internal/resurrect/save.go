package resurrect

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/atomicstack/tmux-popup-control/internal/tmux"
)

type SaveDeps struct {
	FetchSessions       func(socket string) (tmux.SessionSnapshot, error)
	FetchWindows        func(socket string) (tmux.WindowSnapshot, error)
	FetchPanes          func(socket string) (tmux.PaneSnapshot, error)
	CapturePaneContents func(socket, target string) (string, error)
	ClientInfo          func(socket, clientID string) (clientSession, clientLastSession string)
	WritePaneArchive    func(path string, contents map[string]string) error
}

var saveDeps = SaveDeps{
	FetchSessions:       tmux.FetchSessions,
	FetchWindows:        tmux.FetchWindows,
	FetchPanes:          tmux.FetchPanes,
	CapturePaneContents: tmux.CapturePaneContents,
	ClientInfo:          tmux.ClientSessionInfo,
	WritePaneArchive:    WritePaneArchive,
}

// Save orchestrates a full session save and emits ProgressEvents on the
// returned channel. The channel is closed after a Done event is sent.
// The provided context cancels the background goroutine if the consumer stops
// draining the channel, preventing a goroutine leak on a buffered-channel
// blocking send.
func Save(ctx context.Context, cfg Config) <-chan ProgressEvent {
	ch := make(chan ProgressEvent, 32)
	go func() {
		defer close(ch)
		if err := runSave(ctx, cfg, ch); err != nil {
			sendProgress(ctx, ch, ProgressEvent{Kind: ProgressError, Done: true, Err: err})
		}
	}()
	return ch
}

// sendProgress sends ev on ch unless ctx is cancelled first. It returns false
// when the send was abandoned because the context was done, allowing callers
// to stop work instead of blocking forever on an undrained channel.
func sendProgress(ctx context.Context, ch chan<- ProgressEvent, ev ProgressEvent) bool {
	select {
	case ch <- ev:
		return true
	case <-ctx.Done():
		return false
	}
}

// windowKey names a window by its session and index.
type windowKey struct {
	session   string
	windowIdx int
}

// saveRun carries the state shared by the phases of one save: the tmux
// surface, the discovered server state grouped for lookup, and the progress
// counters.
type saveRun struct {
	ctx  context.Context
	cfg  Config
	ch   chan<- ProgressEvent
	deps SaveDeps

	sessions         []tmux.Session
	windowsBySession map[string][]tmux.Window
	panesByWindow    map[windowKey][]tmux.Pane
	panesBySession   map[string][]tmux.Pane
	// popupsByWindow holds the pane indexes of this tool's own popup, a
	// floating pane that is not part of the user's layout.
	popupsByWindow map[windowKey]map[int]bool

	total int
	step  int
}

// emit sends a progress line at the run's current step. It returns false
// when the context was cancelled before the send completed.
func (r *saveRun) emit(kind ProgressKind, id, message string) bool {
	return sendProgress(r.ctx, r.ch, ProgressEvent{Step: r.step, Total: r.total, Message: message, Kind: kind, ID: id})
}

func runSave(ctx context.Context, cfg Config, ch chan<- ProgressEvent) error {
	r := &saveRun{ctx: ctx, cfg: cfg, ch: ch, deps: saveDeps}
	if err := r.discover(); err != nil {
		return err
	}
	if !r.emit(ProgressInfo, "", "discovering sessions...") {
		return ctx.Err()
	}

	saveFile, paneContents, err := r.buildSaveFile()
	if err != nil {
		return err
	}
	jsonPath, err := r.write(saveFile, paneContents)
	if err != nil {
		return err
	}

	sendProgress(ctx, ch, ProgressEvent{
		Step:    r.total,
		Total:   r.total,
		Message: fmt.Sprintf("saved %d session(s) to %s", len(r.sessions), jsonPath),
		Kind:    ProgressInfo,
		Done:    true,
	})
	return nil
}

// discover fetches the server state, groups it by session and window, and
// works out how many progress steps the save has.
func (r *saveRun) discover() error {
	sessionSnap, err := r.deps.FetchSessions(r.cfg.SocketPath)
	if err != nil {
		return fmt.Errorf("fetching sessions: %w", err)
	}
	windowSnap, err := r.deps.FetchWindows(r.cfg.SocketPath)
	if err != nil {
		return fmt.Errorf("fetching windows: %w", err)
	}
	paneSnap, err := r.deps.FetchPanes(r.cfg.SocketPath)
	if err != nil {
		return fmt.Errorf("fetching panes: %w", err)
	}

	r.sessions = sessionSnap.Sessions
	r.windowsBySession = make(map[string][]tmux.Window, len(r.sessions))
	for _, w := range windowSnap.Windows {
		r.windowsBySession[w.Session] = append(r.windowsBySession[w.Session], w)
	}

	r.panesByWindow = make(map[windowKey][]tmux.Pane)
	r.panesBySession = make(map[string][]tmux.Pane, len(r.sessions))
	r.popupsByWindow = make(map[windowKey]map[int]bool)
	nPanes := 0
	for _, p := range paneSnap.Panes {
		key := windowKey{session: p.Session, windowIdx: p.WindowIdx}
		if p.Popup {
			if r.popupsByWindow[key] == nil {
				r.popupsByWindow[key] = make(map[int]bool)
			}
			r.popupsByWindow[key][p.Index] = true
			continue
		}
		r.panesByWindow[key] = append(r.panesByWindow[key], p)
		r.panesBySession[p.Session] = append(r.panesBySession[p.Session], p)
		nPanes++
	}

	r.total = len(r.sessions) + len(windowSnap.Windows)
	if r.cfg.CapturePaneContents {
		r.total += nPanes
	}
	r.total++ // write json
	if r.cfg.CapturePaneContents {
		r.total++ // write archive
	}
	if r.cfg.Name == "" {
		r.total++ // update last symlink
	}
	return nil
}

// buildSaveFile walks the sessions depth-first, recording each one's windows
// and, when asked, capturing its panes' contents.
func (r *saveRun) buildSaveFile() (*SaveFile, map[string]string, error) {
	clientSess, clientLastSess := r.deps.ClientInfo(r.cfg.SocketPath, r.cfg.ClientID)
	saveFile := &SaveFile{
		Version:           currentVersion,
		Timestamp:         time.Now(),
		Name:              r.cfg.Name,
		Kind:              normalizeSaveKind(r.cfg.Kind),
		HasPaneContents:   r.cfg.CapturePaneContents,
		ClientSession:     clientSess,
		ClientLastSession: clientLastSess,
	}
	paneContents := map[string]string{}

	for _, s := range r.sessions {
		r.step++
		if !r.emit(ProgressSession, s.Name, fmt.Sprintf("saving session %s...", s.Name)) {
			return nil, nil, r.ctx.Err()
		}
		sess := Session{
			Name:     s.Name,
			Path:     s.Path,
			Created:  parseCreated(s),
			Attached: s.Attached,
		}
		if wins := r.windowsBySession[s.Name]; len(wins) > 0 {
			var winIDs []string
			sess.Windows, winIDs = r.saveWindows(s.Name, wins)
			r.step += len(wins)
			if !r.emit(ProgressWindow, s.Name, fmt.Sprintf("saving windows for session %s: %s", s.Name, strings.Join(winIDs, " "))) {
				return nil, nil, r.ctx.Err()
			}
		}
		if panes := r.panesBySession[s.Name]; r.cfg.CapturePaneContents && len(panes) > 0 {
			paneIDs, err := r.capturePanes(panes, paneContents)
			if err != nil {
				return nil, nil, err
			}
			r.step += len(panes)
			if !r.emit(ProgressPane, s.Name, fmt.Sprintf("capturing panes for session %s: %s", s.Name, strings.Join(paneIDs, " "))) {
				return nil, nil, r.ctx.Err()
			}
		}
		saveFile.Sessions = append(saveFile.Sessions, sess)
	}
	return saveFile, paneContents, nil
}

// saveWindows records the windows of one session with their panes, and
// returns their display ids for the progress line.
func (r *saveRun) saveWindows(session string, wins []tmux.Window) ([]Window, []string) {
	saved := make([]Window, 0, len(wins))
	ids := make([]string, 0, len(wins))
	for _, w := range wins {
		ids = append(ids, fmt.Sprintf("%s:%d", session, w.Index))
		key := windowKey{session: session, windowIdx: w.Index}
		var panes []Pane
		for _, p := range r.panesByWindow[key] {
			panes = append(panes, Pane{
				Index:      p.Index,
				WorkingDir: p.Path,
				Title:      p.Title,
				Command:    p.Command,
				Width:      p.Width,
				Height:     p.Height,
				Active:     p.Active,
				Floating:   p.Floating,
			})
		}
		saved = append(saved, Window{
			Index:  w.Index,
			Name:   w.Name,
			Layout: dropLayoutPanes(selectableLayout(w.Layout), r.popupsByWindow[key]),
			Active: w.Active,
			Panes:  panes,
		})
	}
	return saved, ids
}

// capturePanes stores the contents of each pane under its archive entry name
// and returns the panes' display ids for the progress line.
func (r *saveRun) capturePanes(panes []tmux.Pane, contents map[string]string) ([]string, error) {
	ids := make([]string, 0, len(panes))
	for _, p := range panes {
		ids = append(ids, p.ID)
		// p.ID is "session:window.pane", which tmux cannot resolve when the
		// session name holds ":" or "."; it stays the archive key, the pane
		// id is the target.
		target := p.PaneID
		if target == "" {
			target = p.ID
		}
		content, err := r.deps.CapturePaneContents(r.cfg.SocketPath, target)
		if err != nil {
			return nil, fmt.Errorf("capturing pane %s: %w", p.ID, err)
		}
		contents[paneArchiveEntry(p.ID)] = strings.TrimRight(content, "\n") + "\n"
	}
	return ids, nil
}

// write publishes the save: the pane archive first, then the JSON file, then
// the "last" pointer. A save that fails before the JSON is written leaves no
// archive behind.
func (r *saveRun) write(saveFile *SaveFile, paneContents map[string]string) (string, error) {
	jsonPath := savePath(r.cfg.SaveDir, r.cfg.Name)
	published := false
	defer func() {
		if !published {
			_ = os.Remove(paneArchivePath(jsonPath))
		}
	}()

	if r.cfg.CapturePaneContents {
		archivePath := paneArchivePath(jsonPath)
		r.step++
		if !r.emit(ProgressInfo, "", fmt.Sprintf("writing pane archive %s", archivePath)) {
			return "", r.ctx.Err()
		}
		if err := r.deps.WritePaneArchive(archivePath, paneContents); err != nil {
			return "", fmt.Errorf("writing pane archive: %w", err)
		}
	}

	r.step++
	if !r.emit(ProgressInfo, "", fmt.Sprintf("writing %s", jsonPath)) {
		return "", r.ctx.Err()
	}
	if err := WriteSaveFile(jsonPath, saveFile); err != nil {
		return "", fmt.Errorf("writing save file: %w", err)
	}
	published = true

	if shouldUpdateLast(r.cfg) {
		r.step++
		if !r.emit(ProgressInfo, "", "updating last symlink") {
			return "", r.ctx.Err()
		}
		if err := updateLastSymlink(r.cfg.SaveDir, filepath.Base(jsonPath)); err != nil {
			return "", fmt.Errorf("updating last symlink: %w", err)
		}
	}
	return jsonPath, nil
}

// parseCreated returns the session creation timestamp.
// tmux.Session does not currently expose the raw Created string from the
// gotmux layer — wiring that value is left for a future task. For now we
// return 0; the restore flow does not depend on this field.
func parseCreated(_ tmux.Session) int64 {
	return 0
}

func normalizeSaveKind(kind SaveKind) SaveKind {
	if kind == SaveKindAuto {
		return SaveKindAuto
	}
	return SaveKindManual
}

func shouldUpdateLast(cfg Config) bool {
	return normalizeSaveKind(cfg.Kind) == SaveKindAuto || cfg.Name == ""
}
