package ui

import (
	"cmp"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/atomicstack/tmux-popup-control/internal/logging"
	"github.com/atomicstack/tmux-popup-control/internal/menu"
	"github.com/charmbracelet/x/ansi"
)

const (
	previewMaxDisplayLines = 20  // used by inline (vertical) preview only
	previewPanelMinWidth   = 40  // minimum cols for the preview panel; below this no split
	previewPanelFraction   = 0.6 // fraction of total width given to the preview panel
)

// previewBorder styles used when drawing the preview box.
var (
	previewBorderStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("240"))
	previewScrollStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("241"))
	previewCursorStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("255"))
)

type styledLine struct {
	text          string
	style         *lipgloss.Style
	prefixStyle   *lipgloss.Style
	highlightFrom int
	raw           bool   // text contains ANSI escapes; skip style wrapping, use ANSI-aware truncation
	suffix        string // pre-rendered fragment appended verbatim after the styled body (e.g. scrollbar cell)
}

// hasSidePreview reports whether the current level should be rendered with the
// preview panel on the right rather than inline below the items.
func (m *Model) hasSidePreview() bool {
	current := m.currentLevel()
	if current == nil {
		return false
	}
	kind := previewKindForLevel(current.ID)
	if kind == previewKindNone || kind == previewKindLayout {
		return false
	}
	return m.previewPanelWidth() > 0
}

// previewPanelWidth returns the width in columns for the right-hand preview
// panel.  Returns 0 when the terminal is too narrow to split.
func (m *Model) previewPanelWidth() int {
	if m.noPreview || m.width <= 0 {
		return 0
	}
	w := int(float64(m.width) * previewPanelFraction)
	if w < previewPanelMinWidth {
		return 0
	}
	return w
}

// menuColumnWidth returns the width available for the left-hand menu column.
func (m *Model) menuColumnWidth() int {
	return m.width - m.previewPanelWidth()
}

func (m *Model) wrapView(content string) tea.View {
	v := tea.NewView(content)
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	return v
}

// View implements tea.Model. It also rebuilds the hit map the mouse handlers
// test against, and asks for mouse motion while a y/n prompt is showing so its
// buttons can highlight under the pointer.
func (m *Model) View() tea.View {
	m.hit = newHitMap()
	view := m.render()
	if m.ynPromptActive() {
		m.hit.yn, _ = locateYNButtons(view.Content)
		view.MouseMode = tea.MouseModeAllMotion
	} else {
		m.ynHover = ynNone
	}
	return view
}

func (m *Model) render() (view tea.View) {
	span := logging.StartSpan("ui", "view", logging.SpanOptions{
		Attrs: map[string]any{
			"mode":        m.mode.String(),
			"stack_depth": len(m.stack),
			"width":       m.width,
			"height":      m.height,
		},
	})
	defer func() {
		span.AddAttr("content_len", len(view.Content))
		span.End(nil)
	}()

	// The breadcrumb lives in the popup pane's title (see pane_title.go),
	// not in a header row.
	header := ""
	var content string
	switch m.mode {
	case ModePaneForm:
		if m.paneForm != nil {
			content, inputRow := m.viewPaneFormWithHeader(header)
			m.hit.formInputRow = inputRow
			v := m.wrapView(content)
			attachFormCursor(&v, m.paneForm.Cursor(), inputRow)
			return v
		}
	case ModePaneCaptureForm:
		if m.paneCaptureForm != nil {
			content, inputRow := m.viewPaneCaptureForm(header)
			m.hit.formInputRow = inputRow
			// The tick box sits two rows below the input (see viewPaneCaptureForm).
			m.hit.formCheckbox = hitRect{x0: 0, y0: inputRow + 2, x1: lipgloss.Width(m.paneCaptureForm.CheckboxView()), y1: inputRow + 3}
			v := m.wrapView(content)
			attachFormCursor(&v, m.paneCaptureForm.Cursor(), inputRow)
			return v
		}
	case ModeCommandOutput:
		content = m.viewCommandOutput(header)
		return m.wrapView(content)
	case ModeWindowForm:
		if m.windowForm != nil {
			content, inputRow := m.viewWindowFormWithHeader(header)
			m.hit.formInputRow = inputRow
			v := m.wrapView(content)
			attachFormCursor(&v, m.windowForm.Cursor(), inputRow)
			return v
		}
	case ModeSessionForm:
		if m.sessionForm != nil {
			content, inputRow := m.viewSessionFormWithHeader(header)
			m.hit.formInputRow = inputRow
			v := m.wrapView(content)
			attachFormCursor(&v, m.sessionForm.Cursor(), inputRow)
			return v
		}
	case ModePluginInstall:
		content = m.pluginInstallView()
		return m.wrapView(content)
	case ModeResurrect:
		content = m.resurrectView()
		return m.wrapView(content)
	case ModeSessionSaveForm:
		if m.saveForm != nil {
			content, inputRow := m.viewSaveForm()
			m.hit.formInputRow = inputRow
			v := m.wrapView(content)
			attachFormCursor(&v, m.saveForm.Cursor(), inputRow)
			return v
		}
		return m.wrapView("")
	}
	if m.hasSidePreview() {
		content, promptRow := m.viewSideBySide(header)
		v := m.wrapView(content)
		m.attachFilterCursor(&v, promptRow)
		return v
	}
	content, promptRow := m.viewVertical(header)
	v := m.wrapView(content)
	m.attachFilterCursor(&v, promptRow)
	return v
}

