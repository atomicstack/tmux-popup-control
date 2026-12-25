package resurrect

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/atomicstack/tmux-popup-control/internal/shquote"
	"github.com/atomicstack/tmux-popup-control/internal/tmux"
)

type RestoreDeps struct {
	CreateSession         func(tmux.SessionSpec) (string, error)
	CreateWindow          func(tmux.WindowSpec) error
	RenameWindow          func(socketPath, target, newName string) error
	SplitPane             func(tmux.PaneSpec) error
	SelectLayoutTarget    func(socketPath, target, layout string) error
	RespawnPane           func(tmux.PaneSpec) error
	WaitFor               func(ctx context.Context, socketPath, channel string) error
	SelectPane            func(socketPath, target string) error
	SelectWindow          func(socketPath, target string) error
	SwitchClient          func(socketPath, clientID, target string) error
	ExistingSessions      func(socketPath string) (tmux.SessionSnapshot, error)
	DefaultCommand        func(socketPath string) string
	ExistingWindowIndices func(socketPath, sessionName string) (map[int]bool, error)
	SessionOptionNames    func(socketPath, session string) ([]string, error)
	SetSessionOption      func(socketPath, session, option, value string) error
}

var restoreDeps = RestoreDeps{
	CreateSession:      tmux.CreateSession,
	CreateWindow:       tmux.CreateWindow,
	RenameWindow:       tmux.RenameWindow,
	SplitPane:          tmux.SplitPane,
	SelectLayoutTarget: tmux.SelectLayoutTarget,
	RespawnPane:        tmux.RespawnPane,
	WaitFor: func(ctx context.Context, socketPath, channel string) error {
		return tmux.WaitFor(ctx, socketPath, channel, replayWaitTimeout)
	},
	SelectPane:            tmux.SelectPaneByPosition,
	SelectWindow:          tmux.SelectWindow,
	SwitchClient:          tmux.SwitchClient,
	ExistingSessions:      tmux.FetchSessions,
	DefaultCommand:        tmux.DefaultCommand,
	ExistingWindowIndices: tmux.WindowIndices,
	SessionOptionNames:    tmux.SessionOptionNames,
	SetSessionOption:      tmux.SetSessionOption,
}

// replayWaitTimeout bounds how long the restore waits for a single pane's
// content-replay channel to be signaled. Once tmux is draining pane PTYs
// normally (see the no-output flow-control change), a `cat` of saved
// scrollback signals in well under a second; this generous ceiling exists only
// so a pane whose replay died never wedges the whole restore — it fails with a
// clear error instead of blocking forever.
const replayWaitTimeout = 30 * time.Second

// restoreMarkerKey is the session option a restore sets on every session it
// creates or merges into. A session carrying it — or one of the per-snapshot
// variants older builds wrote, which share it as a prefix — is skipped by any
// later restore: consecutive snapshots share most of their windows, so merging
// another one into an already-restored session duplicates them.
const restoreMarkerKey = "@tmux-popup-control-session-restored"

// sessionRestored reports whether a restore already populated the session.
func (r *restoreRun) sessionRestored(session string) (bool, error) {
	names, err := r.deps.SessionOptionNames(r.cfg.SocketPath, session)
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(names, func(name string) bool {
		return strings.HasPrefix(name, restoreMarkerKey)
	}), nil
}

// popupCommand is pane_current_command for this binary; tmux truncates it to
// the 15 characters the kernel keeps.
const popupCommand = "tmux-popup-cont"

// dropSavedPopups removes the popup panes captured by saves made before the
// popup tagged its own pane: tmux opens display-popup as a floating pane, so
// such a save recorded the popup as part of the window it floated over.
func dropSavedPopups(sf *SaveFile) {
	for si := range sf.Sessions {
		for wi := range sf.Sessions[si].Windows {
			win := &sf.Sessions[si].Windows[wi]
			dropped := make(map[int]bool)
			win.Panes = slices.DeleteFunc(win.Panes, func(p Pane) bool {
				if p.Floating && strings.HasPrefix(p.Command, popupCommand) {
					dropped[p.Index] = true
					return true
				}
				return false
			})
			win.Layout = dropLayoutPanes(win.Layout, dropped)
		}
	}
}

