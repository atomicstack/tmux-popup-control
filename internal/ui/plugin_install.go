package ui

import (
	"context"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/atomicstack/tmux-popup-control/internal/logging/events"
	"github.com/atomicstack/tmux-popup-control/internal/menu"
	"github.com/atomicstack/tmux-popup-control/internal/plugin"
)

type pluginInstallStatus int

const (
	pluginInstallQueued pluginInstallStatus = iota
	// uninstall-only confirmation phase. asking → accepted (y) or
	// skipped (n). accepted entries fall through to preparing/removing.
	pluginInstallAsking
	pluginInstallAccepted
	pluginInstallSkipped
	pluginInstallPreparing
	pluginInstallCloning
	pluginInstallPulling
	pluginInstallSubmodules
	pluginInstallRemoving
	pluginInstallDone
	pluginInstallFailed
)

type pluginInstallEntry struct {
	plugin plugin.Plugin
	status pluginInstallStatus
	err    error
}

type pluginInstallState struct {
	ctx             context.Context
	cancel          context.CancelFunc
	entries         []pluginInstallEntry
	pluginDir       string
	operation       string // "install" or "update"
	finished        bool
	installed       []plugin.Plugin
	summary         string
	progressCurrent int
	progressTotal   int
}

type pluginInstallStageMsg struct {
	operation *pluginInstallState
	index     int
	phase     pluginInstallStatus
}

type pluginInstallResultMsg struct {
	operation *pluginInstallState
	index     int
	err       error
}

var reloadPluginsFn = plugin.Source

func (m *Model) startPluginProgress(plugins []plugin.Plugin, pluginDir, operation string) tea.Cmd {
	m.stopPluginInstall()
	ctx, cancel := context.WithCancel(m.ctx)
	entries := make([]pluginInstallEntry, len(plugins))
	for i, p := range plugins {
		entries[i] = pluginInstallEntry{plugin: p, status: pluginInstallQueued}
	}
	s := &pluginInstallState{
		ctx: ctx, cancel: cancel,
		entries:       entries,
		pluginDir:     pluginDir,
		operation:     operation,
		progressTotal: pluginInstallTotalSteps(operation, len(plugins)),
	}
	if len(plugins) == 0 {
		s.finished = true
		s.progressCurrent = s.progressTotal
		s.summary = pluginInstallEmptySummary(operation)
		m.pluginInstallState = s
		m.mode = ModePluginInstall
		m.loading = false
		return nil
	}
	s.progressCurrent = 1 // batch setup
	m.pluginInstallState = s
	m.mode = ModePluginInstall
	m.loading = false
	if operation == "uninstall" {
		// Open the asking phase rather than starting removal directly:
		// each plugin needs an explicit y/n before its removal stage runs.
		s.entries[0].status = pluginInstallAsking
		return nil
	}
	return m.advancePluginInstall()
}

func (m *Model) handlePluginInstallStartMsg(msg tea.Msg) tea.Cmd {
	start := msg.(menu.PluginInstallStart)
	return m.startPluginProgress(start.Plugins, start.PluginDir, "install")
}

func (m *Model) handlePluginUpdateStartMsg(msg tea.Msg) tea.Cmd {
	start := msg.(menu.PluginUpdateStart)
	return m.startPluginProgress(start.Plugins, start.PluginDir, "update")
}

func (m *Model) handlePluginConfirmPromptMsg(msg tea.Msg) tea.Cmd {
	prompt := msg.(menu.PluginConfirmPrompt)
	if len(prompt.Plugins) == 0 {
		return func() tea.Msg {
			return menu.ActionResult{Info: "Nothing to remove"}
		}
	}
	return m.startPluginProgress(prompt.Plugins, prompt.PluginDir, prompt.Operation)
}

