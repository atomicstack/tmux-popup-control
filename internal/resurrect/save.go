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
	QueryWindowOptions  func(socket string) (map[string]bool, error)
	ClientInfo          func(socket, clientID string) (clientSession, clientLastSession string)
	WritePaneArchive    func(path string, contents map[string]string) error
}

var saveDeps = SaveDeps{
	FetchSessions:       tmux.FetchSessions,
	FetchWindows:        tmux.FetchWindows,
	FetchPanes:          tmux.FetchPanes,
	CapturePaneContents: tmux.CapturePaneContents,
	QueryWindowOptions: func(string) (map[string]bool, error) {
		return map[string]bool{}, nil
	},
	ClientInfo:       tmux.ClientSessionInfo,
	WritePaneArchive: WritePaneArchive,
}

// with* helpers replace the package-level vars for the duration of a test and
// return a restore function.

func withFetchSessionsFn(fn func(string) (tmux.SessionSnapshot, error)) func() {
	orig := saveDeps.FetchSessions
	saveDeps.FetchSessions = fn
	return func() { saveDeps.FetchSessions = orig }
}

func withFetchWindowsFn(fn func(string) (tmux.WindowSnapshot, error)) func() {
	orig := saveDeps.FetchWindows
	saveDeps.FetchWindows = fn
	return func() { saveDeps.FetchWindows = orig }
}

func withFetchPanesFn(fn func(string) (tmux.PaneSnapshot, error)) func() {
	orig := saveDeps.FetchPanes
	saveDeps.FetchPanes = fn
	return func() { saveDeps.FetchPanes = orig }
}

func withWritePaneArchiveFn(fn func(path string, contents map[string]string) error) func() {
	orig := saveDeps.WritePaneArchive
	saveDeps.WritePaneArchive = fn
	return func() { saveDeps.WritePaneArchive = orig }
}

func withCapturePaneContentsFn(fn func(socket, target string) (string, error)) func() {
	orig := saveDeps.CapturePaneContents
	saveDeps.CapturePaneContents = fn
	return func() { saveDeps.CapturePaneContents = orig }
}

func withQueryWindowOptionsFn(fn func(string) (map[string]bool, error)) func() {
	orig := saveDeps.QueryWindowOptions
	saveDeps.QueryWindowOptions = fn
	return func() { saveDeps.QueryWindowOptions = orig }
}