// Restore orchestrates a full session restore and emits ProgressEvents on the
// returned channel. The channel is closed after a Done event is sent.
// The provided context cancels the background goroutine if the consumer stops
// draining the channel, preventing a goroutine leak on a buffered-channel
// blocking send.
func Restore(ctx context.Context, cfg Config, file string) <-chan ProgressEvent {
	ch := make(chan ProgressEvent, 32)
	go func() {
		defer close(ch)
		if err := runRestore(ctx, cfg, file, ch); err != nil {
			sendProgress(ctx, ch, ProgressEvent{Kind: ProgressError, Done: true, Err: err})
		}
	}()
	return ch
}

// paneStartupCommand builds the startup command for a pane that has saved
// content. The command prints the saved scrollback then execs into the shell.
// Both contentPath and defaultCmd are shell-quoted to prevent injection when
// tmux passes the string to /bin/sh -c.
func paneStartupCommand(contentPath, readyChannel, defaultCmd, tmuxCommand, socketPath string) string {
	cmd := shquote.JoinCommand("cat", contentPath)
	if strings.TrimSpace(readyChannel) != "" {
		args := []string{tmuxCommand}
		if strings.TrimSpace(socketPath) != "" {
			args = append(args, "-S", socketPath)
		}
		args = append(args, "wait-for", "-S", readyChannel)
		cmd += "; " + shquote.JoinCommand(args...)
	}
	return cmd + fmt.Sprintf("; exec %s", shquote.Quote(defaultCmd))
}

func tmuxCommandPath() string {
	path, err := exec.LookPath("tmux")
	if err != nil {
		return "tmux"
	}
	return path
}

// replayChannelPrefix starts every pane-replay wait-for channel; the rest is
// the pane's saved target (session:window.pane).
const replayChannelPrefix = "tmux-popup-control-pane-restored-"

func paneReplayWaitChannel(sessName string, winIdx, paneIdx int) string {
	return fmt.Sprintf("%s%s:%d.%d", replayChannelPrefix, sessName, winIdx, paneIdx)
}

// restoreRun carries the cross-cutting state shared by the per-session restore
// helpers: the cancellation context, configuration, the progress channel, the
// precomputed total, the pane-content lookup, and a running step counter.
type restoreRun struct {
	// targets maps a session name to its tmux id ($N). tmux allows ":" and
	// "." in a session name, and an empty name, so "name:index" cannot
	// address a window: every command targets the id instead.
	targets       map[string]string
	pendingReplay map[string]bool
	// deps is the tmux surface this run uses, taken once when it starts.
	deps          RestoreDeps
	ctx           context.Context
	cfg           Config
	ch            chan<- ProgressEvent
	total         int
	step          int
	lookupPaneCmd func(sessName string, winIdx, paneIdx int) string
}

// awaitPendingReplays gives every pane replay not yet confirmed finished one
// bounded wait, sharing a single replayWaitTimeout. A replay still running
// after that was already reported as a warning, so the outcome is not an
// error: a second timeout must not turn a finished restore into a failure.
// Only waits that were never attempted or never returned stay pending, so
// calling this twice costs nothing the second time.
func (r *restoreRun) awaitPendingReplays() {
	if len(r.pendingReplay) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.ctx), replayWaitTimeout)
	defer cancel()
	for channel := range r.pendingReplay {
		_ = r.deps.WaitFor(ctx, r.cfg.SocketPath, channel)
		delete(r.pendingReplay, channel)
	}
}

// windowTarget is the tmux target of the window at index in the named
// session, by session id when the id is known.
func (r *restoreRun) windowTarget(session string, index int) string {
	return fmt.Sprintf("%s:%d", r.sessionTarget(session), index)
}

// sessionTarget is the tmux target of the named session: its id when known,
// otherwise the name.
func (r *restoreRun) sessionTarget(session string) string {
	if id := r.targets[session]; id != "" {
		return id
	}
	return session
}