func (m *Model) handlePluginInstallKey(msg tea.Msg) (bool, tea.Cmd) {
	s := m.pluginInstallState
	if s == nil {
		return false, nil
	}
	keyMsg, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return false, nil
	}

	// uninstall confirmation phase: any entry currently in pluginInstallAsking
	// owns the y/n prompt. esc bails out of the whole flow.
	if s.operation == "uninstall" && !s.finished {
		if cmd, handled := m.handlePluginUninstallAskingKey(s, keyMsg); handled {
			return true, cmd
		}
	}

	if s.finished {
		switch keyMsg.String() {
		case "y", "Y":
			if len(s.installed) == 0 {
				m.stopPluginInstall()
				m.mode = ModeMenu
				return true, nil
			}
			installed := s.installed
			pluginDir := s.pluginDir
			summary := s.summary
			m.stopPluginInstall()
			m.mode = ModeMenu
			m.loading = true
			m.pendingLabel = "reloading plugins"
			return true, func() tea.Msg {
				for _, p := range installed {
					events.Plugins.Source(p.Name)
				}
				if err := reloadPluginsFn(pluginDir, installed); err != nil {
					return menu.ActionResult{Err: fmt.Errorf("reload failed: %w", err)}
				}
				return menu.ActionResult{Info: summary + " (reloaded)"}
			}
		case "n", "N", "esc":
			summary := s.summary
			m.stopPluginInstall()
			m.mode = ModeMenu
			if len(s.installed) > 0 {
				return true, func() tea.Msg {
					return menu.ActionResult{Info: summary}
				}
			}
			return true, nil
		}
		return true, nil
	}

	if keyMsg.String() == "esc" {
		m.stopPluginInstall()
		m.mode = ModeMenu
		return true, nil
	}
	return true, nil
}

// handlePluginUninstallAskingKey processes y/n/esc while the uninstall
// flow is in its per-plugin confirmation phase. Returns (cmd, true) when
// the key was consumed, (nil, false) otherwise so the caller can fall
// through to the rest of handlePluginInstallKey (e.g. finished-state
// reload prompt or the generic esc handler).
func (m *Model) handlePluginUninstallAskingKey(s *pluginInstallState, key tea.KeyPressMsg) (tea.Cmd, bool) {
	askingIdx := -1
	for i, e := range s.entries {
		if e.status == pluginInstallAsking {
			askingIdx = i
			break
		}
	}
	if askingIdx < 0 {
		// no entry is asking — either confirmation is done or never
		// started. let the caller's generic logic run.
		return nil, false
	}

	switch key.String() {
	case "y", "Y":
		s.entries[askingIdx].status = pluginInstallAccepted
		m.bumpPluginInstallProgress()
		m.advancePluginUninstallAsking()
		return m.maybeStartUninstallRemoval(), true
	case "n", "N":
		s.entries[askingIdx].status = pluginInstallSkipped
		m.bumpPluginInstallProgress()
		// Skipped entries won't go through the 3-step removal pipeline.
		// Drop those steps from the total so the bar stays accurate.
		if s.progressTotal > 3 {
			s.progressTotal -= 3
		}
		m.advancePluginUninstallAsking()
		return m.maybeStartUninstallRemoval(), true
	case "esc":
		m.stopPluginInstall()
		m.mode = ModeMenu
		return nil, true
	}
	return nil, true
}

// advancePluginUninstallAsking moves the asking marker to the next
// queued entry, if any. No-op when none remain.
func (m *Model) advancePluginUninstallAsking() {
	s := m.pluginInstallState
	if s == nil {
		return
	}
	for i, e := range s.entries {
		if e.status == pluginInstallQueued {
			s.entries[i].status = pluginInstallAsking
			return
		}
	}
}

// maybeStartUninstallRemoval kicks off the removal pipeline once every
// entry has been answered. Returns nil while the asking phase still has
// pending entries.
func (m *Model) maybeStartUninstallRemoval() tea.Cmd {
	s := m.pluginInstallState
	if s == nil {
		return nil
	}
	for _, e := range s.entries {
		if e.status == pluginInstallAsking || e.status == pluginInstallQueued {
			return nil
		}
	}
	// All answered. If nothing was accepted, finish immediately.
	hasAccepted := false
	for _, e := range s.entries {
		if e.status == pluginInstallAccepted {
			hasAccepted = true
			break
		}
	}
	if !hasAccepted {
		return m.finishPluginInstall()
	}
	return m.advancePluginInstall()
}

func (m *Model) handlePluginInstallStageMsg(msg tea.Msg) tea.Cmd {
	stage := msg.(pluginInstallStageMsg)
	s := m.pluginInstallState
	if s == nil || stage.operation != s || s.finished {
		return nil
	}
	if stage.index < 0 || stage.index >= len(s.entries) {
		return nil
	}
	s.entries[stage.index].status = stage.phase
	s.entries[stage.index].err = nil
	m.bumpPluginInstallProgress()
	return m.runPluginInstallStage(stage.index, stage.phase)
}