// renderMenuLines renders the menu item region for a level into styledLines,
// targeting the given column width. It clamps and slices the viewport (mutating
// current.ViewportOffset to match, exactly as the inline View() code did), emits
// the empty/"no matches" message, the tree-level view, or the scrollbar +
// buildItemLine loop. width is used both for the tree view and item lines and to
// reserve a column for the scrollbar when present.
func (m *Model) renderMenuLines(current *level, width int) []styledLine {
	m.syncViewport(current)
	lines := make([]styledLine, 0, 16)
	start := 0
	displayItems := current.Items
	if maxItems := m.maxVisibleItems(); maxItems > 0 && len(displayItems) > maxItems {
		start = current.ViewportOffset
		start = max(start, 0)
		if start+maxItems > len(displayItems) {
			start = len(displayItems) - maxItems
			start = max(start, 0)
			current.ViewportOffset = start
		}
		displayItems = displayItems[start : start+maxItems]
	}
	if len(current.Items) == 0 {
		msg := "(no entries)"
		if current.Filter != "" {
			msg = fmt.Sprintf("No matches for %q", current.Filter)
		}
		if st := findStateOf(current); st != nil {
			msg = findEmptyMessage(current, st)
		}
		lines = append(lines, styledLine{text: msg, style: styles.Info})
	} else if isTreeLevel(current.ID) {
		ts, _ := current.Data.(*menu.TreeState)
		move, _ := current.Data.(*menu.WindowMoveState)
		lines = append(lines, m.renderTreeView(treeRenderOptions{
			LevelID:        current.ID,
			Items:          current.Items,
			State:          ts,
			CursorIdx:      current.Cursor,
			Width:          width,
			ViewportOffset: current.ViewportOffset,
			MaxVisible:     m.maxVisibleItems(),
			Move:           move,
		})...)
	} else {
		scrollCells := renderScrollbar(len(current.Items), len(displayItems), start)
		itemWidth := width
		if scrollCells != nil && itemWidth > 0 {
			itemWidth = width - 1
		}
		for i, item := range displayItems {
			idx := start + i
			line := m.buildItemLine(item, idx, current, itemWidth)
			if scrollCells != nil {
				line.suffix = scrollbarStyle.Render(string(scrollCells[i]))
			}
			lines = append(lines, line)
		}
	}
	return lines
}

// viewVertical is the standard single-column layout with an optional inline
// preview block below the menu items (used when the terminal is too narrow for
// side-by-side, or on non-preview menu levels). It returns the rendered
// content and the 0-indexed row of the filter prompt within that content
// (the prompt sits second in the bottom bar, after the statusLine).
func (m *Model) viewVertical(header string) (string, int) {
	lines := make([]styledLine, 0, 16)
	if header != "" {
		lines = append(lines, styledLine{text: header, style: styles.Header})
	}
	// The extract level renders its category (mode) header in the bottom bar,
	// directly above the fuzzy input (see renderBottomBarLines); every other
	// level with a Subtitle renders it dimmed above the list.
	if current := m.currentLevel(); current != nil && current.Subtitle != "" && !subtitleInBottomBar(current) {
		dimStyle := lipgloss.NewStyle().Faint(true)
		lines = append(lines, styledLine{text: current.Subtitle, style: &dimStyle})
	}
	if current := m.currentLevel(); current != nil {
		listTop := len(lines)
		lines = append(lines, m.renderMenuLines(current, m.width)...)
		m.recordListHit(current, listTop, m.width, len(lines)-listTop)
	}
	if preview := m.activePreview(); !m.noPreview && shouldRenderPreview(preview) {
		lines = append(lines, styledLine{})
		title := previewTitleText(preview)
		titleStyle := styles.Info
		if styles.PreviewTitle != nil {
			titleStyle = styles.PreviewTitle
		}
		lines = append(lines, styledLine{text: title, style: titleStyle})
		if preview.err != "" {
			errStyle := styles.Error
			if styles.PreviewError != nil {
				errStyle = styles.PreviewError
			}
			lines = append(lines, styledLine{text: preview.err, style: errStyle})
		} else {
			bodyStyle := styles.Info
			if styles.PreviewBody != nil {
				bodyStyle = styles.PreviewBody
			}
			displayLines, displayStart := previewDisplayLines(preview)
			cursorOn := m.previewCursorVisible()
			for idx, line := range displayLines {
				if rendered, raw := renderPreviewLine(preview, line, displayStart+idx, bodyStyle, cursorOn); raw {
					lines = append(lines, styledLine{text: rendered, raw: true})
				} else {
					lines = append(lines, styledLine{text: rendered, style: bodyStyle})
				}
			}
		}
	}
	if info := m.currentInfo(); info != "" {
		lines = append(lines, styledLine{})
		lines = append(lines, styledLine{text: info, style: styles.Info})
	}
	if m.showFooter {
		lines = append(lines, styledLine{})
		lines = append(lines, styledLine{text: "↑/↓ move  enter select  tab mark  backspace clear  esc back  ctrl+c quit", style: styles.Footer})
	}
	// Pad the content so the bottom bar (separator + fuzzy input) is pinned to
	// the very bottom of the popup on every screen, rather than floating up
	// with short content.
	if m.height > 0 {
		panelH := max(m.height-m.bottomBarRows(), 1)
		lines = limitHeight(lines, panelH, m.width)
		lines = applyWidth(lines, m.width)
		for len(lines) < panelH {
			lines = append(lines, styledLine{})
		}
	} else {
		lines = applyWidth(lines, m.width)
	}

	m.hit.barTop = len(lines)
	lines = append(lines, m.renderBottomBarLines()...)
	// The fuzzy input is the last line of the bottom bar.
	promptRow := len(lines) - 1
	rendered := m.overlayCompletion(renderLines(lines))
	switch {
	case m.extractModePopupVisible():
		rendered = m.overlayDropdownWidget(rendered, m.extractModePopup, m.extractModePopup.anchorCol)
	case m.extractAreaPopupVisible():
		rendered = m.overlayDropdownWidget(rendered, m.extractAreaPopup, m.extractAreaPopup.anchorCol)
	}
	return rendered, promptRow
}