// emit sends a progress event, advancing through the run. It returns false when
// the context was cancelled before the send completed so callers can abort.
func (r *restoreRun) emit(ev ProgressEvent) bool {
	ev.Total = r.total
	return sendProgress(r.ctx, r.ch, ev)
}

func runRestore(ctx context.Context, cfg Config, file string, ch chan<- ProgressEvent) (restoreErr error) {
	// ── Phase 1: discovery ───────────────────────────────────────────────────

	sf, err := ReadSaveFile(file)
	if err != nil {
		return fmt.Errorf("reading save file: %w", err)
	}
	dropSavedPopups(sf)

	deps := restoreDeps
	contentDir, lookupPaneCmd, err := preparePaneContent(cfg, file, deps.DefaultCommand)
	if err != nil {
		return err
	}

	if contentDir != "" {
		defer os.RemoveAll(contentDir)
	}

	// fetch existing sessions to detect conflicts
	existingSnap, err := deps.ExistingSessions(cfg.SocketPath)
	if err != nil {
		return fmt.Errorf("fetching existing sessions: %w", err)
	}
	existingNames := make(map[string]bool, len(existingSnap.Sessions))
	targets := make(map[string]string, len(existingSnap.Sessions)+len(sf.Sessions))
	for _, s := range existingSnap.Sessions {
		existingNames[s.Name] = true
		if s.ID != "" {
			targets[s.Name] = s.ID
		}
	}

	run := &restoreRun{
		pendingReplay: make(map[string]bool),
		targets:       targets,
		deps:          deps,
		ctx:           ctx,
		cfg:           cfg,
		ch:            ch,
		total:         computeRestoreTotal(sf),
		lookupPaneCmd: lookupPaneCmd,
	}

	// A later tmux operation may fail after earlier pane replays started.
	// Finish those reads before removing their content or publishing Done.
	defer run.awaitPendingReplays()

	if !run.emit(ProgressEvent{
		Step:    0,
		Message: fmt.Sprintf("restoring %d session(s) from %s", len(sf.Sessions), file),
		Kind:    ProgressInfo,
	}) {
		return ctx.Err()
	}

	// ── Phase 2: restore (depth-first, grouped messages) ────────────────────

	for _, sess := range sf.Sessions {
		if err := run.restoreSession(sess, existingNames[sess.Name]); err != nil {
			return err
		}
	}

	// A replay reported as still running during finalization gets one more
	// bounded wait here, before the client switches to it and before its
	// content file goes away.
	run.awaitPendingReplays()

	if err := run.switchClient(sf); err != nil {
		return err
	}

	if contentDir != "" {
		_ = os.RemoveAll(contentDir)
	}

	// done
	run.emit(ProgressEvent{
		Step:    run.total,
		Message: fmt.Sprintf("restored %d session(s)", len(sf.Sessions)),
		Kind:    ProgressSuccess,
		Done:    true,
	})
	return nil
}

// preparePaneContent extracts the companion pane archive (if present) into a
// temp dir and returns that dir plus a lookup closure that yields the startup
// command for a pane with saved content (empty string when there is none).
// The returned contentDir is "" when no archive exists.
func preparePaneContent(cfg Config, file string, defaultCommand func(socketPath string) string) (string, func(string, int, int) string, error) {
	archivePath := paneArchivePath(file)
	if _, err := os.Stat(archivePath); err != nil {
		// no archive: lookup always returns empty.
		return "", func(string, int, int) string { return "" }, nil
	}

	contentDir, err := os.MkdirTemp("", "tmux-restore-*")
	if err != nil {
		return "", nil, fmt.Errorf("creating temp dir: %w", err)
	}
	if err := ExtractPaneArchive(archivePath, contentDir); err != nil {
		_ = os.RemoveAll(contentDir)
		return "", nil, fmt.Errorf("extracting pane archive: %w", err)
	}

	defaultCmd := defaultCommand(cfg.SocketPath)
	tmuxCmd := tmuxCommandPath()

	lookup := func(sessName string, winIdx, paneIdx int) string {
		paneKey := fmt.Sprintf("%s:%d.%d", sessName, winIdx, paneIdx)
		// Archives written before entry names were escaped use the key as is.
		for _, entry := range []string{paneArchiveEntry(paneKey), paneKey} {
			path := filepath.Join(contentDir, entry)
			if info, statErr := os.Stat(path); statErr == nil && info.Mode().IsRegular() {
				return paneStartupCommand(path, paneReplayWaitChannel(sessName, winIdx, paneIdx), defaultCmd, tmuxCmd, cfg.SocketPath)
			}
		}
		return ""
	}
	return contentDir, lookup, nil
}