func (m *Model) handlePluginInstallResultMsg(msg tea.Msg) tea.Cmd {
	done := msg.(pluginInstallResultMsg)
	s := m.pluginInstallState
	if s == nil || done.operation != s || s.finished || done.index < 0 || done.index >= len(s.entries) {
		return nil
	}
	if done.index >= 0 && done.index < len(s.entries) {
		if done.err != nil {
			s.entries[done.index].status = pluginInstallFailed
			s.entries[done.index].err = done.err
		} else {
			s.entries[done.index].status = pluginInstallDone
		}
	}
	m.bumpPluginInstallProgress()
	return m.advancePluginInstall()
}

func (m *Model) advancePluginInstall() tea.Cmd {
	s := m.pluginInstallState
	if s == nil {
		return nil
	}
	// uninstall pulls accepted entries (post-confirmation) into the
	// removal pipeline; install/update use queued.
	startStatus := pluginInstallQueued
	if s.operation == "uninstall" {
		startStatus = pluginInstallAccepted
	}
	for i := range s.entries {
		if s.entries[i].status != startStatus {
			continue
		}
		s.entries[i].status = pluginInstallPreparing
		s.entries[i].err = nil
		m.bumpPluginInstallProgress()
		idx := i
		var nextPhase pluginInstallStatus
		switch s.operation {
		case "update":
			nextPhase = pluginInstallPulling
		case "uninstall":
			nextPhase = pluginInstallRemoving
		default:
			nextPhase = pluginInstallCloning
		}
		return func() tea.Msg {
			return pluginInstallStageMsg{operation: s, index: idx, phase: nextPhase}
		}
	}
	return m.finishPluginInstall()
}

func (m *Model) finishPluginInstall() tea.Cmd {
	s := m.pluginInstallState
	if s == nil || s.finished {
		return nil
	}
	s.progressCurrent = s.progressTotal
	s.finished = true

	var installed []plugin.Plugin
	var errCount, skipCount int
	for _, e := range s.entries {
		switch e.status {
		case pluginInstallDone:
			installed = append(installed, e.plugin)
		case pluginInstallFailed:
			errCount++
		case pluginInstallSkipped:
			skipCount++
		}
	}
	if s.operation == "uninstall" {
		// `installed` here is the list of plugins that were just removed.
		// The post-uninstall "Reload plugins?" prompt re-sources these
		// directly (preserves prior behaviour) — don't run them through
		// sourceableInstalledPlugins, which would mark them as installed.
		s.installed = installed
	} else {
		s.installed = sourceableInstalledPlugins(s.pluginDir, installed)
	}

	verb := "Installed"
	failVerb := "install"
	switch s.operation {
	case "update":
		verb = "Updated"
		failVerb = "update"
	case "uninstall":
		verb = "Uninstalled"
		failVerb = "uninstall"
	}
	switch {
	case len(installed) == 0 && errCount == 0 && skipCount > 0:
		s.summary = "No plugins removed"
	case len(installed) == 0:
		s.summary = fmt.Sprintf("All %d plugin(s) failed to %s", errCount, failVerb)
	default:
		s.summary = fmt.Sprintf("%s %d plugin(s)", verb, len(installed))
		extras := make([]string, 0, 2)
		if errCount > 0 {
			extras = append(extras, fmt.Sprintf("%d failed", errCount))
		}
		if skipCount > 0 {
			extras = append(extras, fmt.Sprintf("%d skipped", skipCount))
		}
		if len(extras) > 0 {
			s.summary += " (" + strings.Join(extras, ", ") + ")"
		}
	}
	return nil
}

func (m *Model) bumpPluginInstallProgress() {
	s := m.pluginInstallState
	if s == nil {
		return
	}
	s.progressTotal = max(s.progressTotal, 1)
	if s.progressCurrent < s.progressTotal {
		s.progressCurrent++
	}
}