// viewSideBySide renders the menu on the left and a preview panel on the right.
// It returns the rendered content and the 0-indexed row of the filter prompt
// within that content. Unlike viewVertical, the left column is padded to
// `panelH = m.height - bottomBarRows` rows, so the bottom bar always lands at
// the configured popup bottom.
func (m *Model) viewSideBySide(header string) (string, int) {
	menuW := m.menuColumnWidth()
	prevW := m.previewPanelWidth()

	// Bottom bar spans the full terminal width beneath both columns.
	bottomBarRows := m.bottomBarRows()

	// --- Left column: menu items, info, footer ---
	contentLines := make([]styledLine, 0, 16)
	if header != "" {
		contentLines = append(contentLines, styledLine{text: header, style: styles.Header})
	}
	if current := m.currentLevel(); current != nil {
		listTop := len(contentLines)
		contentLines = append(contentLines, m.renderMenuLines(current, menuW)...)
		m.recordListHit(current, listTop, menuW, len(contentLines)-listTop)
	}
	if info := m.currentInfo(); info != "" {
		contentLines = append(contentLines, styledLine{})
		contentLines = append(contentLines, styledLine{text: info, style: styles.Info})
	}
	if m.showFooter {
		contentLines = append(contentLines, styledLine{})
		contentLines = append(contentLines, styledLine{text: "↑/↓ move  enter select  tab mark  backspace clear  esc back  ctrl+c quit", style: styles.Footer})
	}

	// Pad content lines so the columns fill the space above the bottom bar.
	panelH := m.height - bottomBarRows
	panelH = max(panelH, 1)
	if len(contentLines) > panelH {
		contentLines = contentLines[:panelH]
	}
	for len(contentLines) < panelH {
		contentLines = append(contentLines, styledLine{})
	}

	// Apply width to content lines only — they have no embedded ANSI codes
	// (styling lives in the styledLine.style field), so rune-based truncation
	// is correct.
	contentLines = applyWidth(contentLines, menuW)
	leftStr := renderLines(contentLines)

	// Pad/truncate every rendered row to exactly menuW visible columns so
	// JoinHorizontal keeps the preview panel flush to the right edge
	// regardless of content length or cursor-blink state. Uses lipgloss.Width
	// (ANSI-aware visual measurement) and reflow/truncate (ANSI-safe truncation).
	leftRows := strings.Split(leftStr, "\n")
	for i, row := range leftRows {
		w := lipgloss.Width(row)
		if w > menuW {
			leftRows[i] = ansi.Truncate(row, menuW-1, "…")
		} else if w < menuW {
			leftRows[i] = row + strings.Repeat(" ", menuW-w)
		}
	}
	leftStr = strings.Join(leftRows, "\n")

	// --- Right column: preview panel ---
	rightStr := m.renderPreviewPanel(m.activePreview(), prevW, panelH)

	topSection := lipgloss.JoinHorizontal(lipgloss.Top, leftStr, rightStr)

	m.hit.preview = hitRect{x0: menuW, y0: 0, x1: menuW + prevW, y1: panelH}
	m.hit.barTop = panelH
	bottomStr := renderLines(m.renderBottomBarLines())

	// topSection has panelH lines; bottom bar starts immediately after.
	// The fuzzy input is the last line of the bottom bar.
	promptRow := panelH + bottomBarRows - 1
	return m.overlayCompletion(topSection + "\n" + bottomStr), promptRow
}

func (m *Model) viewCommandOutput(header string) string {
	lines := make([]styledLine, 0, len(m.commandOutputLines)+3)
	title := "output"
	if header != "" {
		title = header + menuHeaderSeparator + title
	}
	lines = append(lines, styledLine{text: title, style: styles.Header})
	if m.commandOutputTitle != "" {
		subtitleStyle := styles.FilterPlaceholder
		if subtitleStyle == nil {
			fallback := lipgloss.NewStyle().Faint(true)
			subtitleStyle = &fallback
		}
		lines = append(lines, styledLine{text: m.commandOutputTitle, style: subtitleStyle})
	}

	pageSize := m.commandOutputPageSize()
	start := m.commandOutputOffset
	start = max(start, 0)
	if maxOffset := m.maxCommandOutputOffset(); start > maxOffset {
		start = maxOffset
		m.commandOutputOffset = start
	}
	end := start + pageSize
	end = min(end, len(m.commandOutputLines))
	if start >= end {
		lines = append(lines, styledLine{text: "(no output)", style: styles.Info})
	} else {
		bodyStyle := styles.Info
		if styles.PreviewBody != nil {
			bodyStyle = styles.PreviewBody
		}
		resolve := m.colourResolver()
		for _, line := range m.commandOutputLines[start:end] {
			if decorated, ok := decorateShowOptionsLine(line, bodyStyle, resolve); ok {
				lines = append(lines, styledLine{text: decorated, raw: true})
				continue
			}
			lines = append(lines, styledLine{text: line, style: bodyStyle})
		}
	}

	rangeStart := 0
	if len(m.commandOutputLines) > 0 && start < end {
		rangeStart = start + 1
	}
	footer := fmt.Sprintf(
		"↑/↓ scroll  pgup/pgdown page  home/end jump  esc back  %d-%d/%d",
		rangeStart,
		end,
		len(m.commandOutputLines),
	)
	lines = append(lines, styledLine{text: footer, style: styles.Footer})
	lines = applyWidth(lines, m.width)
	lines = limitHeight(lines, m.height, m.width)
	return renderLines(lines)
}

func (m *Model) bottomBarRows() int {
	rows := 2 // separator + fuzzy input, always present
	if m.confirmState != nil {
		rows += ynPromptRows - 1 // the y/n buttons are taller than the input
	}
	if m.errMsg != "" {
		rows++
	}
	if m.currentCommandSummary() != "" {
		rows++
	}
	if m.extractHeaderVisible() {
		rows++
	}
	return rows
}

