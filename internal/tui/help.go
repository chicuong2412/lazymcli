package tui

import (
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

func (m *browser) openHelp() {
	var bindings []shortcut
	for _, action := range m.shortcuts() {
		if action.key == "save-provider" {
			continue // Mouse action; Enter also saves from the last field.
		}
		if action.key == "enter" && m.prompt == "" && !(m.upload != nil && m.upload.confirming) {
			continue // The browsing binding below includes Enter.
		}
		key, label, _ := strings.Cut(action.label, " ")
		bindings = append(bindings, shortcut{label, key})
	}
	if m.prompt != "" || m.provider != nil {
		bindings = append(bindings, shortcut{"Delete last character", "Backspace"})
		if m.provider != nil {
			bindings = append(bindings, shortcut{"Previous field", "Shift+Tab"}, shortcut{"Next field / save", "Enter"})
		}
	} else {
		if !slices.ContainsFunc(bindings, func(binding shortcut) bool { return binding.key == updateKey }) {
			bindings = append(bindings, shortcut{updateLabel, updateKey})
		}
		switch {
		case m.details != nil:
			bindings = append(bindings, shortcut{"Copy object path", "y"})
		case m.picker != nil:
			bindings = append(bindings, shortcut{"Open folder", "l / Enter"}, shortcut{"Parent folder", "h / ←"})
		case m.upload != nil:
			if !m.upload.confirming {
				bindings = append(bindings, shortcut{"Open selection", "l / Enter"}, shortcut{"Parent folder", "h / ←"})
				if !m.upload.pickingDestination {
					bindings = append(bindings, shortcut{"Mark local file", "Space"})
				}
			}
		default:
			bindings = append(bindings, shortcut{"Filter current list", "f"}, shortcut{"Open selection", "l / → / Enter"})
			if m.loc.Alias != "" {
				bindings = append(bindings, shortcut{"Go back", "h / ←"})
			}
			if m.loc.Bucket != "" {
				bindings = append(bindings, shortcut{"Mark object", "Space"}, shortcut{"Copy object path", "y"})
			}
		}
		bindings = append(bindings,
			shortcut{"Choose color theme", "t"},
			shortcut{"Open keybindings", "? / F1"},
			shortcut{"Move one row", "j/k / ↑↓"},
			shortcut{"Half page down", "Ctrl+D"},
			shortcut{"Half page up", "u / Ctrl+U"},
			shortcut{"Full page down / up", "PgDn/PgUp"},
			shortcut{"Full page down / up", "Ctrl+F/B"},
			shortcut{"Top / bottom", "gg/G / Home/End"},
		)
	}
	m.help, m.helpOffset, m.helpFilter, m.filteringHelp = bindings, 0, "", false
}

func (m *browser) helpMatches() []shortcut {
	query := strings.ToLower(strings.TrimSpace(m.helpFilter))
	if query == "" {
		return m.help
	}
	var matches []shortcut
	for _, binding := range m.help {
		if strings.Contains(strings.ToLower(binding.key+" "+binding.label), query) {
			matches = append(matches, binding)
		}
	}
	return matches
}

func (m *browser) helpRowCount() int {
	if m.compact() {
		return m.rows()
	}
	return min(max(6, len(m.help)), 18, m.height-6)
}

func (m *browser) helpPopupPosition() (width, x, y int) {
	width = min(70, m.width-6)
	height := m.helpRowCount() + 4
	return width, (m.width - width) / 2, (m.height - height) / 2
}

func (m *browser) helpFilterLine(width int) string {
	t := m.currentTheme()
	label, value := "Filter: ", m.helpFilter
	if m.filteringHelp {
		value += "▏"
	}
	return t.muted.Styled(fill(label+keepEnd(value, max(0, width-len(label))), width))
}

func (m *browser) helpRows(width int) []string {
	t := m.currentTheme()
	count := m.helpRowCount()
	matches := m.helpMatches()
	start := min(m.helpOffset, max(0, len(matches)-count))
	rows := make([]string, 0, count)
	keyWidth := 0
	for _, binding := range m.help {
		keyWidth = max(keyWidth, ansi.StringWidth(binding.key))
	}
	keyWidth = min(keyWidth, width/2)
	for _, binding := range matches[start:min(start+count, len(matches))] {
		key := ansi.Truncate(binding.key, keyWidth, "…")
		key = strings.Repeat(" ", keyWidth-ansi.StringWidth(key)) + key
		rows = append(rows, t.text.Styled(fill(key+"  "+binding.label, width)))
	}
	if len(matches) == 0 && count > 0 {
		rows = append(rows, t.muted.Styled(fill("No matching keybindings", width)))
	}
	for len(rows) < count {
		rows = append(rows, t.text.Styled(fill("", width)))
	}
	return rows
}

func (m *browser) drawHelpPopup(screen []string, footer string) {
	width, x, y := m.helpPopupPosition()
	inner := width - 4
	rows := []string{m.helpFilterLine(inner)}
	rows = append(rows, m.helpRows(inner)...)
	rows = append(rows, footer)
	m.drawPopup(screen, width, x, y, " Keybindings ", rows)
}