func (m *Model) runPluginInstallStage(index int, phase pluginInstallStatus) tea.Cmd {
	s := m.pluginInstallState
	if s == nil || index < 0 || index >= len(s.entries) {
		return nil
	}
	p := s.entries[index].plugin

	switch phase {
	case pluginInstallCloning:
		return func() tea.Msg {
			events.Plugins.Install(p.Name)
			return pluginInstallResultMsg{operation: s, index: index, err: plugin.InstallOneContext(s.ctx, s.pluginDir, p)}
		}
	case pluginInstallPulling:
		return func() tea.Msg {
			events.Plugins.Update(p.Name)
			if err := plugin.UpdatePullOneContext(s.ctx, p); err != nil {
				return pluginInstallResultMsg{operation: s, index: index, err: err}
			}
			return pluginInstallStageMsg{operation: s, index: index, phase: pluginInstallSubmodules}
		}
	case pluginInstallSubmodules:
		return func() tea.Msg {
			if err := plugin.UpdateSubmodulesOneContext(s.ctx, p); err != nil {
				return pluginInstallResultMsg{operation: s, index: index, err: err}
			}
			return pluginInstallResultMsg{operation: s, index: index, err: nil}
		}
	case pluginInstallRemoving:
		return func() tea.Msg {
			events.Plugins.Uninstall(p.Name)
			return pluginInstallResultMsg{operation: s, index: index, err: plugin.UninstallContext(s.ctx, s.pluginDir, []plugin.Plugin{p})}
		}
	default:
		return nil
	}
}

func (m *Model) pluginInstallView() string {
	s := m.pluginInstallState
	if s == nil {
		return ""
	}

	bodyRows := m.height - 1
	bodyRows = max(bodyRows, 0)

	// Reserve a row immediately above the progress bar for the y/n
	// confirmation prompt while the uninstall flow is still asking.
	prompt := strings.Join(pluginUninstallPromptRendered(s, m.ynHover), "\n")
	if prompt != "" {
		bodyRows = max(bodyRows-ynPromptRows, 0)
	}

	if bodyRows == 0 {
		var b strings.Builder
		if prompt != "" {
			b.WriteString(prompt)
			b.WriteString("\n")
		}
		b.WriteString(m.buildPluginInstallProgressBar(s, m.width))
		return b.String()
	}

	bodyLines := m.pluginInstallBodyLines(s, bodyRows)
	bodyLines = applyWidth(bodyLines, m.width)
	if len(bodyLines) > bodyRows {
		bodyLines = bodyLines[len(bodyLines)-bodyRows:]
	}
	for len(bodyLines) < bodyRows {
		bodyLines = append(bodyLines, styledLine{})
	}

	var b strings.Builder
	b.WriteString(renderLines(bodyLines))
	if len(bodyLines) > 0 {
		b.WriteString("\n")
	}
	if prompt != "" {
		b.WriteString(prompt)
		b.WriteString("\n")
	}
	b.WriteString(m.buildPluginInstallProgressBar(s, m.width))
	return b.String()
}

// pluginUninstallPromptText returns the plain-text prompt for the entry
// currently in pluginInstallAsking, or "" when no entry is asking
// (install/update operations, or the asking phase has finished).
func pluginUninstallPromptText(s *pluginInstallState) string {
	if s == nil || s.operation != "uninstall" || s.finished {
		return ""
	}
	for _, e := range s.entries {
		if e.status != pluginInstallAsking {
			continue
		}
		dir := strings.TrimSuffix(pluginInstallDisplayPath(e.plugin.Dir), "/")
		switch {
		case e.plugin.Name != "" && dir != "":
			return fmt.Sprintf("remove %s (%s)? %s", e.plugin.Name, dir, YNPromptMarker)
		case e.plugin.Name != "":
			return fmt.Sprintf("remove %s? %s", e.plugin.Name, YNPromptMarker)
		case dir != "":
			return fmt.Sprintf("remove %s? %s", dir, YNPromptMarker)
		default:
			return "remove? " + YNPromptMarker
		}
	}
	return ""
}

// pluginUninstallPromptRendered returns the rows of the y/n prompt for the
// entry being asked about (see renderYNPrompt), or nil when
// pluginUninstallPromptText is empty.
func pluginUninstallPromptRendered(s *pluginInstallState, hover ynChoice) []string {
	return renderYNPrompt(pluginUninstallPromptText(s), hover)
}

func (m *Model) pluginInstallBodyLines(s *pluginInstallState, bodyRows int) []styledLine {
	if s.finished {
		return pluginInstallFinishedBodyLines(s, bodyRows, m.width, m.ynHover)
	}
	return pluginInstallVisibleEntries(s.entries, bodyRows, m.width, s.operation)
}

// pluginReloadPromptText is the y/n prompt shown once plugins were installed.
const pluginReloadPromptText = "Reload plugins? " + YNPromptMarker