// extractHeaderVisible reports whether the current level renders the extract
// category (mode) header in the bottom bar, directly above the fuzzy input.
func (m *Model) extractHeaderVisible() bool {
	current := m.currentLevel()
	return current != nil && subtitleInBottomBar(current) && current.Subtitle != ""
}

// subtitleInBottomBar reports whether l's pre-styled Subtitle is a control row
// that sits directly above the input (extract's mode/area selectors, the find
// levels' "all history" tick box) rather than a dimmed line above the list.
func subtitleInBottomBar(l *level) bool {
	return l != nil && (l.ID == extractLevelID || isFindLevelID(l.ID))
}

// renderBottomBarLines builds the pinned bottom region. Order, top to bottom:
// optional error line, optional command summary, optional extract mode labels,
// a full-width separator, and finally the fuzzy input — which is always the
// last line of the viewport.
func (m *Model) renderBottomBarLines() []styledLine {
	lines := make([]styledLine, 0, 5)
	if m.errMsg != "" {
		lines = append(lines, styledLine{text: fmt.Sprintf("Error: %s", m.errMsg), style: styles.Error})
	}
	if summary := m.currentCommandSummary(); summary != "" {
		summaryStyle := styles.FilterPlaceholder
		if summaryStyle == nil {
			fallback := lipgloss.NewStyle().Faint(true)
			summaryStyle = &fallback
		}
		if decorated := decorateScopeSummary(summary, summaryStyle); decorated != "" {
			lines = append(lines, styledLine{text: decorated, raw: true})
		} else {
			lines = append(lines, styledLine{text: summary, style: summaryStyle})
		}
	}
	if m.extractHeaderVisible() {
		// The extract category (mode) labels sit immediately above the
		// separator. extractSubtitle pre-styles each segment, so render it raw
		// to avoid nesting ANSI escapes (see buildMultiSelectLine).
		m.hit.subtitleRow = len(lines)
		lines = append(lines, styledLine{text: m.currentLevel().Subtitle, raw: true})
	}
	lines = append(lines, m.bottomSeparatorLine())
	if m.confirmState != nil {
		// A y/n confirmation replaces the input with its question and buttons.
		lines = append(lines, ynPromptLines(m.deleteConfirmPromptText(), m.ynHover)...)
		return applyWidth(lines, m.width)
	}
	promptText, _ := m.filterPrompt()
	// The prompt is pre-styled; raw keeps applyWidth's truncation ANSI-aware
	// so escape sequences don't count towards the visible width.
	lines = append(lines, styledLine{text: promptText, raw: true})
	return applyWidth(lines, m.width)
}

// bottomSeparatorLine renders the full-width divider shown directly above the
// fuzzy input on every screen.
func (m *Model) bottomSeparatorLine() styledLine {
	w := m.width
	if w <= 0 {
		w = 1
	}
	sepStyle := styles.FilterPlaceholder
	if sepStyle == nil {
		fallback := lipgloss.NewStyle().Faint(true)
		sepStyle = &fallback
	}
	return styledLine{text: strings.Repeat("─", w), style: sepStyle}
}

// buildItemLine constructs a single styledLine for a menu item.
// width is the target column width; when > 0 the text is padded so that
// the selected item's background spans the full container.
func (m *Model) buildItemLine(item menu.Item, idx int, current *level, width int) styledLine {
	if item.Header {
		fullText := "  " + item.Label
		if width > 0 {
			if pad := width - lipgloss.Width(fullText); pad > 0 {
				fullText += strings.Repeat(" ", pad)
			}
		}
		return styledLine{
			text:  fullText,
			style: styles.HeaderItem,
		}
	}
	indicator := "▌"
	lineStyle := styles.Item
	indicatorStyle := styles.ItemIndicator
	if idx == current.Cursor {
		indicatorStyle = styles.SelectedItemIndicator
		lineStyle = styles.SelectedItem
	}
	opts := itemLineOptions{
		Indicator:      indicator,
		LineStyle:      lineStyle,
		IndicatorStyle: indicatorStyle,
		Current:        current,
		Width:          width,
	}
	if current.MultiSelect {
		if current.ID == extractLevelID {
			return m.buildExtractSelectLine(item, opts)
		}
		return m.buildMultiSelectLine(item, opts)
	}
	if item.StyledLabel != "" {
		return buildStyledNormalLine(item, opts)
	}
	displayLabel := item.Label
	fullText := indicator + " " + displayLabel
	if width > 0 {
		visibleText := indicator + " " + item.Label
		if pad := width - lipgloss.Width(visibleText); pad > 0 {
			fullText += strings.Repeat(" ", pad)
		}
	}
	return styledLine{
		text:          fullText,
		style:         lineStyle,
		prefixStyle:   indicatorStyle,
		highlightFrom: 1, // just the ▌ character
	}
}

type itemLineOptions struct {
	Indicator      string
	LineStyle      *lipgloss.Style
	IndicatorStyle *lipgloss.Style
	Current        *level
	Width          int
}

func buildStyledNormalLine(item menu.Item, opts itemLineOptions) styledLine {
	bodyContent := item.StyledLabel
	if opts.Width > 0 {
		visWidth := lipgloss.Width(opts.Indicator + " " + item.Label)
		if pad := opts.Width - visWidth; pad > 0 {
			bodyContent += strings.Repeat(" ", pad)
		}
	}

	styledIndicator := opts.Indicator
	if opts.IndicatorStyle != nil {
		styledIndicator = opts.IndicatorStyle.Render(opts.Indicator)
	}

	styledBody := " " + bodyContent
	if opts.LineStyle != nil {
		styledBody = opts.LineStyle.Render(styledBody)
	}

	return styledLine{
		text: styledIndicator + styledBody,
		raw:  true,
	}
}

