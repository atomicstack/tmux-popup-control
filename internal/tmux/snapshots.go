package tmux

import (
	"context"
	"fmt"
	"strings"

	gotmux "github.com/atomicstack/gotmuxcc/gotmuxcc"
)

func FetchSessions(socketPath string) (SessionSnapshot, error) {
	return FetchSessionsContext(context.Background(), socketPath)
}

// FetchSessionsContext is the cancellable counterpart of FetchSessions.
func FetchSessionsContext(ctx context.Context, socketPath string) (SessionSnapshot, error) {
	if err := ctx.Err(); err != nil {
		return SessionSnapshot{}, err
	}

	client, err := newTmux(socketPath)
	if err != nil {
		return SessionSnapshot{}, err
	}

	sessions, err := client.ListSessionsContext(ctx)
	if err != nil {
		return SessionSnapshot{}, err
	}
	if len(sessions) == 0 {
		fallback, err := fetchSessionsFallback(ctx, socketPath)
		if err == nil {
			sessions = fallback
		}
	}
	if err := ctx.Err(); err != nil {
		return SessionSnapshot{}, err
	}
	// Only run the per-session label format command when the user has
	// configured a custom format — otherwise defaultLabelForSession produces
	// the same output as the built-in defaultSessionFormat without paying
	// for an extra control-mode round-trip on every poll cycle.
	customFormat := Option(socketPath, "TMUX_POPUP_CONTROL_SESSION_FORMAT", "@tmux-popup-control-session-format")
	var labelMap map[string]string
	if strings.TrimSpace(customFormat) != "" {
		labelMap = fetchSessionLabels(ctx, client, customFormat)
	}
	currentID, currentName, currentKnown := currentSession(ctx, client)
	realClients := realAttachedClients(ctx, client)
	includeCurrent := Option(socketPath, "TMUX_POPUP_CONTROL_SWITCH_CURRENT", "@tmux-popup-control-switch-current") != ""
	out := make([]Session, 0, len(sessions))
	for _, s := range sessions {
		label := labelMap[s.Name]
		if label == "" {
			label = defaultLabelForSession(s)
		}
		clients := realClients[s.Name]
		entry := Session{
			Name:     s.Name,
			ID:       s.Id,
			Label:    label,
			Path:     s.Path,
			Attached: len(clients) > 0,
			Clients:  clients,
			Current:  currentKnown && ((currentID != "" && s.Id == currentID) || (currentID == "" && s.Name == currentName)),
			Windows:  s.Windows,
		}
		out = append(out, entry)
	}
	return SessionSnapshot{Sessions: out, Current: currentName, IncludeCurrent: includeCurrent}, nil
}

func FetchWindows(socketPath string) (WindowSnapshot, error) {
	return FetchWindowsContext(context.Background(), socketPath)
}

// FetchWindowsContext is the cancellable counterpart of FetchWindows.
func FetchWindowsContext(ctx context.Context, socketPath string) (WindowSnapshot, error) {
	if err := ctx.Err(); err != nil {
		return WindowSnapshot{}, err
	}

	client, err := newTmux(socketPath)
	if err != nil {
		return WindowSnapshot{}, err
	}

	allWindows, err := client.ListAllWindowsContext(ctx)
	if err != nil {
		return WindowSnapshot{}, err
	}
	if err := ctx.Err(); err != nil {
		return WindowSnapshot{}, err
	}
	lines, err := fetchWindowLines(ctx, socketPath, client)
	if err != nil {
		lines = fallbackWindowLines(allWindows)
	}
	type windowLink struct {
		id, session string
		index       int
	}
	windowMap := make(map[windowLink]*gotmux.Window, len(allWindows))
	for _, w := range allWindows {
		session := w.Session
		if session == "" {
			session = firstSession(w)
		}
		windowMap[windowLink{w.Id, session, w.Index}] = w
	}
	currentSession := currentSessionName(ctx, client)
	includeCurrent := Option(socketPath, "TMUX_POPUP_CONTROL_SWITCH_CURRENT", "@tmux-popup-control-switch-current") != ""
	var snapshot WindowSnapshot
	snapshot.IncludeCurrent = includeCurrent
	snapshot.CurrentSession = currentSession
	for _, line := range lines {
		// The global window id is shared across links; session/index/active
		// belong to the link represented by this formatted row.
		session, idx := line.session, line.index
		w := windowMap[windowLink{line.windowID, session, idx}]
		if w == nil {
			entry := Window{
				ID:         line.displayID,
				Session:    session,
				SessionID:  line.sessionID,
				Index:      line.index,
				Label:      line.label,
				InternalID: line.windowID,
			}
			snapshot.Windows = append(snapshot.Windows, entry)
			continue
		}
		displayID := line.displayID
		if displayID == "" {
			displayID = fmt.Sprintf("%s:%d", session, w.Index)
		}
		entry := Window{
			ID:         displayID,
			Session:    session,
			Index:      w.Index,
			Name:       w.Name,
			Active:     w.Active,
			Label:      line.label,
			Current:    session == currentSession && w.Active,
			InternalID: line.windowID,
			SessionID:  line.sessionID,
			Layout:     w.Layout,
			Zoomed:     w.ZoomedFlag,
		}
		if entry.Current {
			snapshot.CurrentID = entry.ID
			snapshot.CurrentLabel = entry.Label
		}
		snapshot.Windows = append(snapshot.Windows, entry)
	}
	if snapshot.CurrentID == "" {
		for _, w := range snapshot.Windows {
			if w.Session == currentSession && w.Active {
				snapshot.CurrentID = w.ID
				snapshot.CurrentLabel = w.Label
				break
			}
		}
	}
	return snapshot, nil
}