func pluginInstallCompletionLines(s *pluginInstallState, hover ynChoice) []styledLine {
	if len(s.installed) > 0 {
		lines := []styledLine{
			{},
			{text: s.summary, style: styles.Info},
		}
		return append(lines, ynPromptLines(pluginReloadPromptText, hover)...)
	}
	return []styledLine{
		{},
		{text: s.summary, style: styles.Error},
		{text: "Press esc to return.", style: styles.Info},
	}
}

func pluginInstallFinishedBodyLines(s *pluginInstallState, bodyRows, width int, hover ynChoice) []styledLine {
	completion := pluginInstallCompletionLines(s, hover)
	completionRows := len(completion)
	if completionRows > bodyRows {
		return limitHeight(completion, bodyRows, width)
	}

	pluginRows := bodyRows - completionRows
	lines := pluginInstallVisibleEntries(s.entries, pluginRows, width, s.operation)
	lines = append(lines, completion...)
	return lines
}

func pluginInstallVisibleEntries(entries []pluginInstallEntry, rows, width int, operation string) []styledLine {
	if rows <= 0 || len(entries) == 0 {
		return nil
	}
	blockRows := pluginInstallCellRows()
	visibleCount := rows / blockRows
	if visibleCount <= 0 {
		return nil
	}
	visibleCount = min(visibleCount, len(entries))
	start := len(entries) - visibleCount
	lines := make([]styledLine, 0, visibleCount*blockRows)
	for i := start; i < len(entries); i++ {
		lines = append(lines, pluginInstallEntryCellLines(entries[i], width, operation)...)
		if i < len(entries)-1 {
			lines = append(lines, styledLine{})
		}
	}
	return lines
}

func shortPluginError(err error) string {
	if err == nil {
		return ""
	}
	msg := strings.TrimSpace(err.Error())
	msg = strings.ReplaceAll(msg, "\n", " ")
	if msg == "" {
		return "error"
	}
	const maxLen = 36
	if len([]rune(msg)) <= maxLen {
		return msg
	}
	return truncateText(msg, maxLen)
}

func pluginInstallCellRows() int {
	return 6
}

func pluginInstallEntryCellLines(e pluginInstallEntry, width int, operation string) []styledLine {
	if width <= 0 {
		return nil
	}

	const (
		cellBg      = "#1c1c1c"
		borderColor = "238"
		nameColor   = "255"
		sourceColor = "250"
		detailColor = "245"
	)

	contentWidth := width - 2
	contentWidth = max(contentWidth, 0)
	cellBgStyle := lipgloss.NewStyle().Background(lipgloss.Color(cellBg))
	borderStyle := lipgloss.NewStyle().Foreground(lipgloss.Color(borderColor)).Background(lipgloss.Color(cellBg))
	nameStyle := lipgloss.NewStyle().Foreground(lipgloss.Color(nameColor)).Bold(true)
	sourceStyle := lipgloss.NewStyle().Foreground(lipgloss.Color(sourceColor))
	detailStyle := lipgloss.NewStyle().Foreground(lipgloss.Color(detailColor))

	statusLabel, statusStyle := pluginInstallStatusLabel(e)
	detailText, detailStyleOverride := pluginInstallDetailText(e, operation)
	if detailStyleOverride != nil {
		detailStyle = *detailStyleOverride
	}

	top := borderStyle.Render("┌" + strings.Repeat("─", contentWidth) + "┐")
	bottom := borderStyle.Render("└" + strings.Repeat("─", contentWidth) + "┘")
	line1 := pluginInstallCellTextLine(nameStyle, borderStyle, cellBgStyle, contentWidth, e.plugin.Name)
	line2 := pluginInstallCellSplitLine(sourceStyle, statusStyle, borderStyle, cellBgStyle, contentWidth, pluginInstallSourceLine(e.plugin.Source, e.plugin.Dir), statusLabel)
	line3 := pluginInstallCellTextLine(detailStyle, borderStyle, cellBgStyle, contentWidth, detailText)

	return []styledLine{
		{text: top, raw: true},
		{text: line1, raw: true},
		{text: line2, raw: true},
		{text: line3, raw: true},
		{text: bottom, raw: true},
	}
}