// buildExtractSelectLine renders a multi-select item for the extract menu in
// an extrakto/fzf style: no checkbox, just a coloured heavy vertical bar (┃,
// flush against the ▌ active indicator and the item text, e.g. "▌┃cycle")
// shown for selected rows. Unselected rows look like a normal item line. The
// result is raw so segment styles do not nest their ANSI resets.
func (m *Model) buildExtractSelectLine(item menu.Item, opts itemLineOptions) styledLine {
	selected := opts.Current != nil && opts.Current.IsSelected(item.ID)

	// Gutter cell between the ▌ active indicator and the item text.
	gutter := " "
	var gutterStyle *lipgloss.Style
	if selected {
		gutter = "┃" // U+2503 BOX DRAWINGS HEAVY VERTICAL: fzf-style bar next to ▌.
		gutterStyle = styles.CheckboxChecked
	}

	displayLabel := item.Label
	if item.StyledLabel != "" {
		displayLabel = item.StyledLabel
	}
	bodyContent := displayLabel
	if opts.Width > 0 {
		// Indicator + one gutter cell + label, matching a normal item line.
		visWidth := lipgloss.Width(opts.Indicator + " " + item.Label)
		if pad := opts.Width - visWidth; pad > 0 {
			bodyContent += strings.Repeat(" ", pad)
		}
	}

	styledIndicator := opts.Indicator
	if opts.IndicatorStyle != nil {
		styledIndicator = opts.IndicatorStyle.Render(opts.Indicator)
	}

	// Composite the bar colour over the line background so it survives on the
	// highlighted cursor row.
	var styledGutter string
	switch {
	case gutterStyle != nil:
		gs := *gutterStyle
		if opts.LineStyle != nil {
			gs = gs.Inherit(*opts.LineStyle)
		}
		styledGutter = gs.Render(gutter)
	case opts.LineStyle != nil:
		styledGutter = opts.LineStyle.Render(gutter)
	default:
		styledGutter = gutter
	}

	styledBody := bodyContent
	if opts.LineStyle != nil {
		styledBody = opts.LineStyle.Render(bodyContent)
	}

	return styledLine{
		text: styledIndicator + styledGutter + styledBody,
		raw:  true,
	}
}

// buildMultiSelectLine renders a multi-select item with a styled checkbox.
// Each segment (indicator, checkbox, body) is rendered independently to avoid
// ANSI nesting issues where an inner reset would break the outer background.
// The result is marked raw so applyWidth uses ANSI-aware truncation.
func (m *Model) buildMultiSelectLine(item menu.Item, opts itemLineOptions) styledLine {
	var cbChar string
	var cbBaseStyle *lipgloss.Style
	if opts.Current != nil && opts.Current.IsSelected(item.ID) {
		cbChar = "■"
		cbBaseStyle = styles.CheckboxChecked
	} else {
		cbChar = "□"
		cbBaseStyle = styles.Checkbox
	}
	// Composite checkbox style: checkbox fg/bold + line background.
	cbStyle := *cbBaseStyle
	if opts.LineStyle != nil {
		cbStyle = cbStyle.Inherit(*opts.LineStyle)
	}

	// Use plain Label for width measurement, StyledLabel for display.
	displayLabel := item.Label
	if item.StyledLabel != "" {
		displayLabel = item.StyledLabel
	}
	bodyContent := displayLabel
	if opts.Width > 0 {
		visWidth := lipgloss.Width(opts.Indicator + " " + cbChar + " " + item.Label)
		if pad := opts.Width - visWidth; pad > 0 {
			bodyContent += strings.Repeat(" ", pad)
		}
	}

	styledIndicator := opts.Indicator
	if opts.IndicatorStyle != nil {
		styledIndicator = opts.IndicatorStyle.Render(opts.Indicator)
	}
	var styledBody string
	if opts.LineStyle != nil {
		styledBody = opts.LineStyle.Render(" ") + cbStyle.Render(cbChar) + opts.LineStyle.Render(" "+bodyContent)
	} else {
		styledBody = " " + cbStyle.Render(cbChar) + " " + bodyContent
	}
	return styledLine{
		text: styledIndicator + styledBody,
		raw:  true,
	}
}

