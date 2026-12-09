package main

import (
	"fmt"
	"image/color"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

var (
	panelBG     = color.RGBA{R: 54, G: 50, B: 47, A: 255}
	accent      = ansi.NewStyle().Bold().ForegroundColor(color.RGBA{R: 255, G: 165, B: 90, A: 255})
	panelTitle  = accent.BackgroundColor(panelBG)
	panelText   = ansi.NewStyle().ForegroundColor(color.RGBA{R: 244, G: 228, B: 196, A: 255}).BackgroundColor(panelBG)
	panelMuted  = ansi.NewStyle().ForegroundColor(color.RGBA{R: 185, G: 172, B: 151, A: 255}).BackgroundColor(panelBG)
	panelFolder = ansi.NewStyle().ForegroundColor(color.RGBA{R: 169, G: 206, B: 186, A: 255}).BackgroundColor(panelBG)
	panelBorder = ansi.NewStyle().ForegroundColor(color.RGBA{R: 133, G: 120, B: 104, A: 255}).BackgroundColor(panelBG)
	selectedRow = panelText.Bold().BackgroundColor(color.RGBA{R: 101, G: 76, B: 53, A: 255})
)

func (m *browser) compact() bool { return m.width < 36 || m.height < 12 }

func (m *browser) rows() int {
	if m.compact() {
		return max(0, m.height-3)
	}
	entries, _, _ := m.visibleEntries()
	lines, _ := m.textPanel()
	return min(max(6, len(entries), len(lines)), 18, m.height-9)
}

func (m *browser) View() tea.View {
	view := tea.NewView("")
	view.AltScreen = true
	view.MouseMode = tea.MouseModeCellMotion
	if m.width <= 0 || m.height <= 0 {
		return view
	}

	title, breadcrumb := "Aliases", "MinIO connections"
	if m.loc.alias != "" {
		title, breadcrumb = "Buckets", printable(strings.TrimSuffix(m.loc.target(), "/"))
	}
	if m.loc.bucket != "" {
		title = "Objects"
	}
	if m.pattern != "" {
		title = "Search · " + printable(m.pattern)
	}
	if m.details != nil {
		title = "Metadata"
	}
	if m.picker != nil {
		title = fmt.Sprintf("Choose folder · %d file(s)", len(m.picker.files))
		breadcrumb = printable(m.picker.dir)
	}
	if m.provider != nil {
		title, breadcrumb = "Add Provider", "S3-compatible endpoint · use read-only credentials"
	}
	if m.help != nil {
		title, breadcrumb = "Shortcuts · "+title, "Scroll with j/k · Esc to close"
	}

	width, _, bodyTop := m.listPosition()
	footer, _, _ := m.footer()
	if m.compact() {
		rows, summary := m.body(m.width)
		lines := append([]string{accent.Styled(ansi.Truncate(title+" · READ ONLY", m.width, "…"))}, rows...)
		lines = append(lines, m.statusLine(m.width, summary), footer)
		view.SetContent(strings.Join(lines[:min(len(lines), m.height)], "\n"))
		return view
	}

	inner := width
	width += 4
	rows, summary := m.body(inner)
	edge := panelBorder.Styled("│")
	row := func(text string) string {
		return edge + panelText.Styled(" ") + text + panelText.Styled(" ") + edge
	}
	title = ansi.Truncate(" "+title+" ", width-6, "…")
	card := []string{
		panelBorder.Styled("╭─") + panelTitle.Styled(title) + panelBorder.Styled(strings.Repeat("─", width-3-ansi.StringWidth(title))+"╮"),
		row(panelMuted.Styled(fill(keepEnd(breadcrumb, inner), inner))),
		row(panelText.Styled(strings.Repeat(" ", inner))),
	}
	columns := "  NAME"
	if m.help != nil {
		columns = "  KEYBOARD SHORTCUTS"
	} else if m.provider != nil {
		columns = "  CONFIGURATION"
	} else if m.picker != nil {
		columns = "  LOCAL FOLDERS"
	} else if m.details != nil {
		columns = "  OBJECT DETAILS"
	} else if m.loc.bucket != "" {
		columns = nameAndSize("      NAME", "SIZE", inner)
	}
	card = append(card, row(panelMuted.Styled(fill(columns, inner))))
	for _, line := range rows {
		card = append(card, row(line))
	}
	card = append(card,
		row(panelBorder.Styled(strings.Repeat("─", inner))),
		row(m.statusLine(inner, summary)),
		panelBorder.Styled("╰"+strings.Repeat("─", width-2)+"╯"),
	)

	screen := make([]string, m.height)
	screen[0] = center(accent.Styled("lazymcli")+"  ·  READ ONLY", m.width)
	top := bodyTop - 4
	for i, line := range card {
		screen[top+i] = center(line, m.width)
	}
	screen[m.height-1] = footer
	view.SetContent(strings.Join(screen, "\n"))
	return view
}

func (m *browser) listPosition() (width, x, y int) {
	if m.compact() {
		return m.width, 0, 1
	}
	cardWidth := min(88, m.width-4)
	return cardWidth - 4, (m.width-cardWidth)/2 + 2, 5 + (m.height-9-m.rows())/2
}

func (m *browser) listStart(count, selected, offset int) int {
	rows := max(1, m.rows())
	// Keep the selection visible, then clamp the window to the list.
	start := min(max(selected-rows+1, offset), selected)
	return min(max(0, start), max(0, count-rows))
}

func (m *browser) visibleEntries() ([]entry, *int, *int) {
	if m.picker != nil {
		return m.picker.folders, &m.picker.selected, &m.picker.offset
	}
	if m.filtered != nil {
		return m.filtered, &m.selected, &m.offset
	}
	return m.entries, &m.selected, &m.offset
}

func (m *browser) textPanel() ([]string, *int) {
	if m.help != nil {
		return m.help, &m.helpOffset
	}
	return m.details, &m.detailOffset
}

func (m *browser) body(width int) ([]string, string) {
	if m.provider != nil && m.help == nil {
		return m.providerRows(width), "Tab or click to switch fields"
	}
	entries, selected, offset := m.visibleEntries()
	text, textOffset := m.textPanel()
	count := len(entries)
	if text != nil {
		count = len(text)
	}
	rows := m.rows()
	start := m.listStart(count, *selected, *offset)
	if text != nil {
		start = min(*textOffset, max(0, count-rows))
	}
	end := min(start+rows, count)
	lines := make([]string, 0, rows)
	for i := start; i < end; i++ {
		if text != nil {
			lines = append(lines, panelText.Styled(fill("  "+text[i], width)))
			continue
		}
		e := entries[i]
		style, marker := panelText, "  "
		if e.folder {
			style = panelFolder
		}
		if i == *selected {
			style, marker = selectedRow, "▸ "
		}
		var checkbox string
		if m.loc.bucket != "" && m.picker == nil {
			checkbox = "    "
			if !e.folder {
				checkbox = "[ ] "
				if m.marked[e.target] {
					checkbox = "[✓] "
				}
			}
		}
		name := marker + checkbox + printable(e.name)
		if !e.folder && width >= 24 {
			name = nameAndSize(name, sizeLabel(e.size), width)
		}
		lines = append(lines, style.Styled(fill(name, width)))
	}
	for len(lines) < rows {
		lines = append(lines, panelText.Styled(strings.Repeat(" ", width)))
	}
	var rangeLabel string
	if rows > 0 && count > rows {
		rangeLabel = fmt.Sprintf("%d–%d / %d", start+1, end, count)
	}
	if text != nil {
		return lines, rangeLabel
	}
	if m.picker != nil {
		return lines, "Save here: " + printable(m.picker.dir)
	}
	if m.filter != "" {
		matches := count
		if m.loc.alias != "" {
			matches-- // Exclude parent row.
		}
		summary := fmt.Sprintf("%d matches · Filter: %s", max(0, matches), m.filter)
		if len(m.marked) > 0 {
			summary = fmt.Sprintf("%d marked total · %s", len(m.marked), summary)
		}
		return lines, summary
	}
	if len(m.marked) > 0 {
		summary := fmt.Sprintf("%d marked", len(m.marked))
		if rangeLabel != "" {
			summary += " · " + rangeLabel
		}
		return lines, summary
	}
	if rangeLabel != "" {
		return lines, rangeLabel
	}
	if m.loc.alias != "" {
		count = max(0, count-1) // Exclude the parent row.
	}
	if count == 0 {
		if m.pattern != "" {
			return lines, "No matches"
		}
		return lines, "No entries"
	}
	return lines, fmt.Sprintf("%d entries", count)
}

func (m *browser) providerRows(width int) []string {
	p := m.provider
	rows := m.rows()
	start := m.listStart(len(providerLabels), p.focus, p.focus-rows/2)
	lines := make([]string, 0, rows)
	for i := start; i < min(start+rows, len(providerLabels)); i++ {
		label := providerLabels[i] + ": "
		value := p.values[i]
		if i >= 2 && value != "" {
			value = "••••••"
		}
		style := panelText
		if i == p.focus {
			style = selectedRow
			value += "▏"
		}
		lines = append(lines, style.Styled(fill(label+keepEnd(value, max(0, width-len(label))), width)))
	}
	for len(lines) < rows {
		lines = append(lines, panelText.Styled(strings.Repeat(" ", width)))
	}
	return lines
}

func (m *browser) statusLine(width int, summary string) string {
	if m.help != nil {
		return panelMuted.Styled(fill(summary, width))
	}
	switch m.prompt {
	case "search", "filter", "folder", "download":
		label := "Find: "
		switch m.prompt {
		case "filter":
			label = "Filter: "
		case "folder":
			label = "Go to: "
		case "download":
			label = "Save as: "
		}
		return panelTitle.Styled(fill(label+keepEnd(m.input+"▏", max(0, width-len(label))), width))
	}
	if m.status != "" {
		return panelText.Styled(fill(m.status, width))
	}
	return panelMuted.Styled(fill(summary, width))
}

type shortcut struct{ label, key string }

func (m *browser) shortcuts() []shortcut {
	back := shortcut{"Esc Back", "esc"}
	if m.filter != "" {
		back.label = "Esc Clear Filter"
	}
	switch {
	case m.help != nil:
		return []shortcut{{"Esc Close Help", "esc"}}
	case m.prompt == "filter":
		return []shortcut{{"Enter Apply", "enter"}, {"Esc Cancel", "esc"}, {"Ctrl+U Clear", "ctrl+u"}}
	case m.prompt == "search":
		return []shortcut{{"Enter Search", "enter"}, {"Esc Cancel", "esc"}, {"Ctrl+U Clear", "ctrl+u"}}
	case m.prompt == "download":
		return []shortcut{{"Enter Save", "enter"}, {"Esc Cancel", "esc"}, {"Ctrl+U Clear", "ctrl+u"}}
	case m.prompt == "folder":
		return []shortcut{{"Enter Open Folder", "enter"}, {"Esc Cancel", "esc"}, {"Ctrl+U Clear", "ctrl+u"}}
	case m.cancel != nil:
		return []shortcut{{"Esc Cancel", "esc"}, {"q Quit", "q"}}
	case m.provider != nil:
		return []shortcut{{"Save Provider", "save-provider"}, {"Esc Cancel", "esc"}, {"Tab Next Field", "tab"}, {"Ctrl+U Clear", "ctrl+u"}}
	case m.details != nil:
		return []shortcut{{"Esc Back", "esc"}, {"q Quit", "q"}}
	case m.picker != nil:
		actions := []shortcut{{"s Save Here", "s"}, {"Esc Back", "esc"}, {"p Go to Path", "p"}}
		if len(m.picker.files) == 1 {
			actions = append(actions, shortcut{"n Save As", "n"})
		}
		return actions
	case m.loc.bucket != "":
		return []shortcut{{"d Download", "d"}, {"a All/None", "a"}, back, {"Enter Open", "enter"}, {"/ Search", "/"}, {"r Refresh", "r"}, {"q Quit", "q"}}
	case m.loc.alias == "":
		if m.filter != "" {
			return []shortcut{{"a Add Provider", "a"}, back, {"r Refresh", "r"}, {"q Quit", "q"}}
		}
		return []shortcut{{"a Add Provider", "a"}, {"r Refresh", "r"}, {"q Quit", "q"}}
	default:
		return []shortcut{back, {"r Refresh", "r"}, {"q Quit", "q"}}
	}
}

func (m *browser) openHelp() {
	var lines []string
	for _, action := range m.shortcuts() {
		lines = append(lines, action.label)
	}
	switch {
	case m.prompt != "" || m.provider != nil:
		lines = append(lines, "Backspace  Delete last character")
		if m.provider != nil {
			lines = append(lines, "Shift+Tab  Previous field", "Enter  Next field / save")
		}
	default:
		switch {
		case m.details != nil:
			lines = append(lines, "y  Copy object path")
		case m.picker != nil:
			lines = append(lines, "l / Enter  Open folder", "h / Left  Parent folder")
		default:
			lines = append(lines, "f  Filter current list")
			if m.loc.alias != "" {
				lines = append(lines, "h / Left  Go back")
			}
			if m.loc.bucket == "" {
				lines = append(lines, "l / Enter  Open selection")
			} else {
				lines = append(lines, "l / Right  Open selection", "Space  Mark object", "y  Copy object path")
			}
		}
		lines = append(lines,
			"j/k or arrows  Move one row",
			"Ctrl+D  Half page down",
			"u / Ctrl+U  Half page up",
			"Ctrl+F/B  Full page down/up",
			"PgDn/PgUp  Full page down/up",
			"gg/G or Home/End  Top/bottom")
	}
	m.help, m.helpOffset = lines, 0
}

const shortcutGap = " · "

func (m *browser) footer() (string, []shortcut, int) {
	actions := m.shortcuts()
	if m.cancel == nil && m.help == nil {
		actions = slices.Insert(actions, min(2, len(actions)), shortcut{"? Help", "help"})
	}
	var labels []string
	width := 0
	for i, action := range actions {
		extra := ansi.StringWidth(action.label)
		if i > 0 {
			extra += ansi.StringWidth(shortcutGap)
		}
		if width+extra > m.width {
			break
		}
		labels = append(labels, ansi.NewStyle().Underline(true).Styled(action.label))
		width += extra
	}
	text := strings.Join(labels, shortcutGap)
	if m.compact() {
		return text, actions[:len(labels)], 0
	}
	return center(text, m.width), actions[:len(labels)], (m.width - width) / 2
}

func (m *browser) click(mouse tea.Mouse) tea.Cmd {
	if mouse.Button != tea.MouseLeft || m.width <= 0 || m.height < 3 {
		return nil
	}
	m.pendingG = false
	if mouse.Y == m.height-1 {
		_, actions, x := m.footer()
		for _, action := range actions {
			end := x + ansi.StringWidth(action.label)
			if mouse.X >= x && mouse.X < end {
				return m.key(action.key, "")
			}
			x = end + ansi.StringWidth(shortcutGap)
		}
	}
	if m.cancel != nil || m.prompt != "" || m.details != nil || m.help != nil {
		return nil
	}
	width, x, y := m.listPosition()
	if mouse.X < x || mouse.X >= x+width || mouse.Y < y || mouse.Y >= y+m.rows() {
		return nil
	}
	if m.provider != nil {
		focus := m.provider.focus
		if i := m.listStart(len(providerLabels), focus, focus-m.rows()/2) + mouse.Y - y; i < len(providerLabels) {
			m.provider.focus = i
		}
		return nil
	}
	entries, selected, offset := m.visibleEntries()
	start := m.listStart(len(entries), *selected, *offset)
	i := start + mouse.Y - y
	if i >= len(entries) {
		return nil
	}
	*selected, *offset = i, start
	if m.picker == nil && m.loc.bucket != "" && !entries[i].folder {
		if mouse.X >= x+2 && mouse.X < x+5 {
			return m.key("space", "")
		}
		return nil // Select the file so Download can act on it.
	}
	return m.key("enter", "")
}

func nameAndSize(name, size string, width int) string {
	column := max(12, len(size)+2)
	return fill(name, width-column) + strings.Repeat(" ", column-len(size)) + size
}

func fill(text string, width int) string {
	text = ansi.Truncate(text, width, "…")
	return text + strings.Repeat(" ", width-ansi.StringWidth(text))
}

func keepEnd(text string, width int) string {
	if width == 0 {
		return ""
	}
	if overflow := ansi.StringWidth(text) - width; overflow > 0 {
		return ansi.TruncateLeft(text, overflow+1, "…")
	}
	return text
}

func center(text string, width int) string {
	return strings.Repeat(" ", max(0, (width-ansi.StringWidth(text))/2)) + text
}