// restoreSession restores (or merges, or skips) a single saved session,
// emitting the same progress-event sequence as the original monolithic loop.
func (r *restoreRun) restoreSession(sess Session, merge bool) error {
	// indexMap translates saved window indices to actual target indices. For
	// new sessions, indices are used as-is. For merges, saved windows are
	// appended after the highest existing index.
	indexMap, skipped, err := r.createOrMergeSession(sess, merge)
	if err != nil || skipped {
		return err
	}

	replayWaitChannels, err := r.restoreWindows(sess, indexMap, merge)
	if err != nil {
		return err
	}

	paneChannels, err := r.splitPanes(sess, indexMap)
	if err != nil {
		return err
	}
	replayWaitChannels = append(replayWaitChannels, paneChannels...)

	return r.finalizeSession(sess, indexMap, replayWaitChannels)
}

// createOrMergeSession handles the session-creation / merge / skip header. It
// returns the window index map, whether the session was skipped (already
// restored), and any error.
func (r *restoreRun) createOrMergeSession(sess Session, merge bool) (map[int]int, bool, error) {
	indexMap := make(map[int]int, len(sess.Windows))

	if !merge {
		for _, win := range sess.Windows {
			indexMap[win.Index] = win.Index
		}

		r.step++
		if !r.emit(ProgressEvent{
			Step:    r.step,
			Message: fmt.Sprintf("restoring session %s...", sess.Name),
			Kind:    ProgressSession,
			ID:      sess.Name,
		}) {
			return nil, false, r.ctx.Err()
		}
		// create the session with $HOME as the working directory so that new
		// windows inherit the correct default. we must pass -c explicitly
		// because tmux otherwise inherits the cwd of whatever process
		// (control-mode client, popup, etc.) sends the new-session command.
		sessionDir := os.Getenv("HOME")
		var firstWindowIndex *int
		if len(sess.Windows) > 0 {
			firstWindowIndex = &sess.Windows[0].Index
		}
		sessionID, err := r.deps.CreateSession(tmux.SessionSpec{
			FirstWindowIndex: firstWindowIndex,
			SocketPath:       r.cfg.SocketPath,
			Name:             sess.Name,
			Dir:              sessionDir,
		})
		if err != nil {
			return nil, false, fmt.Errorf("creating session %s: %w", sess.Name, err)
		}
		if sessionID != "" {
			r.targets[sess.Name] = sessionID
		}

		// the first pane is auto-created with the session; respawn it in the
		// correct working directory with any startup command. this avoids
		// polluting session_path with a pane-specific dir.
		if len(sess.Windows) > 0 && len(sess.Windows[0].Panes) > 0 {
			p0 := sess.Windows[0].Panes[0]
			paneCmd := r.lookupPaneCmd(sess.Name, sess.Windows[0].Index, p0.Index)
			if p0.WorkingDir != "" || paneCmd != "" {
				paneTarget := fmt.Sprintf("%s:%d", sess.Name, sess.Windows[0].Index)
				if err := r.deps.RespawnPane(tmux.PaneSpec{
					SocketPath: r.cfg.SocketPath,
					Target:     r.windowTarget(sess.Name, sess.Windows[0].Index),
					Dir:        p0.WorkingDir,
					Command:    paneCmd,
				}); err != nil {
					return nil, false, fmt.Errorf("respawning pane %s: %w", paneTarget, err)
				}
			}
		}
		if len(sess.Windows) > 0 && len(sess.Windows[0].Panes) > 0 {
			win := sess.Windows[0]
			if r.lookupPaneCmd(sess.Name, win.Index, win.Panes[0].Index) != "" {
				r.pendingReplay[paneReplayWaitChannel(sess.Name, win.Index, win.Panes[0].Index)] = true
			}
		}
		return indexMap, false, nil
	}

	// merge path: idempotency — skip a session an earlier restore populated.
	restored, err := r.sessionRestored(r.sessionTarget(sess.Name))
	if err != nil {
		return nil, false, fmt.Errorf("checking restore marker for session %s: %w", sess.Name, err)
	}
	if restored {
		r.step += sessionStepCount(sess)
		if !r.emit(ProgressEvent{
			Step:    r.step,
			Message: fmt.Sprintf("skipping session %s (already restored)", sess.Name),
			Kind:    ProgressInfo,
			ID:      sess.Name,
		}) {
			return nil, true, r.ctx.Err()
		}
		return nil, true, nil
	}

	existingIndices, err := r.deps.ExistingWindowIndices(r.cfg.SocketPath, r.sessionTarget(sess.Name))
	if err != nil {
		return nil, false, fmt.Errorf("listing windows for session %s: %w", sess.Name, err)
	}
	maxIdx := -1
	for idx := range existingIndices {
		if idx > maxIdx {
			maxIdx = idx
		}
	}
	nextIdx := maxIdx + 1
	for _, win := range sess.Windows {
		indexMap[win.Index] = nextIdx
		nextIdx++
	}

	r.step++
	if !r.emit(ProgressEvent{
		Step:    r.step,
		Message: fmt.Sprintf("merging into session %s...", sess.Name),
		Kind:    ProgressSession,
		ID:      sess.Name,
	}) {
		return nil, false, r.ctx.Err()
	}
	return indexMap, false, nil
}