func FetchPanes(socketPath string) (PaneSnapshot, error) {
	return FetchPanesContext(context.Background(), socketPath)
}

// FetchPanesContext is the cancellable counterpart of FetchPanes.
func FetchPanesContext(ctx context.Context, socketPath string) (PaneSnapshot, error) {
	if err := ctx.Err(); err != nil {
		return PaneSnapshot{}, err
	}

	client, err := newTmux(socketPath)
	if err != nil {
		return PaneSnapshot{}, err
	}

	allPanes, err := client.ListAllPanesContext(ctx)
	if err != nil {
		return PaneSnapshot{}, err
	}
	if err := ctx.Err(); err != nil {
		return PaneSnapshot{}, err
	}
	lines, err := fetchPaneLines(ctx, socketPath, client)
	if err != nil {
		lines = fallbackPaneLines(allPanes)
	}
	paneMap := make(map[string]*gotmux.Pane, len(allPanes))
	for _, p := range allPanes {
		paneMap[p.Id] = p
	}
	includeCurrent := Option(socketPath, "TMUX_POPUP_CONTROL_SWITCH_CURRENT", "@tmux-popup-control-switch-current") != ""
	hostSession := currentSessionName(ctx, client)
	var snapshot PaneSnapshot
	snapshot.IncludeCurrent = includeCurrent
	for _, line := range lines {
		pane := paneMap[line.paneID]
		if pane == nil {
			continue
		}
		session := line.session
		// The tmux format "session_attached" is true for all attached
		// sessions, so line.current may be set for panes outside the
		// popup's host session. Narrow it to the host session only.
		// The popup is the active pane of the window it floats in, but it is
		// never the user's current pane.
		current := line.current && !line.popup && (hostSession == "" || session == hostSession)
		entry := Pane{
			ID:        line.displayID,
			PaneID:    line.paneID,
			SessionID: line.sessionID,
			WindowID:  line.windowID,
			Session:   session,
			Window:    line.windowName,
			WindowIdx: line.windowIndex,
			Index:     line.paneIndex,
			Title:     pane.Title,
			Command:   pane.CurrentCommand,
			Path:      pane.CurrentPath,
			Width:     pane.Width,
			Height:    pane.Height,
			Active:    pane.Active,
			Label:     line.label,
			Current:   current,
			Floating:  pane.FloatingFlag,
			X:         pane.X,
			Y:         pane.Y,
			Z:         pane.Z,
			Popup:     line.popup,

			ProgramState: line.programState,
			ProgramKind:  line.programKind,
			ProgramName:  line.programName,
		}
		if entry.Current {
			snapshot.CurrentID = entry.ID
			snapshot.CurrentLabel = entry.Label
			snapshot.CurrentWindow = fmt.Sprintf("%s:%d", entry.Session, entry.WindowIdx)
		}
		snapshot.Panes = append(snapshot.Panes, entry)
	}
	// Prefer the pane ID captured by the main.tmux launcher before the popup opened.
	// This is the most reliable source because it was resolved in the
	// user's actual terminal context, not the control-mode client's.
	if hpid := hostPaneID(); hpid != "" {
		for i, p := range snapshot.Panes {
			if p.PaneID == hpid {
				snapshot.Panes[i].Current = true
				snapshot.CurrentID = p.ID
				snapshot.CurrentLabel = p.Label
				snapshot.CurrentWindow = fmt.Sprintf("%s:%d", p.Session, p.WindowIdx)
				break
			}
		}
	}
	if snapshot.CurrentID == "" {
		// Fallback: find the active pane in the host session.
		for _, p := range snapshot.Panes {
			if p.Active && (hostSession == "" || p.Session == hostSession) {
				snapshot.CurrentID = p.ID
				snapshot.CurrentLabel = p.Label
				snapshot.CurrentWindow = fmt.Sprintf("%s:%d", p.Session, p.WindowIdx)
				break
			}
		}
	}
	return snapshot, nil
}

