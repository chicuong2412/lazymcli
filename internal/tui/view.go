package tui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"lazymcli/internal/mcli"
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
	t := m.currentTheme()
	view.BackgroundColor, view.ForegroundColor = t.canvasBG, t.canvasFG

	title, breadcrumb := "Aliases", "MinIO connections"
	if m.loc.Alias != "" {
		title, breadcrumb = "Buckets", printable(strings.TrimSuffix(m.loc.Target(), "/"))
	}
	if m.loc.Bucket != "" {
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
	if p := m.upload; p != nil {
		title = fmt.Sprintf("Select files · %d marked", len(p.files))
		breadcrumb = printable(p.local.dir)
		if p.pickingDestination {
			title = fmt.Sprintf("Upload destination · %d file(s)", len(p.files))
			breadcrumb = "MinIO connections"
			if p.destination.Alias != "" {
				breadcrumb = printable(p.destination.Target())
			}
		}
	}
	if m.provider != nil {
		title, breadcrumb = "Add Provider", "S3-compatible endpoint"
	}
	if m.choosingTheme && m.compact() {
		title, breadcrumb = "Choose Theme", "Move to preview · click to apply"
	}

	width, _, bodyTop := m.listPosition()
	footer, _, _ := m.footer()
	if m.compact() {
		if m.help != nil {
			lines := []string{t.accent.Styled(fill("Keybindings", m.width)), m.helpFilterLine(m.width)}
			lines = append(lines, m.helpRows(m.width)...)
			lines = append(lines, footer)
			view.SetContent(strings.Join(lines[:min(len(lines), m.height)], "\n"))
			return view
		}
		rows, summary := m.body(m.width)
		if totals := m.folderSummary(); totals != "" {
			summary = totals + " · " + summary
		}
		if m.upload != nil {
			summary = keepEnd(breadcrumb, m.width)
		}
		lines := append([]string{t.accent.Styled(ansi.Truncate(title, m.width, "…"))}, rows...)
		lines = append(lines, m.statusLine(m.width, summary), footer)
		view.SetContent(strings.Join(lines[:min(len(lines), m.height)], "\n"))
		return view
	}

	inner := width
	width += 4
	rows, summary := m.body(inner)
	edge := t.border.Styled("│")
	row := func(text string) string {
		return edge + t.text.Styled(" ") + text + t.text.Styled(" ") + edge
	}
	title = ansi.Truncate(" "+title+" ", width-6, "…")
	card := []string{
		t.border.Styled("╭─") + t.title.Styled(title) + t.border.Styled(strings.Repeat("─", width-3-ansi.StringWidth(title))+"╮"),
		row(t.muted.Styled(fill(keepEnd(breadcrumb, inner), inner))),
		row(t.muted.Styled(fill(m.folderSummary(), inner))),
	}
	columns := "  NAME"
	if m.provider != nil {
		columns = "  CONFIGURATION"
	} else if m.picker != nil {
		columns = "  LOCAL FOLDERS"
	} else if m.upload != nil {
		columns = "  LOCAL FILES AND FOLDERS"
		if m.upload.pickingDestination {
			columns = "  REMOTE DESTINATIONS"
		}
	} else if m.details != nil {
		columns = "  OBJECT DETAILS"
	} else if m.loc.Bucket != "" {
		items := ""
		if m.pattern == "" {
			items = "ITEMS"
		}
		columns = objectColumns("      NAME", items, "SIZE", inner)
	}
	card = append(card, row(t.muted.Styled(fill(columns, inner))))
	for _, line := range rows {
		card = append(card, row(line))
	}
	divider := t.border.Styled(strings.Repeat("─", inner))
	if m.updateNotice != "" && m.help == nil {
		divider = t.title.Styled(fill(m.updateNotice, inner))
	}
	card = append(card,
		row(divider),
		row(m.statusLine(inner, summary)),
		t.border.Styled("╰"+strings.Repeat("─", width-2)+"╯"),
	)

	screen := make([]string, m.height)
	screen[0] = center(t.accent.Styled("lazymcli"), m.width)
	top := bodyTop - 4
	for i, line := range card {
		screen[top+i] = center(line, m.width)
	}
	if m.help != nil {
		m.drawHelpPopup(screen, footer)
	} else {
		if m.choosingTheme {
			m.drawThemePopup(screen)
		}
		screen[m.height-1] = footer
	}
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

func (m *browser) visibleEntries() ([]mcli.Entry, *int, *int) {
	if m.picker != nil {
		return m.picker.entries, &m.picker.selected, &m.picker.offset
	}
	if p := m.upload; p != nil {
		if p.pickingDestination {
			return p.remote, &p.remoteRow, &p.remoteOffset
		}
		return p.local.entries, &p.selected, &p.offset
	}
	if m.filtered != nil {
		return m.filtered, &m.selected, &m.offset
	}
	return m.entries, &m.selected, &m.offset
}

func (m *browser) textPanel() ([]string, *int) {
	return m.details, &m.detailOffset
}

func (m *browser) folderSummary() string {
	if m.picker != nil || m.upload != nil || m.details != nil || m.provider != nil || m.choosingTheme {
		return ""
	}
	if m.folderStats != nil {
		t := m.folderStats.Total
		return fmt.Sprintf("%s · %d files · %d folders", sizeLabel(t.Bytes), t.Files, t.Folders)
	}
	if m.cancelFolderStats != nil {
		return "Calculating folder totals…"
	}
	if m.folderStatsFailed {
		return "Folder totals unavailable · r to retry"
	}
	return ""
}

func (m *browser) body(width int) ([]string, string) {
	if m.choosingTheme && m.compact() {
		return m.themeRows(width, m.rows()), "Enter apply · Esc cancel"
	}
	if m.provider != nil {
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
	t := m.currentTheme()
	localUpload := m.upload != nil && !m.upload.pickingDestination
	objects := m.loc.Bucket != "" && m.picker == nil && m.upload == nil
	for i := start; i < end; i++ {
		if text != nil {
			lines = append(lines, t.text.Styled(fill("  "+text[i], width)))
			continue
		}
		e := entries[i]
		style, marker := t.text, "  "
		if e.Folder {
			style = t.folder
		}
		if i == *selected {
			style, marker = t.selected, "▸ "
		}
		var checkbox string
		if objects || localUpload {
			checkbox = "    "
			if !e.Folder {
				checkbox = "[ ] "
				if m.marked[e.Target] && objects || localUpload && slices.Contains(m.upload.files, e.Target) {
					checkbox = "[✓] "
				}
			}
		}
		name := marker + checkbox + printable(e.Name)
		if objects && width >= 24 {
			var items, size string
			if m.pattern == "" {
				items = " "
			}
			if !e.Folder {
				size = sizeLabel(e.Size)
				if items != "" {
					items = "1"
				}
			} else if e.Target != "" && m.folderStats != nil {
				folder, ok := m.folderStats.Children[strings.TrimSuffix(e.Name, "/")+"/"]
				if ok {
					items = strconv.FormatInt(folder.Files+folder.Folders, 10)
					size = sizeLabel(folder.Bytes)
				}
			}
			name = objectColumns(name, items, size, width)
		}
		lines = append(lines, style.Styled(fill(name, width)))
	}
	for len(lines) < rows {
		lines = append(lines, t.text.Styled(strings.Repeat(" ", width)))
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
	if p := m.upload; p != nil {
		switch {
		case !p.pickingDestination:
			return lines, "Space or click the checkbox to mark files"
		case p.destination.Bucket == "":
			return lines, "Open an alias and bucket to choose where to upload"
		default:
			return lines, "Open a folder or choose Upload Here"
		}
	}
	if m.filter != "" {
		matches := count
		if m.loc.Alias != "" {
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
	if m.loc.Alias != "" {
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

func (m *browser) themeRows(width, rows int) []string {
	start := m.themeStart()
	t := m.currentTheme()
	lines := make([]string, 0, rows)
	for i := start; i < min(start+rows, len(themes)); i++ {
		label := themes[i].name
		if i == m.theme {
			label += " (active)"
		}
		style, marker := t.text, "  "
		if i == m.themeCursor {
			style, marker = t.selected, "▸ "
		}
		lines = append(lines, style.Styled(fill(marker+label, width)))
	}
	for len(lines) < rows {
		lines = append(lines, t.text.Styled(strings.Repeat(" ", width)))
	}
	return lines
}

func (m *browser) themePopupPosition() (width, x, y int) {
	inner, _, bodyTop := m.listPosition()
	width = inner - 4
	return width, (m.width - width) / 2, bodyTop - 4 + (m.rows()+7-len(themes)-3)/2
}

func (m *browser) drawThemePopup(screen []string) {
	width, x, y := m.themePopupPosition()
	t := m.currentTheme()
	rows := m.themeRows(width-4, len(themes))
	hint := fill(center(ansi.Truncate("↑/↓ Preview · Enter Apply · Esc Cancel", width-4, "…"), width-4), width-4)
	rows = append(rows, t.muted.Styled(hint))
	m.drawPopup(screen, width, x, y, " Theme ", rows)
}

func (m *browser) drawPopup(screen []string, width, x, y int, title string, rows []string) {
	t := m.currentTheme()
	lines := []string{t.border.Styled("╭─") + t.title.Styled(title) + t.border.Styled(strings.Repeat("─", width-3-len(title))+"╮")}
	edge := t.border.Styled("│")
	pad := t.text.Styled(" ")
	for _, row := range rows {
		lines = append(lines, edge+pad+row+pad+edge)
	}
	lines = append(lines, t.border.Styled("╰"+strings.Repeat("─", width-2)+"╯"))
	for i, line := range lines {
		under := screen[y+i]
		left := fill(ansi.Cut(under, 0, x), x)
		right := ansi.Cut(under, x+width, m.width)
		// Leave a blank cell when the popup cuts through a wide character.
		gap := max(0, ansi.StringWidth(under)-x-width-ansi.StringWidth(right))
		screen[y+i] = left + line + strings.Repeat(" ", gap) + right
	}
}

func (m *browser) providerRows(width int) []string {
	p := m.provider
	t := m.currentTheme()
	rows := m.rows()
	start := m.listStart(len(providerLabels), p.focus, p.focus-rows/2)
	lines := make([]string, 0, rows)
	for i := start; i < min(start+rows, len(providerLabels)); i++ {
		label := providerLabels[i] + ": "
		value := p.values[i]
		if i >= 2 && value != "" {
			value = "••••••"
		}
		style := t.text
		if i == p.focus {
			style = t.selected
			value += "▏"
		}
		lines = append(lines, style.Styled(fill(label+keepEnd(value, max(0, width-len(label))), width)))
	}
	for len(lines) < rows {
		lines = append(lines, t.text.Styled(strings.Repeat(" ", width)))
	}
	return lines
}

func (m *browser) statusLine(width int, summary string) string {
	t := m.currentTheme()
	if m.choosingTheme && m.compact() {
		return t.muted.Styled(fill(summary, width))
	}
	switch m.prompt {
	case "search", "filter", "folder", "download", "mkdir":
		label := "Find: "
		switch m.prompt {
		case "filter":
			label = "Filter: "
		case "folder":
			label = "Go to: "
		case "download":
			label = "Save as: "
		case "mkdir":
			label = "New folder: "
		}
		return t.title.Styled(fill(label+keepEnd(m.input+"▏", max(0, width-len(label))), width))
	}
	if m.status != "" {
		return t.text.Styled(fill(m.status, width))
	}
	if m.compact() && m.updateNotice != "" {
		return t.title.Styled(fill(m.updateNotice, width))
	}
	return t.muted.Styled(fill(summary, width))
}

type shortcut struct{ label, key string }

const (
	updateKey   = "U"
	updateLabel = "Check for Updates"
)

func (m *browser) shortcuts() []shortcut {
	back := shortcut{"Esc Back", "esc"}
	if m.filter != "" {
		back.label = "Esc Clear Filter"
	}
	switch {
	case m.choosingTheme:
		return []shortcut{{"Enter Apply", "enter"}, {"Esc Cancel", "esc"}}
	case m.help != nil:
		if m.filteringHelp {
			return []shortcut{{"Enter Done", "enter"}, {"Esc Back", "esc"}}
		}
		return []shortcut{{"/ Filter", "/"}, {"Esc Back", "esc"}}
	case m.prompt == "filter":
		return []shortcut{{"Enter Apply", "enter"}, {"Esc Cancel", "esc"}, {"Ctrl+U Clear", "ctrl+u"}}
	case m.prompt == "search":
		return []shortcut{{"Enter Search", "enter"}, {"Esc Cancel", "esc"}, {"Ctrl+U Clear", "ctrl+u"}}
	case m.prompt == "download":
		return []shortcut{{"Enter Save", "enter"}, {"Esc Cancel", "esc"}, {"Ctrl+U Clear", "ctrl+u"}}
	case m.prompt == "folder":
		return []shortcut{{"Enter Open Folder", "enter"}, {"Esc Cancel", "esc"}, {"Ctrl+U Clear", "ctrl+u"}}
	case m.prompt == "mkdir":
		return []shortcut{{"Enter Create", "enter"}, {"Esc Cancel", "esc"}, {"Ctrl+U Clear", "ctrl+u"}}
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
	case m.upload != nil:
		p := m.upload
		back = shortcut{"Esc Back", "esc"}
		switch {
		case p.confirming:
			return []shortcut{{"Enter Upload", "enter"}, back}
		case !p.pickingDestination:
			return []shortcut{{"n Next", "n"}, back, {"p Go to Path", "p"}, {"Enter Open/Mark", "enter"}}
		case p.destination.Bucket != "":
			return []shortcut{{"s Upload Here", "s"}, back, {"Enter Open", "enter"}, {"r Refresh", "r"}}
		default:
			return []shortcut{{"Enter Open", "enter"}, back, {"r Refresh", "r"}}
		}
	case m.loc.Bucket != "":
		return []shortcut{{"d Download", "d"}, {"a All/None", "a"}, {"i Upload", "i"}, {"m New Folder", "m"}, back, {"Enter Open", "enter"}, {"/ Search", "/"}, {"r Refresh", "r"}, {"q Quit", "q"}}
	case m.loc.Alias == "":
		update := shortcut{updateKey + " " + updateLabel, updateKey}
		if m.filter != "" {
			return []shortcut{{"a Add Provider", "a"}, update, {"i Upload", "i"}, back, {"r Refresh", "r"}, {"q Quit", "q"}}
		}
		return []shortcut{{"a Add Provider", "a"}, update, {"i Upload", "i"}, {"r Refresh", "r"}, {"q Quit", "q"}}
	default:
		return []shortcut{{"i Upload", "i"}, back, {"r Refresh", "r"}, {"q Quit", "q"}}
	}
}

const shortcutGap = " · "

func (m *browser) footer() (string, []shortcut, int) {
	actions := m.shortcuts()
	if m.cancel == nil && m.help == nil && !m.choosingTheme {
		index := min(2, len(actions))
		if len(actions) > 2 && actions[2].key == "i" {
			index = 3
		}
		actions = slices.Insert(actions, index, shortcut{"? Help", "help"})
		if m.prompt == "" && m.provider == nil {
			actions = slices.Insert(actions, index, shortcut{"t Theme", "t"})
		}
	}
	limit, left := m.width, 0
	if m.help != nil && !m.compact() {
		width, x, _ := m.helpPopupPosition()
		limit, left = width-4, x+2
	}
	var labels []string
	width := 0
	for i, action := range actions {
		if m.compact() {
			switch action.key {
			case updateKey:
				action.label = updateKey + " Check"
			case "d":
				action.label = "d Get"
			case "a":
				if m.loc.Bucket != "" {
					action.label = "a All"
				}
			}
			actions[i] = action
		}
		extra := ansi.StringWidth(action.label)
		if i > 0 {
			extra += ansi.StringWidth(shortcutGap)
		}
		if width+extra > limit {
			break
		}
		label := action.label
		if m.help == nil {
			label = ansi.NewStyle().Underline(true).Styled(label)
		}
		labels = append(labels, label)
		width += extra
	}
	text := strings.Join(labels, shortcutGap)
	if m.compact() {
		return text, actions[:len(labels)], 0
	}
	text = center(text, limit)
	if m.help != nil {
		text = m.currentTheme().muted.Styled(fill(text, limit))
	}
	return text, actions[:len(labels)], left + (limit-width)/2
}

func (m *browser) click(mouse tea.Mouse) tea.Cmd {
	if mouse.Button != tea.MouseLeft || m.width <= 0 || m.height < 3 {
		return nil
	}
	m.pendingG = false
	footerY := m.height - 1
	if m.help != nil && !m.compact() {
		_, _, y := m.helpPopupPosition()
		footerY = y + m.helpRowCount() + 2
	}
	if mouse.Y == footerY {
		_, actions, x := m.footer()
		for _, action := range actions {
			end := x + ansi.StringWidth(action.label)
			if mouse.X >= x && mouse.X < end {
				return m.key(action.key, "")
			}
			x = end + ansi.StringWidth(shortcutGap)
		}
	}
	if m.choosingTheme {
		width, x, y := m.listPosition()
		rows := m.rows()
		if !m.compact() {
			width, x, y = m.themePopupPosition()
			y++
			rows = len(themes)
		}
		if i := m.themeStart() + mouse.Y - y; mouse.X >= x && mouse.X < x+width && mouse.Y >= y && mouse.Y < y+rows && i < len(themes) {
			m.themeCursor = i
			m.themeKey("enter")
		}
		return nil
	}
	if m.cancel != nil || m.prompt != "" || m.help != nil || m.details != nil || m.upload != nil && m.upload.confirming {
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
	if !entries[i].Folder {
		if mouse.X >= x+2 && mouse.X < x+5 {
			return m.key("space", "")
		}
		return nil // Select the file so Download can act on it.
	}
	return m.key("enter", "")
}

func objectColumns(name, items, size string, width int) string {
	sizeWidth := max(12, len(size)+2)
	itemsWidth := 0
	if items != "" && width >= 28 {
		itemsWidth = min(8, width-22)
		items = ansi.Truncate(items, itemsWidth-1, "…")
	}
	return fill(name, width-sizeWidth-itemsWidth) + padLeft(items, itemsWidth) + padLeft(size, sizeWidth)
}

func padLeft(text string, width int) string {
	if width == 0 {
		return ""
	}
	return strings.Repeat(" ", width-ansi.StringWidth(text)) + text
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
