package ui

import (
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

const (
	completionMaxVisible      = 10
	completionMaxContentWidth = 50 // hard cap on popup content width, regardless of terminal size
)

// OptionScope categorises a tmux option by its primary scope. Blank means
// "unknown/not an option" and suppresses scope-specific styling.
type OptionScope string

const (
	ScopeServer  OptionScope = "server"
	ScopeSession OptionScope = "session"
	ScopeWindow  OptionScope = "window"
	ScopePane    OptionScope = "pane"
	ScopeUser    OptionScope = "user"
	ScopeHook    OptionScope = "hook"
)

type completionItem struct {
	Value       string
	Label       string
	Description string
	Scope       OptionScope
}

type CompletionOptions struct {
	Items        []string
	Labels       map[string]string
	Descriptions map[string]string
	Scopes       map[string]OptionScope
	ArgType      string
	TypeLabel    string
	Prefix       string
	AnchorCol    int
}

// completionState tracks the argument completion dropdown state.
type completionState struct {
	visible   bool
	items     []completionItem
	filtered  []completionItem
	cursor    int
	prefix    string
	anchorCol int
	argType   string
	typeLabel string

	// viewStart and viewRows describe the item rows of the last view call,
	// so a mouse click on a row can be mapped back to its candidate.
	viewStart, viewRows int
}

func newCompletionState(opts CompletionOptions) *completionState {
	detailedItems := make([]completionItem, 0, len(opts.Items))
	for _, item := range opts.Items {
		label := item
		if opts.Labels != nil && opts.Labels[item] != "" {
			label = opts.Labels[item]
		}
		description := ""
		if opts.Descriptions != nil {
			description = opts.Descriptions[item]
		}
		var scope OptionScope
		if opts.Scopes != nil {
			scope = opts.Scopes[item]
		}
		detailedItems = append(detailedItems, completionItem{
			Value:       item,
			Label:       label,
			Description: description,
			Scope:       scope,
		})
	}
	return newCompletionStateWithItems(detailedItems, opts.ArgType, opts.TypeLabel, opts.AnchorCol)
}

func newCompletionStateWithItems(items []completionItem, argType, typeLabel string, anchorCol int) *completionState {
	cs := &completionState{
		visible:   len(items) > 0,
		items:     slices.Clone(items),
		anchorCol: anchorCol,
		argType:   argType,
		typeLabel: typeLabel,
	}
	for idx := range cs.items {
		if cs.items[idx].Label == "" {
			cs.items[idx].Label = cs.items[idx].Value
		}
	}
	cs.filtered = slices.Clone(cs.items)
	return cs
}

func (cs *completionState) applyFilter(prefix string) {
	if cs == nil {
		return
	}
	cs.prefix = prefix
	cs.filtered = cs.filtered[:0]

	if prefix == "" {
		cs.filtered = append(cs.filtered, cs.items...)
		cs.cursor = 0
		cs.visible = len(cs.filtered) > 0
		return
	}

	lower := strings.ToLower(prefix)
	for _, item := range cs.items {
		if strings.HasPrefix(strings.ToLower(item.Value), lower) {
			cs.filtered = append(cs.filtered, item)
		}
	}
	if cs.cursor >= len(cs.filtered) {
		cs.cursor = 0
	}
	cs.visible = len(cs.filtered) > 0
}

func (cs *completionState) moveDown() {
	if cs == nil || len(cs.filtered) == 0 {
		return
	}
	if cs.cursor < len(cs.filtered)-1 {
		cs.cursor++
		return
	}
	cs.cursor = 0
}

func (cs *completionState) moveUp() {
	if cs == nil || len(cs.filtered) == 0 {
		return
	}
	if cs.cursor > 0 {
		cs.cursor--
		return
	}
	cs.cursor = len(cs.filtered) - 1
}

// pageStep returns the number of rows a page-up/page-down should move. It is
// sized to the visible viewport of the dropdown — the same completionMaxVisible
// constant used when rendering — clamped to at least 1.
func (cs *completionState) pageStep() int {
	return max(completionMaxVisible, 1)
}

// movePageDown advances the cursor by one viewport, clamping at the last item.
func (cs *completionState) movePageDown() {
	if cs == nil || len(cs.filtered) == 0 {
		return
	}
	cs.cursor += cs.pageStep()
	if cs.cursor >= len(cs.filtered) {
		cs.cursor = len(cs.filtered) - 1
	}
}

// movePageUp retreats the cursor by one viewport, clamping at the first item.
func (cs *completionState) movePageUp() {
	if cs == nil || len(cs.filtered) == 0 {
		return
	}
	cs.cursor -= cs.pageStep()
	cs.cursor = max(cs.cursor, 0)
}

func (cs *completionState) selected() string {
	if cs == nil || len(cs.filtered) == 0 || cs.cursor < 0 || cs.cursor >= len(cs.filtered) {
		return ""
	}
	return cs.filtered[cs.cursor].Value
}

func (cs *completionState) selectedDescription() string {
	if cs == nil || len(cs.filtered) == 0 || cs.cursor < 0 || cs.cursor >= len(cs.filtered) {
		return ""
	}
	return cs.filtered[cs.cursor].Description
}

func (cs *completionState) hasExactMatch(prefix string) bool {
	if cs == nil || prefix == "" {
		return false
	}
	return slices.ContainsFunc(cs.filtered, func(item completionItem) bool {
		return strings.EqualFold(item.Value, prefix)
	})
}

func (cs *completionState) ghostHint(typedPrefix string) string {
	if cs == nil || len(cs.filtered) == 0 {
		return ""
	}

	selected := cs.selected()
	if selected == "" {
		return ""
	}
	if typedPrefix == "" {
		return selected
	}

	selectedRunes := []rune(selected)
	prefixRunes := []rune(typedPrefix)
	if len(prefixRunes) > len(selectedRunes) {
		return ""
	}
	if strings.HasPrefix(strings.ToLower(selected), strings.ToLower(typedPrefix)) {
		return string(selectedRunes[len(prefixRunes):])
	}
	return ""
}

func (cs *completionState) view(maxWidth, maxHeight int) string {
	if cs == nil || len(cs.filtered) == 0 {
		return ""
	}
	start, visible := cs.visibleWindow(maxHeight)
	cs.viewStart, cs.viewRows = start, len(visible)
	cols := cs.columns(maxWidth)

	itemStyle := styles.CompletionItem
	if itemStyle == nil {
		fallback := lipgloss.NewStyle()
		itemStyle = &fallback
	}
	selectedStyle := styles.CompletionSelected
	if selectedStyle == nil {
		fallback := lipgloss.NewStyle().Reverse(true)
		selectedStyle = &fallback
	}
	borderColor := lipgloss.Color("240")
	if styles.CompletionBorder != nil {
		borderColor = styles.CompletionBorder.GetForeground()
	}

	lines := make([]string, 0, len(visible))
	for idx, item := range visible {
		segStyle := itemStyle
		if start+idx == cs.cursor {
			segStyle = selectedStyle
		}
		lines = append(lines, cols.renderRow(item, segStyle))
	}
	listBlock := strings.Join(lines, "\n")

	// Render the scrollbar as its own column, then join it beside the item
	// block. This keeps the scrollbar strictly outside each row's styled body
	// so selection highlighting cannot bleed into it.
	if scrollCells := renderScrollbar(len(cs.filtered), len(visible), start); scrollCells != nil {
		cellStyle := lipgloss.NewStyle().Foreground(borderColor)
		cellStrs := make([]string, len(scrollCells))
		for i, c := range scrollCells {
			cellStrs[i] = cellStyle.Render(string(c))
		}
		listBlock = lipgloss.JoinHorizontal(lipgloss.Top, listBlock, strings.Join(cellStrs, "\n"))
	}

	popup := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(borderColor).
		Render(listBlock)

	// Render the selected item's full description underneath the popup
	// (outside the border) when it would otherwise be truncated in the
	// second column, giving the user unclipped help text.
	if desc := cs.selectedDescription(); desc != "" {
		helpLine := " " + renderScopeColouredText(desc, styles.FilterPlaceholder) + " "
		popup = lipgloss.JoinVertical(lipgloss.Left, popup, helpLine)
	}
	return popup
}

// visibleWindow returns the candidates that fit in maxHeight rows, scrolled
// so the cursor is among them, and the index of the first.
func (cs *completionState) visibleWindow(maxHeight int) (int, []completionItem) {
	maxRows := completionMaxVisible
	if maxHeight > 0 && maxHeight < maxRows {
		maxRows = maxHeight
	}
	maxRows = max(maxRows, 1)
	start := 0
	if len(cs.filtered) > maxRows && cs.cursor >= maxRows {
		start = cs.cursor - maxRows + 1
	}
	return start, cs.filtered[start:min(start+maxRows, len(cs.filtered))]
}

// completionColumns is the dropdown's layout: a label column and, when any
// candidate has a description and there is room, a description column.
type completionColumns struct {
	label, description, content int
}

// columns measures the layout against the entire filtered candidate set, not
// just the rows on screen: measuring only those makes the popup reflow as the
// user scrolls, because the widest row drifts in and out of the viewport.
func (cs *completionState) columns(maxWidth int) completionColumns {
	cols := completionColumns{label: 1}
	for _, item := range cs.filtered {
		cols.label = max(cols.label, lipgloss.Width(item.Label))
		cols.description = max(cols.description, lipgloss.Width(item.Description))
	}
	// Caps from tightest to loosest: the fixed cap, then the terminal's.
	capWidth := completionMaxContentWidth
	if termCap := maxWidth - 4; maxWidth > 0 && termCap > 0 && termCap < capWidth {
		capWidth = termCap
	}
	if capWidth > 0 {
		cols.label = min(cols.label, capWidth)
		if cols.description > 0 {
			cols.description = min(cols.description, max(capWidth-cols.label-2, 0))
		}
	}
	cols.content = cols.label
	if cols.description > 0 {
		cols.content += 2 + cols.description
	}
	return cols
}

// renderRow draws one candidate in segStyle, the plain or the selected style.
func (c completionColumns) renderRow(item completionItem, segStyle *lipgloss.Style) string {
	label := ansi.Truncate(item.Label, c.label, "…")
	if pad := c.label - lipgloss.Width(label); pad > 0 {
		label += strings.Repeat(" ", pad)
	}
	// Compose the scope foreground over the segment background so the
	// selected row keeps its scope colour instead of being repainted in
	// the segment's own foreground.
	labelStyle := *segStyle
	if scopeStyle := scopeStyleFor(item.Scope); scopeStyle != nil {
		composed := *scopeStyle
		labelStyle = composed.Inherit(*segStyle)
	}
	// Render each segment independently so an inner ANSI reset from the
	// scope-coloured label cannot kill the segment background of the
	// surrounding cells.
	line := segStyle.Render(" ") + labelStyle.Render(label)
	used := lipgloss.Width(label)
	if c.description > 0 {
		description := ansi.Truncate(item.Description, c.description, "…")
		line += segStyle.Render("  ") + renderScopeColouredText(description, segStyle)
		used += 2 + lipgloss.Width(description)
	}
	if pad := c.content - used; pad > 0 {
		line += segStyle.Render(strings.Repeat(" ", pad))
	}
	return line + segStyle.Render(" ")
}

// scopeStyleFor returns the theme style for an OptionScope or nil when
// the scope is empty/unknown. The returned style is safe to call Render
// on; a nil result means "no scope-specific styling applies".
func scopeStyleFor(scope OptionScope) *lipgloss.Style {
	switch scope {
	case ScopeServer:
		return styles.OptionScopeServer
	case ScopeSession:
		return styles.OptionScopeSession
	case ScopeWindow:
		return styles.OptionScopeWindow
	case ScopePane:
		return styles.OptionScopePane
	case ScopeUser:
		return styles.OptionScopeUser
	case ScopeHook:
		return styles.OptionScopeHook
	}
	return nil
}

// renderScopeColouredText returns text with recognised scope words
// (server, session, window, pane, user, hook and their plurals)
// rendered in their theme colour. Non-scope words are rendered with
// baseStyle. If baseStyle is nil, non-scope words are left unstyled.
// The text is lowercased before rendering so that capitalised scope
// words (e.g. "Pane") are matched correctly.
// Spaces between words are also rendered with baseStyle so the
// background colour is continuous.
func renderScopeColouredText(text string, baseStyle *lipgloss.Style) string {
	text = strings.ToLower(text)
	words := strings.Fields(text)
	sep := " "
	if baseStyle != nil {
		sep = baseStyle.Render(" ")
	}
	parts := make([]string, 0, len(words))
	for _, w := range words {
		bare := strings.TrimRight(w, ",.")
		if scope, ok := scopeWords[bare]; ok {
			if ss := scopeStyleFor(scope); ss != nil {
				// Compose scope foreground over the base style so the
				// scope word inherits the base background instead of
				// resetting to default (black).
				renderStyle := *ss
				if baseStyle != nil {
					renderStyle = ss.Inherit(*baseStyle)
				}
				coloured := renderStyle.Render(bare)
				if bare != w {
					if baseStyle != nil {
						coloured += baseStyle.Render(w[len(bare):])
					} else {
						coloured += w[len(bare):]
					}
				}
				parts = append(parts, coloured)
				continue
			}
		}
		if baseStyle != nil {
			parts = append(parts, baseStyle.Render(w))
		} else {
			parts = append(parts, w)
		}
	}
	return strings.Join(parts, sep)
}