// fetchSessionsFallback is an exec-based fallback used only when the
// control-mode ListSessions call returns no sessions (e.g. during a
// race at startup). It is intentionally kept as a direct tmux invocation
// so it still works if the control-mode transport is misbehaving.
func fetchSessionsFallback(ctx context.Context, socketPath string) ([]*gotmux.Session, error) {
	format := "#{session_id}\t#{session_name}\t#{session_windows}\t#{session_attached}"
	args := make([]string, 0, 6)
	if socketPath != "" {
		args = append(args, "-S", socketPath)
	}
	args = append(args, "list-sessions", "-F", format)
	output, err := runExecCommandContext(ctx, "tmux", args...).Output()
	if err != nil {
		return nil, err
	}
	text := strings.TrimSpace(string(output))
	if text == "" {
		return []*gotmux.Session{}, nil
	}
	lines := strings.Split(text, "\n")
	sessions := make([]*gotmux.Session, 0, len(lines))
	for _, line := range lines {
		parts := splitTabLine(line, 4)
		if len(parts) < 4 {
			continue
		}
		sessions = append(sessions, &gotmux.Session{
			Id:       parts[0],
			Name:     parts[1],
			Windows:  atoiOr0(parts[2]),
			Attached: atoiOr0(parts[3]),
		})
	}
	return sessions, nil
}

// realAttachedClients returns a map from session name to the names of
// non-control-mode clients attached to it. This excludes gotmuxcc's own
// control-mode connection, which would otherwise inflate session_attached counts.
func realAttachedClients(ctx context.Context, client tmuxClient) map[string][]string {
	clients, err := client.ListClientsContext(ctx)
	if err != nil {
		return nil
	}
	result := make(map[string][]string)
	for _, c := range clients {
		if c == nil || c.ControlMode || c.Session == "" {
			continue
		}
		result[c.Session] = append(result[c.Session], c.Name)
	}
	return result
}

type windowLine struct {
	windowID  string
	sessionID string
	session   string
	index     int
	displayID string
	label     string
}

type paneLine struct {
	paneID      string
	windowID    string
	sessionID   string
	displayID   string
	label       string
	session     string
	windowName  string
	windowIndex int
	paneIndex   int
	current     bool
	popup       bool
	// OSC 7501 program status; empty when the pane's program reports none.
	programState string
	programKind  string
	programName  string
}

// paneCommandFormat is the command in the default pane label. A shell with
// OSC 133 integration tells tmux the command line it runs and how it ended:
// while such a command runs the label shows its command line (cut at 48
// columns) in place of the bare process name, and after a failure it adds
// " [exit N]". A pane whose shell reports nothing shows the process name.
// Runs of spaces in the command line are collapsed: the tree view finds the
// end of the command by the double space that follows it.
const paneCommandFormat = "#{?#{&&:#{pane_command_running},#{pane_command_line}},#{=/48/…:#{s/  +/ /:pane_command_line}},#{pane_current_command}}" +
	"#{?pane_command_status, [exit #{pane_command_status}],}"

// paneProgramStatusFormat follows the command in the default pane label with
// the OSC 7501 program status, e.g. " [claude blocked (permission)]", and with
// nothing for a pane whose program reports none. It sits near the front so a
// narrow list does not cut it off. The shape follows tmux's own tree mode.
const paneProgramStatusFormat = "#{?pane_program_state, [#{?pane_program_name,#{pane_program_name} ,}#{pane_program_state}#{?pane_program_kind, (#{pane_program_kind}),}],}"

