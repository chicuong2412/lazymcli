package main

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestBrowserViewFitsTerminal(t *testing.T) {
	m := browser{loc: location{alias: "test", bucket: "uploads", prefix: strings.Repeat("資料/", 40) + "reports/"}}
	for range 25 {
		m.entries = append(m.entries, entry{name: "報告書📊" + strings.Repeat("long", 40), size: 1<<63 - 1})
	}
	m.selected = len(m.entries) - 1
	for _, size := range [][2]int{{120, 40}, {36, 12}, {24, 10}, {10, 4}, {1, 1}} {
		m.width, m.height = size[0], size[1]
		for _, mode := range []string{"browse", "search", "filter", "download", "picker", "metadata", "help"} {
			m.details, m.picker, m.help = nil, nil, nil
			m.prompt, m.input = "", ""
			switch mode {
			case "search", "download", "filter":
				m.prompt, m.input = mode, strings.Repeat("資料", 100)
			case "picker":
				m.picker = &folderPicker{folderListing: folderListing{
					dir:     "/" + strings.Repeat("資料/", 40) + "reports",
					folders: []entry{{name: "../", folder: true}},
				}, files: m.entries}
			case "metadata":
				m.details = []string{"Object: 報告書📊", "Size: 10 B"}
			case "help":
				m.openHelp()
			}
			content := ansi.Strip(m.View().Content)
			lines := strings.Split(content, "\n")
			if len(lines) != m.height {
				t.Fatalf("%s %v: got %d rows", mode, size, len(lines))
			}
			for _, line := range lines {
				if ansi.StringWidth(line) > m.width {
					t.Fatalf("%s %v: overflowing line %q", mode, size, line)
				}
			}
			if mode != "help" && !m.compact() && (!strings.Contains(content, "reports") || !strings.Contains(content, "╭─")) {
				t.Fatalf("%s %v: missing card or breadcrumb tail", mode, size)
			}
			if mode == "browse" && m.rows() > 0 && !strings.Contains(content, "▸") {
				t.Fatalf("%s %v: selection scrolled out of view", mode, size)
			}
		}
	}
}

func TestFilterUsesVisibleObjectForActions(t *testing.T) {
	t.Setenv("WAYLAND_DISPLAY", "")
	m := browser{loc: location{alias: "demo", bucket: "uploads"}, entries: []entry{
		{name: "../", folder: true},
		{name: "unrelated.txt", target: "demo/uploads/unrelated.txt"},
		{name: "Annual Report.pdf", target: "demo/uploads/Annual Report.pdf"},
	}}
	hidden, matched := m.entries[1].target, m.entries[2].target
	m.marked = map[string]bool{hidden: true}
	m.key("f", "f")
	m.Update(tea.PasteMsg{Content: "report"})
	entries, _, _ := m.visibleEntries()
	if len(entries) != 2 || entries[m.selected].target != matched {
		t.Fatalf("live filter selected wrong entry: %+v", entries)
	}
	m.key("enter", "")
	m.key("a", "a")
	if !m.marked[matched] || !m.marked[hidden] {
		t.Fatal("mark all should preserve marks hidden by filter")
	}
	m.key("a", "a")
	if m.marked[matched] || !m.marked[hidden] {
		t.Fatal("unmark all should clear only matches")
	}
	if cmd := m.key("y", "y"); cmd == nil || cmd() != tea.SetClipboard(matched)() {
		t.Fatal("copy did not use exact target from filtered list")
	}
	m.key("f", "f")
	m.key("ctrl+u", "")
	m.key("x", "x")
	m.key("esc", "")
	entries, _, _ = m.visibleEntries()
	if len(entries) != 2 || entries[m.selected].target != matched {
		t.Fatal("cancel did not restore applied filter")
	}
	m.key("esc", "")
	entries, _, _ = m.visibleEntries()
	if len(entries) != 3 || m.filter != "" {
		t.Fatal("escape did not clear applied filter")
	}
}

func TestMouseHitsVisibleRowsAndFooter(t *testing.T) {
	for _, size := range [][2]int{{120, 32}, {24, 9}} {
		m := browser{width: size[0], height: size[1], loc: location{alias: "demo", bucket: "uploads"}}
		for range 25 {
			m.entries = append(m.entries, entry{name: "report.pdf", target: string(rune('a' + len(m.entries)))})
		}
		m.key("ctrl+d", "")
		_, x, y := m.listPosition()
		index := m.listStart(len(m.entries), m.selected, m.offset)
		m.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: x + 3, Y: y})
		if m.selected != index || !m.marked[m.entries[index].target] {
			t.Fatalf("%v: checkbox did not mark visible row %d", size, index)
		}
		m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
		if m.selected != index+1 {
			t.Fatalf("%v: wheel did not move selection", size)
		}
		_, actions, left := m.footer()
		for _, action := range actions {
			if action.key == "a" {
				m.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: left, Y: m.height - 1})
				break
			}
			left += ansi.StringWidth(action.label + shortcutGap)
		}
		if len(m.marked) != len(m.entries) {
			t.Fatalf("%v: footer All/None did not mark all files", size)
		}
	}
}

func TestVimNavigation(t *testing.T) {
	const count = 100
	for _, mode := range []string{"browse", "picker", "metadata"} {
		t.Run(mode, func(t *testing.T) {
			m := browser{width: 80, height: 24, entries: make([]entry, count)}
			position, offset := &m.selected, &m.offset
			switch mode {
			case "picker":
				m.picker = &folderPicker{folderListing: folderListing{folders: make([]entry, count)}}
				position, offset = &m.picker.selected, &m.picker.offset
			case "metadata":
				m.details = make([]string, count)
				position, offset = &m.detailOffset, &m.detailOffset
			}
			rows := m.rows()
			last := count - 1
			if mode == "metadata" {
				last = count - rows
			}
			for _, check := range []struct {
				key      string
				position int
				offset   int
			}{
				{"ctrl+d", rows / 2, rows / 2},
				{"u", 0, 0},
				{"pgdown", rows, rows},
				{"G", last, count - rows},
				{"g", last, count - rows},
				{"g", 0, 0},
			} {
				m.key(check.key, "")
				if *position != check.position || *offset != check.offset {
					t.Fatalf("%s: position and offset = %d, %d; want %d, %d",
						check.key, *position, *offset, check.position, check.offset)
				}
			}
		})
	}
}