// renderPreviewPanel builds the bordered preview box as a string with exactly
// height rows and totalWidth columns.
func (m *Model) renderPreviewPanel(preview *previewData, totalWidth, height int) string {
	const (
		tlc = "╭"
		trc = "╮"
		blc = "╰"
		brc = "╯"
		hz  = "─"
		vt  = "│"
	)

	innerW := totalWidth - 2
	innerH := height - 2
	innerW = max(innerW, 1)
	innerH = max(innerH, 1)

	// Gather content and metadata.
	titleLabel := "Preview"
	scrollInfo := ""
	var contentLines []string
	var errLine string

	if preview != nil {
		lbl := strings.TrimSpace(preview.label)
		if lbl == "" {
			lbl = strings.TrimSpace(preview.target)
		}
		if lbl != "" {
			titleLabel = "Preview: " + lbl
		}

		if preview.err != "" {
			errLine = preview.err
		} else if len(preview.lines) > 0 {
			// Clamp scroll offset.
			maxOffset := len(preview.lines) - innerH
			maxOffset = max(maxOffset, 0)
			preview.scrollOffset = min(max(preview.scrollOffset, 0), maxOffset)
			end := preview.scrollOffset + innerH
			end = min(end, len(preview.lines))
			contentLines = preview.lines[preview.scrollOffset:end]
			lastVisible := preview.scrollOffset + len(contentLines)
			scrollInfo = fmt.Sprintf(" %d/%d ", lastVisible, len(preview.lines))
		}
	}

	// Build top border: ╭─ title ──────────── scrollInfo ─╮
	// Available inner width: innerW (between the two corner chars).
	// We put 1 hz on each side of the title/scrollInfo.
	titleSeg := " " + titleLabel + " "
	scrollSeg := scrollInfo
	// Total fixed chars: tlc + hz + titleSeg + <dashes> + scrollSeg + hz + trc
	// = 2 + len(titleSeg) + dashes + len(scrollSeg) + 2 = totalWidth
	// → dashes = totalWidth - 4 - len(titleSeg) - len(scrollSeg)
	dashes := totalWidth - 4 - len([]rune(titleSeg)) - len([]rune(scrollSeg))
	if dashes < 0 {
		// Too narrow for scroll info; drop it.
		scrollSeg = ""
		dashes = totalWidth - 4 - len([]rune(titleSeg))
	}
	if dashes < 0 {
		// Still too narrow; truncate title.
		titleSeg = " … "
		dashes = totalWidth - 4 - len([]rune(titleSeg))
	}
	dashes = max(dashes, 0)
	topLine := previewBorderStyle.Render(tlc+hz) +
		styles.PreviewTitle.Render(titleSeg) +
		previewBorderStyle.Render(strings.Repeat(hz, dashes)) +
		previewScrollStyle.Render(scrollSeg) +
		previewBorderStyle.Render(hz+trc)

	// Build bottom border: ╰────────────────────────────────╯
	bottomLine := previewBorderStyle.Render(blc + strings.Repeat(hz, innerW) + brc)

	// Determine body style and whether content has embedded ANSI.
	bodyStyle := styles.PreviewBody
	rawANSI := preview != nil && preview.rawANSI
	if errLine != "" {
		bodyStyle = styles.PreviewError
		contentLines = []string{errLine}
		rawANSI = false
	}

	// Build content rows — pad/truncate to innerH rows, each innerW wide.
	rows := make([]string, 0, height)
	rows = append(rows, topLine)
	for i := range innerH {
		var content string
		rawLine := rawANSI
		if i < len(contentLines) {
			content = contentLines[i]
		}
		if preview != nil && preview.err == "" && i < len(contentLines) {
			if rendered, renderedRaw := renderPreviewLine(preview, content, preview.scrollOffset+i, bodyStyle, m.previewCursorVisible()); rendered != "" {
				content = rendered
				rawLine = renderedRaw
			}
		}
		// Truncate and pad using ANSI-aware measurement when content
		// may contain escape sequences from capture-pane -e.
		w := lipgloss.Width(content)
		if w > innerW {
			content = ansi.Truncate(content, innerW-1, "…")
			w = lipgloss.Width(content)
		}
		if w < innerW {
			content += strings.Repeat(" ", innerW-w)
		}
		var styledContent string
		if rawLine {
			styledContent = content
		} else if bodyStyle != nil {
			styledContent = bodyStyle.Render(content)
		} else {
			styledContent = content
		}
		rows = append(rows, previewBorderStyle.Render(vt)+styledContent+previewBorderStyle.Render(vt))
	}
	rows = append(rows, bottomLine)
	return strings.Join(rows, "\n")
}

func (m *Model) menuHeader() string {
	segments := m.headerSegments()
	if len(segments) == 0 {
		return ""
	}
	return strings.Join(segments, menuHeaderSeparator)
}

func (m *Model) headerSegments() []string {
	depth := len(m.stack)
	if depth == 0 {
		return nil
	}
	// The app's own name is the popup pane's title (new-pane -T), drawn by
	// tmux in the pane border, so it is never repeated as a breadcrumb.
	root := strings.TrimSpace(m.rootTitle)
	if root == defaultRootTitle {
		root = ""
	}
	if depth == 1 {
		if root == "" {
			return nil
		}
		return []string{root}
	}
	segments := make([]string, 0, depth)
	if m.rootMenuID != "" && root != "" {
		segments = append(segments, root)
	}
	for i := 1; i < depth; i++ {
		if i == 1 && m.flatMenu != nil && m.stack[0].Node == m.flatMenu.Node {
			// Opened from the flat menu: there is no category level on
			// the stack, so name the category here.
			if category, _, ok := strings.Cut(m.stack[i].ID, ":"); ok {
				segments = append(segments, headerSegmentCleaner.Replace(category))
			}
		}
		segment := headerSegmentForLevel(m.stack[i])
		if segment == "" {
			continue
		}
		segments = append(segments, segment)
	}
	if len(segments) == 0 && root != "" {
		return []string{root}
	}
	return segments
}

func headerSegmentForLevel(l *level) string {
	if l == nil {
		return ""
	}
	candidate := strings.TrimSpace(l.ID)
	if candidate == "" {
		candidate = strings.TrimSpace(l.Title)
	}
	if candidate == "" {
		return ""
	}
	if idx := strings.LastIndex(candidate, ":"); idx >= 0 {
		candidate = candidate[idx+1:]
	}
	candidate = headerSegmentCleaner.Replace(candidate)
	candidate = strings.TrimSpace(candidate)
	if candidate == "" {
		return ""
	}
	fields := strings.Fields(strings.ToLower(candidate))
	if len(fields) == 0 {
		return ""
	}
	return strings.Join(fields, " ")
}

func shouldRenderPreview(data *previewData) bool {
	if data == nil {
		return false
	}
	if data.err != "" {
		return true
	}
	if len(data.lines) > 0 {
		return true
	}
	return false
}

func previewTitleText(data *previewData) string {
	label := cmp.Or(strings.TrimSpace(data.label), strings.TrimSpace(data.target), "(unknown)")
	status := ""
	if data.loading && data.err == "" {
		status = " (loading…)"
	}
	return fmt.Sprintf("Preview: %s%s", label, status)
}