func withClientInfoFn(fn func(string, string) (string, string)) func() {
	orig := saveDeps.ClientInfo
	saveDeps.ClientInfo = fn
	return func() { saveDeps.ClientInfo = orig }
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
			sendProgress(ctx, ch, ProgressEvent{Kind: "error", Done: true, Err: err})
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

func runSave(ctx context.Context, cfg Config, ch chan<- ProgressEvent) error {
	// ── Phase 1: discovery ───────────────────────────────────────────────────

	sessionSnap, err := saveDeps.FetchSessions(cfg.SocketPath)
	if err != nil {
		return fmt.Errorf("fetching sessions: %w", err)
	}

	windowSnap, err := saveDeps.FetchWindows(cfg.SocketPath)
	if err != nil {
		return fmt.Errorf("fetching windows: %w", err)
	}

	paneSnap, err := saveDeps.FetchPanes(cfg.SocketPath)
	if err != nil {
		return fmt.Errorf("fetching panes: %w", err)
	}

	nSessions := len(sessionSnap.Sessions)

	// group windows by session
	windowsBySession := make(map[string][]tmux.Window, nSessions)
	for _, w := range windowSnap.Windows {
		windowsBySession[w.Session] = append(windowsBySession[w.Session], w)
	}

	// group panes by session, then by window
	type sessionWindow struct {
		session   string
		windowIdx int
	}
	panesByWindow := make(map[sessionWindow][]tmux.Pane)
	panesBySession := make(map[string][]tmux.Pane, nSessions)
	popupsByWindow := make(map[sessionWindow]map[int]bool)
	for _, p := range paneSnap.Panes {
		key := sessionWindow{session: p.Session, windowIdx: p.WindowIdx}
		if p.Popup {
			// The popup is a floating pane in the current window; it is
			// this tool, not part of the user's layout.
			if popupsByWindow[key] == nil {
				popupsByWindow[key] = make(map[int]bool)
			}
			popupsByWindow[key][p.Index] = true
			continue
		}
		panesByWindow[key] = append(panesByWindow[key], p)
		panesBySession[p.Session] = append(panesBySession[p.Session], p)
	}

	nWindows := len(windowSnap.Windows)
	nPanes := 0
	for _, panes := range panesBySession {
		nPanes += len(panes)
	}

	total := nSessions + nWindows
	if cfg.CapturePaneContents {
		total += nPanes
	}
	total++ // write json
	if cfg.CapturePaneContents {
		total++ // write archive
	}
	if cfg.Name == "" {
		total++ // update last symlink
	}

	if !sendProgress(ctx, ch, ProgressEvent{
		Step:    0,
		Total:   total,
		Message: "discovering sessions...",
		Kind:    "info",
	}) {
		return ctx.Err()
	}

	// ── Phase 2: build session tree (depth-first) ───────────────────────────

	// optionally query window options
	autoRenameMap, err := saveDeps.QueryWindowOptions(cfg.SocketPath)
	if err != nil {
		autoRenameMap = map[string]bool{}
	}

	// client info
	clientSess, clientLastSess := saveDeps.ClientInfo(cfg.SocketPath, cfg.ClientID)

	step := 0
	now := time.Now()
	var saveFile SaveFile
	saveFile.Version = currentVersion
	saveFile.Timestamp = now
	saveFile.Name = cfg.Name
	saveFile.Kind = normalizeSaveKind(cfg.Kind)
	saveFile.HasPaneContents = cfg.CapturePaneContents
	saveFile.ClientSession = clientSess
	saveFile.ClientLastSession = clientLastSess

	paneContents := map[string]string{}

	for _, s := range sessionSnap.Sessions {
		step++
		if !sendProgress(ctx, ch, ProgressEvent{
			Step:    step,
			Total:   total,
			Message: fmt.Sprintf("saving session %s...", s.Name),
			Kind:    "session",
			ID:      s.Name,
		}) {
			return ctx.Err()
		}

		sess := Session{
			Name:     s.Name,
			Path:     s.Path,
			Created:  parseCreated(s),
			Attached: s.Attached,
		}

		// ── windows for this session ────────────────────────────────
		wins := windowsBySession[s.Name]
		if len(wins) > 0 {
			var winIDs []string
			for _, w := range wins {
				winIDs = append(winIDs, fmt.Sprintf("%s:%d", s.Name, w.Index))

				autoRename := autoRenameMap[w.InternalID]
				key := sessionWindow{session: s.Name, windowIdx: w.Index}
				var savedPanes []Pane
				for _, p := range panesByWindow[key] {
					savedPanes = append(savedPanes, Pane{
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
				sess.Windows = append(sess.Windows, Window{
					Index:           w.Index,
					Name:            w.Name,
					Layout:          dropLayoutPanes(selectableLayout(w.Layout), popupsByWindow[key]),
					Active:          w.Active,
					AutomaticRename: autoRename,
					Panes:           savedPanes,
				})
			}

			step += len(wins)
			if !sendProgress(ctx, ch, ProgressEvent{
				Step:    step,
				Total:   total,
				Message: fmt.Sprintf("saving windows for session %s: %s", s.Name, strings.Join(winIDs, " ")),
				Kind:    "window",
				ID:      s.Name,
			}) {
				return ctx.Err()
			}
		}

		// ── capture panes for this session ──────────────────────────
		if cfg.CapturePaneContents {
			panes := panesBySession[s.Name]
			if len(panes) > 0 {
				var paneIDs []string
				for _, p := range panes {
					paneIDs = append(paneIDs, p.ID)
					// p.ID is "session:window.pane", which tmux cannot
					// resolve when the session name holds ":" or ".";
					// it stays the archive key, the pane id is the target.
					target := p.PaneID
					if target == "" {
						target = p.ID
					}
					content, err := saveDeps.CapturePaneContents(cfg.SocketPath, target)
					if err != nil {
						return fmt.Errorf("capturing pane %s: %w", p.ID, err)
					}
					paneContents[paneArchiveEntry(p.ID)] = strings.TrimRight(content, "\n") + "\n"
				}

				step += len(panes)
				if !sendProgress(ctx, ch, ProgressEvent{
					Step:    step,
					Total:   total,
					Message: fmt.Sprintf("capturing panes for session %s: %s", s.Name, strings.Join(paneIDs, " ")),
					Kind:    "pane",
					ID:      s.Name,
				}) {
					return ctx.Err()
				}
			}
		}

		saveFile.Sessions = append(saveFile.Sessions, sess)
	}

	jsonPath := savePath(cfg.SaveDir, cfg.Name)
	published := false
	defer func() {
		if !published {
			_ = os.Remove(paneArchivePath(jsonPath))
		}
	}()

	// ── Phase 3: write pane archive ─────────────────────────────────────────

	if cfg.CapturePaneContents {
		archivePath := paneArchivePath(jsonPath)
		step++
		if !sendProgress(ctx, ch, ProgressEvent{
			Step:    step,
			Total:   total,
			Message: fmt.Sprintf("writing pane archive %s", archivePath),
			Kind:    "info",
		}) {
			return ctx.Err()
		}
		if err := saveDeps.WritePaneArchive(archivePath, paneContents); err != nil {
			return fmt.Errorf("writing pane archive: %w", err)
		}
	}

	// ── Phase 4: write JSON ─────────────────────────────────────────────────

	step++
	if !sendProgress(ctx, ch, ProgressEvent{
		Step:    step,
		Total:   total,
		Message: fmt.Sprintf("writing %s", jsonPath),
		Kind:    "info",
	}) {
		return ctx.Err()
	}
	if err := WriteSaveFile(jsonPath, &saveFile); err != nil {
		return fmt.Errorf("writing save file: %w", err)
	}

	published = true

	// ── Phase 5: update last symlink ────────────────────────────────────────

	if shouldUpdateLast(cfg) {
		step++
		if !sendProgress(ctx, ch, ProgressEvent{
			Step:    step,
			Total:   total,
			Message: "updating last symlink",
			Kind:    "info",
		}) {
			return ctx.Err()
		}
		if err := updateLastSymlink(cfg.SaveDir, filepath.Base(jsonPath)); err != nil {
			return fmt.Errorf("updating last symlink: %w", err)
		}
	}

	// ── Done ────────────────────────────────────────────────────────────────

	sendProgress(ctx, ch, ProgressEvent{
		Step:    total,
		Total:   total,
		Message: fmt.Sprintf("saved %d session(s) to %s", nSessions, jsonPath),
		Kind:    "info",
		Done:    true,
	})
	return nil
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