// restoreWindows creates (or renames) the windows for a session and returns the
// pane-replay wait channels accumulated from the first pane of each window.
func (r *restoreRun) restoreWindows(sess Session, indexMap map[int]int, merge bool) ([]string, error) {
	var replayWaitChannels []string
	var winIDs []string
	for winPosition, win := range sess.Windows {
		targetIdx := indexMap[win.Index]
		winTarget := fmt.Sprintf("%s:%d", sess.Name, targetIdx)
		winIDs = append(winIDs, winTarget)

		if !merge && winPosition == 0 {
			if len(win.Panes) > 0 && r.lookupPaneCmd(sess.Name, win.Index, win.Panes[0].Index) != "" {
				replayWaitChannels = append(replayWaitChannels, paneReplayWaitChannel(sess.Name, win.Index, win.Panes[0].Index))
			}
			// first window of a new session is auto-created; rename it
			if err := r.deps.RenameWindow(r.cfg.SocketPath, r.windowTarget(sess.Name, targetIdx), win.Name); err != nil {
				return nil, fmt.Errorf("renaming window %s: %w", winTarget, err)
			}
		} else {
			winDir := ""
			winCmd := ""
			if len(win.Panes) > 0 {
				winDir = win.Panes[0].WorkingDir
				winCmd = r.lookupPaneCmd(sess.Name, win.Index, win.Panes[0].Index)
				if winCmd != "" {
					replayWaitChannels = append(replayWaitChannels, paneReplayWaitChannel(sess.Name, win.Index, win.Panes[0].Index))
				}
			}
			if err := r.deps.CreateWindow(tmux.WindowSpec{
				SocketPath: r.cfg.SocketPath,
				Session:    r.sessionTarget(sess.Name),
				Index:      targetIdx,
				Name:       win.Name,
				Dir:        winDir,
				Command:    winCmd,
			}); err != nil {
				return nil, fmt.Errorf("creating window %s: %w", winTarget, err)
			}
			if winCmd != "" {
				r.pendingReplay[paneReplayWaitChannel(sess.Name, win.Index, win.Panes[0].Index)] = true
			}
		}
	}
	if len(winIDs) > 0 {
		r.step += len(winIDs)
		if !r.emit(ProgressEvent{
			Step:    r.step,
			Message: fmt.Sprintf("restoring windows for session %s: %s", sess.Name, strings.Join(winIDs, " ")),
			Kind:    ProgressWindow,
		}) {
			return nil, r.ctx.Err()
		}
	}
	return replayWaitChannels, nil
}