func previewDisplayLines(data *previewData) ([]string, int) {
	lines := data.lines
	if len(lines) == 0 {
		return []string{}, 0
	}
	start := 0
	if previewMaxDisplayLines > 0 && len(lines) > previewMaxDisplayLines {
		start = len(lines) - previewMaxDisplayLines
		return lines[start:], start
	}
	return lines, start
}

func (m *Model) previewCursorVisible() bool {
	return !m.previewBlink.IsBlinked
}

func renderPreviewLine(preview *previewData, line string, absoluteRow int, bodyStyle *lipgloss.Style, cursorOn bool) (string, bool) {
	if preview == nil || !preview.cursorVisible || !cursorOn || preview.cursorY != absoluteRow {
		return line, preview != nil && preview.rawANSI
	}
	lineWidth := lipgloss.Width(line)
	if preview.cursorX < 0 {
		return line, preview.rawANSI
	}
	if preview.cursorX > lineWidth {
		line += strings.Repeat(" ", preview.cursorX-lineWidth)
		lineWidth = preview.cursorX
	}

	left := ansi.Cut(line, 0, preview.cursorX)
	right := ""
	if preview.cursorX+1 < lineWidth {
		right = ansi.Cut(line, preview.cursorX+1, lineWidth)
	}
	block := previewCursorStyle.Render("█")

	if preview.rawANSI {
		return left + block + right, true
	}
	if bodyStyle != nil {
		return bodyStyle.Render(left) + block + bodyStyle.Render(right), true
	}
	return left + block + right, true
}

func (m *Model) handleWindowSizeMsg(msg tea.Msg) tea.Cmd {
	resize, ok := msg.(tea.WindowSizeMsg)
	if !ok {
		return nil
	}
	if !m.fixedWidth {
		m.width = resize.Width
	}
	if !m.fixedHeight {
		m.height = resize.Height
	}
	m.dismissCompletion()
	if current := m.currentLevel(); current != nil {
		m.syncViewport(current)
	}
	return nil
}

func (m *Model) overlayCompletion(rendered string) string {
	if !m.completionVisible() {
		return rendered
	}
	return m.overlayDropdownWidget(rendered, m.completion, m.completion.anchorCol)
}

// overlayDropdownWidget places a completionState's rendered dropdown over the
// content, anchored at anchorCol, preferring the space above the bottom bar
// and falling back to below when there is not enough room. Shared by the
// command-completion dropdown and the extract mode-selector popup.
func (m *Model) overlayDropdownWidget(rendered string, cs *completionState, anchorCol int) string {
	if cs == nil {
		return rendered
	}
	lines := strings.Split(rendered, "\n")
	barStart := len(lines) - m.bottomBarRows()
	barStart = max(barStart, 0)
	spaceAbove := barStart
	spaceBelow := 0
	if m.height > len(lines) {
		spaceBelow = m.height - len(lines)
	}

	maxW := m.width - anchorCol
	maxW = max(maxW, 20)

	maxH := m.height - 4
	maxH = max(maxH, 3)
	naturalDropdown := cs.view(maxW, maxH)
	if naturalDropdown == "" {
		return rendered
	}

	dropLines := strings.Split(naturalDropdown, "\n")
	placeBelow := spaceBelow > 0 && len(dropLines) > spaceAbove

	if placeBelow {
		dropdown := cs.view(maxW, spaceBelow)
		if dropdown == "" {
			return rendered
		}
		dropLines = strings.Split(dropdown, "\n")
		insertStart := len(lines)
		m.recordDropdownHit(cs, anchorCol, insertStart, dropLines)
		for len(lines) < insertStart+len(dropLines) {
			lines = append(lines, "")
		}
		for idx, line := range dropLines {
			lineIdx := insertStart + idx
			if lineIdx >= len(lines) {
				break
			}
			lines[lineIdx] = overlayAt(lines[lineIdx], line, anchorCol, m.width)
		}
		return strings.Join(lines, "\n")
	}

	if spaceAbove > 0 {
		dropdown := cs.view(maxW, spaceAbove)
		if dropdown == "" {
			return rendered
		}
		dropLines = strings.Split(dropdown, "\n")
	}

	insertEnd := barStart
	insertStart := insertEnd - len(dropLines)
	insertStart = max(insertStart, 0)
	m.recordDropdownHit(cs, anchorCol, insertStart, dropLines)
	for idx, line := range dropLines {
		lineIdx := insertStart + idx
		if lineIdx < 0 || lineIdx >= len(lines) {
			continue
		}
		lines[lineIdx] = overlayAt(lines[lineIdx], line, anchorCol, m.width)
	}

	return strings.Join(lines, "\n")
}

// recordDropdownHit notes where a dropdown's item rows landed: they sit
// inside its border, below the top edge, as laid out by completionState.view.
func (m *Model) recordDropdownHit(cs *completionState, col, top int, dropLines []string) {
	if len(dropLines) == 0 || cs.viewRows <= 0 {
		return
	}
	m.hit.dropdownState = cs
	m.hit.dropdownFirst = cs.viewStart
	m.hit.dropdown = hitRect{x0: col + 1, y0: top + 1, x1: col + lipgloss.Width(dropLines[0]) - 1, y1: top + 1 + cs.viewRows}
}

func overlayAt(baseLine, overlayStr string, col, maxWidth int) string {
	col = max(col, 0)
	prefix := ansi.Truncate(baseLine, col, "")
	if pad := col - lipgloss.Width(prefix); pad > 0 {
		prefix += strings.Repeat(" ", pad)
	}
	line := prefix + overlayStr
	if maxWidth > 0 && lipgloss.Width(line) > maxWidth {
		line = ansi.Truncate(line, maxWidth, "")
	}
	return line
}