func pluginInstallStatusLabel(e pluginInstallEntry) (string, lipgloss.Style) {
	switch e.status {
	case pluginInstallQueued:
		return "queued", statusLabelStyle("241")
	case pluginInstallAsking:
		return "asking", statusLabelStyle("220")
	case pluginInstallAccepted:
		return "pending removal", statusLabelStyle("34")
	case pluginInstallSkipped:
		return "skipped", statusLabelStyle("241")
	case pluginInstallPreparing, pluginInstallCloning, pluginInstallPulling, pluginInstallSubmodules:
		return pluginInstallPhaseLabel(e.status), statusLabelStyle("33")
	case pluginInstallRemoving:
		return pluginInstallPhaseLabel(e.status), statusLabelStyle("208")
	case pluginInstallDone:
		return "done", statusLabelStyle("34")
	case pluginInstallFailed:
		return "failed", statusLabelStyle("196")
	default:
		return "queued", statusLabelStyle("241")
	}
}

func pluginInstallPhaseLabel(status pluginInstallStatus) string {
	switch status {
	case pluginInstallPreparing:
		return "preparing"
	case pluginInstallCloning:
		return "cloning"
	case pluginInstallPulling:
		return "pulling"
	case pluginInstallSubmodules:
		return "submodules"
	case pluginInstallRemoving:
		return "removing"
	default:
		return "queued"
	}
}

func statusLabelStyle(color string) lipgloss.Style {
	return lipgloss.NewStyle().
		Foreground(lipgloss.Color(color)).
		Bold(true)
}

func pluginInstallDetailText(e pluginInstallEntry, operation string) (string, *lipgloss.Style) {
	switch e.status {
	case pluginInstallQueued:
		if operation == "uninstall" {
			return "waiting for confirmation", nil
		}
		return "waiting to start", nil
	case pluginInstallAsking:
		return "awaiting confirmation", nil
	case pluginInstallAccepted:
		return "queued for removal", nil
	case pluginInstallSkipped:
		return "kept", nil
	case pluginInstallPreparing:
		switch operation {
		case "uninstall":
			return "preparing removal", nil
		case "update":
			return "preparing update", nil
		default:
			if e.plugin.Installed {
				return "preparing update", nil
			}
			return "creating plugin directory", nil
		}
	case pluginInstallCloning:
		return "cloning repository", nil
	case pluginInstallPulling:
		return "pulling latest changes", nil
	case pluginInstallSubmodules:
		return "updating submodules", nil
	case pluginInstallRemoving:
		return "removing plugin directory", nil
	case pluginInstallDone:
		switch operation {
		case "uninstall":
			return "uninstall complete", nil
		case "update":
			return "update complete", nil
		default:
			return "install complete", nil
		}
	case pluginInstallFailed:
		if e.err != nil {
			style := lipgloss.NewStyle().Foreground(lipgloss.Color("196"))
			return shortPluginError(e.err), &style
		}
		switch operation {
		case "uninstall":
			return "uninstall failed", nil
		case "update":
			return "update failed", nil
		default:
			return "install failed", nil
		}
	default:
		return "waiting to start", nil
	}
}

func pluginInstallSourceLine(source, dir string) string {
	displayDir := pluginInstallDisplayPath(dir)
	switch {
	case source != "" && displayDir != "":
		return fmt.Sprintf("%s -> %s", source, displayDir)
	case source != "":
		return source
	case displayDir != "":
		return displayDir
	default:
		return "source unavailable"
	}
}

func pluginInstallDisplayPath(path string) string {
	if path == "" {
		return ""
	}
	path = filepath.ToSlash(path)
	for _, env := range []string{"TMPDIR", "TMP"} {
		prefix := filepath.ToSlash(os.Getenv(env))
		if prefix == "" {
			continue
		}
		if strings.HasSuffix(prefix, "/") && path == strings.TrimSuffix(prefix, "/") {
			path = "$" + env
			break
		}
		if path == prefix {
			path = "$" + env
			break
		}
		if strings.HasPrefix(path, strings.TrimRight(prefix, "/")+"/") {
			path = "$" + env + strings.TrimPrefix(path, strings.TrimRight(prefix, "/"))
			break
		}
	}
	if home, err := os.UserHomeDir(); err == nil {
		home = filepath.ToSlash(home)
		if path == home {
			path = "~"
		} else if strings.HasPrefix(path, home+"/") {
			path = "~" + strings.TrimPrefix(path, home)
		}
	}
	if !strings.HasSuffix(path, "/") {
		path += "/"
	}
	return path
}