// splitPanes creates the non-first panes for each window via split-window and
// returns the pane-replay wait channels for panes with saved content.
func (r *restoreRun) splitPanes(sess Session, indexMap map[int]int) ([]string, error) {
	var replayWaitChannels []string
	var paneIDs []string
	for _, win := range sess.Windows {
		targetIdx := indexMap[win.Index]
		for panePosition, pane := range win.Panes {
			if panePosition == 0 {
				continue
			}
			paneTarget := fmt.Sprintf("%s:%d", sess.Name, targetIdx)
			paneCmd := r.lookupPaneCmd(sess.Name, win.Index, pane.Index)
			if paneCmd != "" {
				replayWaitChannels = append(replayWaitChannels, paneReplayWaitChannel(sess.Name, win.Index, pane.Index))
			}
			if err := r.deps.SplitPane(tmux.PaneSpec{
				SocketPath: r.cfg.SocketPath,
				Target:     r.windowTarget(sess.Name, targetIdx),
				Append:     true,
				Dir:        pane.WorkingDir,
				Command:    paneCmd,
			}); err != nil {
				return nil, fmt.Errorf("splitting pane %s.%d: %w", paneTarget, pane.Index, err)
			}
			if paneCmd != "" {
				r.pendingReplay[paneReplayWaitChannel(sess.Name, win.Index, pane.Index)] = true
			}
			paneIDs = append(paneIDs, fmt.Sprintf("%s.%d", paneTarget, pane.Index))
		}
	}
	if len(paneIDs) > 0 {
		r.step += len(paneIDs)
		if !r.emit(ProgressEvent{
			Step:    r.step,
			Message: fmt.Sprintf("splitting panes for session %s: %s", sess.Name, strings.Join(paneIDs, " ")),
			Kind:    ProgressPane,
		}) {
			return nil, r.ctx.Err()
		}
	}
	return replayWaitChannels, nil
}