func fetchWindowLines(ctx context.Context, socketPath string, client tmuxClient) ([]windowLine, error) {
	filter := strings.TrimSpace(Option(socketPath, "TMUX_POPUP_CONTROL_WINDOW_FILTER", "@tmux-popup-control-window-filter"))
	formatExpr := strings.TrimSpace(Option(socketPath, "TMUX_POPUP_CONTROL_WINDOW_FORMAT", "@tmux-popup-control-window-format"))
	if formatExpr == "" {
		formatExpr = "#{window_name}"
	}
	labelFormat := fmt.Sprintf("#S:#{window_index}: %s", formatExpr)
	// The session name and window index travel as separate fields: the
	// display id "session:index" cannot be split reliably because session
	// names may contain ':' on tmux next-3.8.
	format := fmt.Sprintf("#{window_id}\t#{session_id}\t#{session_name}\t#{window_index}\t#{session_name}:#{window_index}\t%s", labelFormat)
	listFn := func(filter, format string) ([]string, error) {
		return client.ListWindowsFormatContext(ctx, "", filter, format)
	}
	rows, err := fetchFormattedLines(listFn, filter, format, 6, 5)
	if err != nil {
		return nil, err
	}
	result := make([]windowLine, 0, len(rows))
	for _, parts := range rows {
		display := parts[4]
		label := display
		if len(parts) > 5 && parts[5] != "" {
			label = parts[5]
		}
		result = append(result, windowLine{
			windowID:  parts[0],
			sessionID: parts[1],
			session:   parts[2],
			index:     atoiOr0(parts[3]),
			displayID: display,
			label:     label,
		})
	}
	return result, nil
}

func fallbackWindowLines(windows []*gotmux.Window) []windowLine {
	lines := make([]windowLine, 0, len(windows))
	for _, w := range windows {
		session := w.Session
		if session == "" {
			session = firstSession(w)
		}
		id := fmt.Sprintf("%s:%d", session, w.Index)
		label := fmt.Sprintf("%s:%d %s", session, w.Index, w.Name)
		lines = append(lines, windowLine{windowID: w.Id, session: session, index: w.Index, displayID: id, label: label})
	}
	return lines
}

// defaultPaneLabelExpr is the pane label rendered when the user sets no
// @tmux-popup-control-pane-format.
const defaultPaneLabelExpr = "[#{window_name}:#{pane_title}] " + paneCommandFormat + paneProgramStatusFormat + "  [#{pane_width}x#{pane_height}] [history #{history_size}/#{history_limit}, #{history_bytes} bytes] #{?pane_active,[active],[inactive]}"

// paneLabelExpr returns the tmux format the pane list renders after the
// "session:window.pane: " prefix. The change stream subscribes to the same
// expression so tmux reports when a displayed label changes.
func paneLabelExpr(socketPath string) string {
	if expr := strings.TrimSpace(Option(socketPath, "TMUX_POPUP_CONTROL_PANE_FORMAT", "@tmux-popup-control-pane-format")); expr != "" {
		return expr
	}
	return defaultPaneLabelExpr
}

func fetchPaneLines(ctx context.Context, socketPath string, client tmuxClient) ([]paneLine, error) {
	filter := strings.TrimSpace(Option(socketPath, "TMUX_POPUP_CONTROL_PANE_FILTER", "@tmux-popup-control-pane-filter"))
	formatExpr := paneLabelExpr(socketPath)
	labelFormat := fmt.Sprintf("#S:#{window_index}.#{pane_index}: %s", formatExpr)
	format := fmt.Sprintf("#{pane_id}\t#{window_id}\t#{session_id}\t#S:#{window_index}.#{pane_index}\t%s\t#{session_name}\t#{window_name}\t#{window_index}\t#{pane_index}\t#{?pane_active&&window_active&&session_attached,1,0}\t#{?%s,1,0}\t#{pane_program_state}\t#{pane_program_kind}\t#{pane_program_name}", labelFormat, PopupPaneOption)
	listFn := func(filter, format string) ([]string, error) {
		return client.ListPanesFormatContext(ctx, "", filter, format)
	}
	rows, err := fetchFormattedLines(listFn, filter, format, 14, 11)
	if err != nil {
		return nil, err
	}
	result := make([]paneLine, 0, len(rows))
	for _, parts := range rows {
		displayID := parts[3]
		label := parts[4]
		if label == "" {
			label = displayID
		}
		line := paneLine{
			paneID:      parts[0],
			windowID:    parts[1],
			sessionID:   parts[2],
			displayID:   displayID,
			label:       label,
			session:     parts[5],
			windowName:  parts[6],
			windowIndex: atoiOr0(parts[7]),
			paneIndex:   atoiOr0(parts[8]),
			current:     parts[9] == "1",
			popup:       parts[10] == "1",
		}
		if len(parts) >= 14 {
			line.programState, line.programKind, line.programName = parts[11], parts[12], parts[13]
		}
		result = append(result, line)
	}
	return result, nil
}

func fallbackPaneLines(panes []*gotmux.Pane) []paneLine {
	lines := make([]paneLine, 0, len(panes))
	for _, p := range panes {
		id := p.Id
		display := p.Id
		label := display
		lines = append(lines, paneLine{
			paneID:    id,
			displayID: display,
			label:     label,
			paneIndex: p.Index,
		})
	}
	return lines
}