func (m *Model) maxVisibleItems() int {
	if m.height <= 0 {
		return -1
	}
	used := m.bottomBarRows()
	if header := m.menuHeader(); header != "" {
		used++
	}
	// The extract mode header lives in the bottom bar, so it is already
	// counted by bottomBarRows(); only non-extract subtitles add a top row.
	if current := m.currentLevel(); current != nil && current.Subtitle != "" && !subtitleInBottomBar(current) {
		used++
	}
	if info := m.currentInfo(); info != "" {
		used += 2
	}
	if m.showFooter {
		used += 2
	}
	// In side-by-side mode the full height is available for the left column;
	// no preview rows need to be reserved. Same when previews are disabled
	// outright — viewVertical skips rendering them either way.
	if !m.hasSidePreview() && !m.noPreview {
		if preview := m.activePreview(); shouldRenderPreview(preview) {
			used += 2 // blank separator + title line
			if preview.err != "" {
				used++ // one line for the error text
			} else {
				displayLines, _ := previewDisplayLines(preview)
				used += len(displayLines)
			}
		} else if current := m.currentLevel(); current != nil {
			kind := previewKindForLevel(current.ID)
			if kind != previewKindNone && kind != previewKindLayout {
				// Reserve space for the preview that is about to load.
				used += 3 // blank + title + "Loading preview…"
			}
		}
	}
	remain := m.height - used
	if remain < 1 {
		return 1
	}
	return remain
}

func (m *Model) setInfo(message string) {
	m.infoMsg = message
	m.infoExpire = time.Now().Add(5 * time.Second)
}

func (m *Model) clearInfo() {
	if m.infoMsg == "" {
		return
	}
	if !m.infoExpire.IsZero() && time.Now().Before(m.infoExpire) {
		return
	}
	m.infoMsg = ""
	m.infoExpire = time.Time{}
}

func (m *Model) forceClearInfo() {
	m.infoMsg = ""
	m.infoExpire = time.Time{}
}

func (m *Model) currentInfo() string {
	if m.infoMsg != "" && !m.infoExpire.IsZero() && time.Now().After(m.infoExpire) {
		m.infoMsg = ""
		m.infoExpire = time.Time{}
	}
	return m.infoMsg
}

func limitHeight(lines []styledLine, height, width int) []styledLine {
	if height <= 0 || len(lines) <= height {
		return lines
	}
	if height == 1 {
		return []styledLine{{text: truncateText("…", width)}}
	}
	trimmed := make([]styledLine, 0, height)
	trimmed = append(trimmed, lines[:height-1]...)
	trimmed = append(trimmed, styledLine{text: truncateText("…", width)})
	return trimmed
}

func applyWidth(lines []styledLine, width int) []styledLine {
	if width <= 0 {
		return lines
	}
	result := make([]styledLine, len(lines))
	for i, line := range lines {
		text := line.text
		// Reserve visible columns for any pre-rendered suffix so truncation of
		// the main text accounts for the scrollbar cell or similar.
		cap := width
		if line.suffix != "" {
			cap = width - lipgloss.Width(line.suffix)
			cap = max(cap, 0)
		}
		if line.raw {
			w := lipgloss.Width(text)
			if w > cap {
				text = ansi.Truncate(text, cap-1, "…")
			}
		} else {
			text = truncateText(text, cap)
		}
		result[i] = styledLine{
			text:          text,
			style:         line.style,
			prefixStyle:   line.prefixStyle,
			highlightFrom: line.highlightFrom,
			raw:           line.raw,
			suffix:        line.suffix,
		}
	}
	return result
}

func renderLines(lines []styledLine) string {
	out := make([]string, len(lines))
	for i, line := range lines {
		text := line.text
		if line.raw {
			// Text already contains ANSI escapes; pass through as-is.
			out[i] = text + line.suffix
			continue
		}
		runes := []rune(text)
		if line.highlightFrom > 0 && line.highlightFrom < len(runes) {
			head := string(runes[:line.highlightFrom])
			tail := string(runes[line.highlightFrom:])
			if line.prefixStyle != nil {
				head = line.prefixStyle.Render(head)
			}
			if line.style != nil {
				tail = line.style.Render(tail)
			}
			text = head + tail
		} else if line.style != nil {
			text = line.style.Render(text)
		}
		out[i] = text + line.suffix
	}
	return strings.Join(out, "\n")
}

func truncateText(text string, width int) string {
	if width <= 0 {
		return text
	}
	runes := []rune(text)
	if len(runes) <= width {
		return text
	}
	if width == 1 {
		return string(runes[:1])
	}
	return string(runes[:width-1]) + "…"
}

// attachFormCursor lifts a form's relative *tea.Cursor (already containing
// shape/color/blink and column relative to the input field's start) and
// translates Y by the input row within the form's rendered content. Forms
// render at column 0, so X is unchanged.
func attachFormCursor(v *tea.View, c *tea.Cursor, inputRow int) {
	if c == nil {
		return
	}
	c.Position.Y += inputRow
	v.Cursor = c
}

// attachFilterCursor sets v.Cursor on the prompt row at the column reported
// by promptCursorColumn. The caller passes promptRow because the renderer
// (viewVertical / viewSideBySide) is the only thing that knows where it
// placed the bottom bar — viewVertical doesn't pad short menus, so the
// prompt's row depends on the rendered content length.
//
// The cursor is shown whenever promptCursorColumn returns ok (currently:
// any non-nil current level — including empty-filter, since the user can
// type). Cases with a nil level leave v.Cursor untouched.
func (m *Model) attachFilterCursor(v *tea.View, promptRow int) {
	if m.confirmState != nil {
		return
	}
	current := m.currentLevel()
	col, ok := promptCursorColumn(current)
	if !ok {
		return
	}
	row := max(promptRow, 0)
	v.Cursor = &tea.Cursor{
		Position: tea.Position{X: col, Y: row},
		Shape:    tea.CursorBlock,
		Blink:    true,
	}
}