// finalizeSession applies layouts, waits for pane replays, selects active panes
// and the active window, emits the finalize event, and records the idempotency
// marker.
func (r *restoreRun) finalizeSession(sess Session, indexMap map[int]int, replayWaitChannels []string) error {
	for _, win := range sess.Windows {
		targetIdx := indexMap[win.Index]
		winTarget := fmt.Sprintf("%s:%d", sess.Name, targetIdx)
		r.step++
		if err := r.deps.SelectLayoutTarget(r.cfg.SocketPath, r.windowTarget(sess.Name, targetIdx), selectableLayout(win.Layout)); err != nil {
			// The panes already exist; a layout tmux cannot apply (for
			// example a v1 layout saved before floating panes were
			// recorded, whose cell count no longer matches) should not
			// abandon the rest of the restore.
			if !r.emit(ProgressEvent{
				Step:    r.step,
				Message: fmt.Sprintf("could not apply layout for %s, keeping the default arrangement: %v", winTarget, err),
				Kind:    ProgressError,
				ID:      sess.Name,
			}) {
				return r.ctx.Err()
			}
		}
	}

	for _, channel := range replayWaitChannels {
		err := r.deps.WaitFor(r.ctx, r.cfg.SocketPath, channel)
		if err == nil {
			delete(r.pendingReplay, channel)
			continue
		}
		if r.ctx.Err() != nil {
			return fmt.Errorf("waiting for pane replay %s: %w", channel, err)
		}
		// Saved scrollback is cosmetic. A replay that has not finished (a
		// server too slow to ingest a large pane within replayWaitTimeout,
		// or a pane whose cat died before signalling) must not abandon this
		// session's finalization or the sessions still to come. The channel
		// stays pending so the final cleanup gives it one more bounded wait
		// before the content files are removed.
		pane := strings.TrimPrefix(channel, replayChannelPrefix)
		message := fmt.Sprintf("could not wait for pane %s to replay its saved content (%v), continuing without it", pane, err)
		if errors.Is(err, context.DeadlineExceeded) {
			message = fmt.Sprintf("pane %s is still replaying its saved content after %s, continuing without it", pane, replayWaitTimeout)
		}
		if !r.emit(ProgressEvent{
			Step:    r.step,
			Message: message,
			Kind:    ProgressError,
			ID:      sess.Name,
		}) {
			return r.ctx.Err()
		}
	}

	for _, win := range sess.Windows {
		targetIdx := indexMap[win.Index]
		activePaneIdx := 0
		for position, pane := range win.Panes {
			if pane.Active {
				activePaneIdx = position
				break
			}
		}
		paneTarget := fmt.Sprintf("%s:%d.%d", sess.Name, targetIdx, activePaneIdx)
		r.step++
		if err := r.deps.SelectPane(r.cfg.SocketPath, fmt.Sprintf("%s.%d", r.windowTarget(sess.Name, targetIdx), activePaneIdx)); err != nil {
			return fmt.Errorf("selecting active pane %s: %w", paneTarget, err)
		}
	}

	activeWindowIdx := 0
	if len(sess.Windows) > 0 {
		activeWindowIdx = sess.Windows[0].Index
	}
	for _, win := range sess.Windows {
		if win.Active {
			activeWindowIdx = win.Index
			break
		}
	}
	activeWindowTarget := fmt.Sprintf("%s:%d", sess.Name, indexMap[activeWindowIdx])
	r.step++
	if err := r.deps.SelectWindow(r.cfg.SocketPath, r.windowTarget(sess.Name, indexMap[activeWindowIdx])); err != nil {
		return fmt.Errorf("selecting active window %s: %w", activeWindowTarget, err)
	}

	if !r.emit(ProgressEvent{
		Step:    r.step,
		Message: fmt.Sprintf("finalizing session %s...", sess.Name),
		Kind:    ProgressInfo,
	}) {
		return r.ctx.Err()
	}

	// mark restored sessions so re-running the same restore is idempotent
	if err := r.deps.SetSessionOption(r.cfg.SocketPath, r.sessionTarget(sess.Name), restoreMarkerKey, "1"); err != nil {
		return fmt.Errorf("setting restore marker for session %s: %w", sess.Name, err)
	}
	return nil
}

// switchClient restores the saved client session and emits the final
// pre-done progress event.
func (r *restoreRun) switchClient(sf *SaveFile) error {
	r.step++
	if sf.ClientSession != "" {
		if err := r.deps.SwitchClient(r.cfg.SocketPath, r.cfg.ClientID, r.sessionTarget(sf.ClientSession)); err != nil {
			return fmt.Errorf("switching client to session %s: %w", sf.ClientSession, err)
		}
	}
	if !r.emit(ProgressEvent{
		Step:    r.step,
		Message: fmt.Sprintf("switched client to session %s", sf.ClientSession),
		Kind:    ProgressSuccess,
	}) {
		return r.ctx.Err()
	}
	return nil
}

// sessionStepCount returns the number of progress steps a single session
// contributes to a restore. It is the single source of truth shared by
// computeRestoreTotal and the skip-already-merged branch so the two can never
// drift out of lockstep.
//
// Per session the steps are:
//   - 1   create or skip the session
//   - per window: 1 create/rename window + 1 select-layout + one per non-first pane (split-window)
//   - per window: 1 select active pane
//   - 1   select active window
func sessionStepCount(sess Session) int {
	steps := 1 // create or skip session
	for _, win := range sess.Windows {
		steps++                           // create or rename window
		steps += max(len(win.Panes)-1, 0) // split-window
		steps++                           // select-layout
	}
	steps += len(sess.Windows) // select active pane per window
	steps++                    // select active window
	return steps
}

// computeRestoreTotal computes the total number of work units for a restore.
// Pane content restore is handled at creation time (via startup commands),
// so there are no separate send-pane-contents steps.
func computeRestoreTotal(sf *SaveFile) int {
	total := 0
	for _, sess := range sf.Sessions {
		total += sessionStepCount(sess)
	}

	total++ // switch client

	return total
}