func pluginInstallCellSplitLine(leftStyle, rightStyle, borderStyle, bgStyle lipgloss.Style, contentWidth int, left, right string) string {
	if contentWidth <= 0 {
		return ""
	}
	rightWidth := lipgloss.Width(right)
	statusText := pluginInstallCellStyledSegment(right, rightStyle, bgStyle)
	statusWidth := lipgloss.Width(right)
	leftWidth := contentWidth - statusWidth - 1
	leftWidth = max(leftWidth, 0)
	left = truncateText(left, leftWidth)
	leftRendered := pluginInstallCellStyledSegment(left, leftStyle, bgStyle)
	spacerWidth := contentWidth - lipgloss.Width(left) - rightWidth
	spacerWidth = max(spacerWidth, 1)
	interior := leftRendered + bgStyle.Render(strings.Repeat(" ", spacerWidth)) + statusText
	return borderStyle.Render("│") + interior + borderStyle.Render("│")
}

func pluginInstallCellTextLine(style, borderStyle, bgStyle lipgloss.Style, contentWidth int, text string) string {
	if contentWidth <= 0 {
		return ""
	}
	text = truncateText(text, contentWidth)
	rendered := pluginInstallCellStyledSegment(text, style, bgStyle)
	paddingWidth := contentWidth - lipgloss.Width(text)
	paddingWidth = max(paddingWidth, 0)
	return borderStyle.Render("│") + rendered + bgStyle.Render(strings.Repeat(" ", paddingWidth)) + borderStyle.Render("│")
}

func pluginInstallCellStyledSegment(text string, style, bgStyle lipgloss.Style) string {
	segmentStyle := style
	// GetBackground reports an unset background as NoColor, never nil.
	if bg := bgStyle.GetBackground(); bg != (lipgloss.NoColor{}) {
		segmentStyle = segmentStyle.Background(bg)
	}
	return segmentStyle.Render(text)
}

func (m *Model) buildPluginInstallProgressBar(s *pluginInstallState, width int) string {
	if width <= 0 {
		return ""
	}
	counter := fmt.Sprintf(" %d/%d", s.progressCurrent, s.progressTotal)
	barWidth := width - lipgloss.Width(counter) - 2
	barWidth = max(barWidth, 1)

	exactFilled := 0.0
	if s.progressTotal > 0 {
		exactFilled = float64(barWidth) * float64(s.progressCurrent) / float64(s.progressTotal)
		exactFilled = min(exactFilled, float64(barWidth))
	}

	var startColor, endColor color.Color
	switch s.operation {
	case "update":
		startColor, endColor = lipgloss.Color("#0087ff"), lipgloss.Color("#ffffff")
	case "uninstall":
		startColor, endColor = lipgloss.Color("#ff5555"), lipgloss.Color("#ffffff")
	default:
		startColor, endColor = lipgloss.Color("#ffffff"), lipgloss.Color("#0087ff")
	}

	var bgStyle lipgloss.Style
	if styles.ProgressEmptyBg != nil {
		bgStyle = *styles.ProgressEmptyBg
	}

	rendered := "  " + renderGradientBar(barWidth, exactFilled, startColor, endColor, bgStyle) + styles.Info.Render(counter)
	if lipgloss.Width(rendered) > width {
		rendered = ansi.Truncate(rendered, width, "")
	}
	return rendered
}

func pluginInstallTotalSteps(operation string, count int) int {
	if count <= 0 {
		return 1
	}
	switch operation {
	case "update":
		return 2 + count*4
	case "uninstall":
		// 1 asking bump + 3 removal bumps (preparing → removing → result)
		// per plugin, assuming all accepted. Each "n" answer trims 3 from
		// this total at runtime so the bar reaches 100%.
		return 2 + count*4
	default:
		return 2 + count*3
	}
}

func pluginInstallEmptySummary(operation string) string {
	switch operation {
	case "update":
		return "No plugins to update"
	case "uninstall":
		return "No plugins to uninstall"
	default:
		return "No plugins to install"
	}
}

func sourceableInstalledPlugins(pluginDir string, plugins []plugin.Plugin) []plugin.Plugin {
	if len(plugins) == 0 {
		return nil
	}
	out := make([]plugin.Plugin, len(plugins))
	for i, p := range plugins {
		if p.Dir == "" && pluginDir != "" {
			p.Dir = filepath.Join(pluginDir, p.Name)
		}
		p.Installed = true
		out[i] = p
	}
	return out
}

func (m *Model) stopPluginInstall() {
	if s := m.pluginInstallState; s != nil && s.cancel != nil {
		s.cancel()
	}
	m.pluginInstallState = nil
}
