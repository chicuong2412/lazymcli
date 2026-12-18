package tui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"lazymcli/internal/config"
	"lazymcli/internal/mcli"
)

func TestUploadPickerKeepsMarksAcrossFoldersAndConfirmsDestination(t *testing.T) {
	dir := t.TempDir()
	subdir := filepath.Join(dir, "local")
	if err := os.Mkdir(subdir, 0700); err != nil {
		t.Fatal(err)
	}
	first := filepath.Join(dir, "a.txt")
	second := filepath.Join(subdir, "b.txt")
	for _, file := range []string{first, second} {
		if err := os.WriteFile(file, nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	loc := mcli.Location{Alias: "demo", Bucket: "uploads"}
	m := browser{ctx: t.Context(), width: 80, height: 24, downloadDir: dir, loc: loc}
	m.Update(m.key("i", "")())
	m.key("down", "")
	m.key("space", "")
	m.key("down", "")
	m.Update(m.key("enter", "")())
	m.key("down", "")
	m.key("space", "")
	if len(m.upload.files) != 2 {
		t.Fatalf("selected files = %v", m.upload.files)
	}

	m.key("n", "")
	m.Update(result{uploadDestinations: []mcli.Entry{{Name: "reports/", Target: loc.Target() + "reports/", Folder: true}}})
	m.key("down", "")
	m.key("enter", "")
	m.Update(result{})
	if m.upload.destination.Prefix != "reports/" || m.upload.destination.Bucket != loc.Bucket {
		t.Fatalf("wrong destination: %+v", m.upload.destination)
	}
	if cmd := m.key("s", ""); cmd != nil || !m.upload.confirming {
		t.Fatal("Upload Here should ask for confirmation before sending")
	}
	_, x, y := m.listPosition()
	if cmd := m.click(tea.Mouse{Button: tea.MouseLeft, X: x, Y: y}); cmd != nil {
		t.Fatal("clicking a row must not confirm the upload")
	}
	if cmd := m.key("enter", ""); cmd == nil {
		t.Fatal("confirming should start the upload")
	}
	m.Update(result{uploaded: []string{first}, status: "1 uploaded, 1 failed"})
	if len(m.upload.files) != 1 || m.upload.files[0] != second {
		t.Fatalf("retry selection = %v", m.upload.files)
	}
}

func TestFolderStatsView(t *testing.T) {
	m := browser{
		ctx: t.Context(), width: 90, height: 20,
		loc: mcli.Location{Alias: "demo", Bucket: "uploads", Prefix: "reports/"},
		entries: []mcli.Entry{
			{Name: "../", Folder: true},
			{Name: "archive/", Target: "demo/uploads/reports/archive/", Folder: true},
			{Name: "today.txt", Target: "demo/uploads/reports/today.txt", Size: 4},
		},
	}
	ctx, cancel := context.WithCancel(m.ctx)
	m.cancelFolderStats = cancel
	stats := &mcli.FolderStats{
		Total:    mcli.FolderTotals{Bytes: 16, Files: 3, Folders: 2},
		Children: map[string]mcli.FolderTotals{"archive/": {Bytes: 12, Files: 2, Folders: 1}},
	}
	m.Update(folderStatsResult{ctx: ctx, stats: stats})
	content := ansi.Strip(m.View().Content)
	if !strings.Contains(content, "16 B · 3 files · 2 folders") || !strings.Contains(content, "ITEMS") {
		t.Fatalf("missing folder totals or header:\n%s", content)
	}
	if !strings.Contains(strings.Join(strings.Fields(content), " "), "archive/ 3 12 B") {
		t.Fatalf("wrong folder row:\n%s", content)
	}

	stale, cancelStale := context.WithCancel(m.ctx)
	m.cancelFolderStats = cancelStale
	m.back()
	m.Update(folderStatsResult{ctx: stale, stats: stats})
	if m.folderStats != nil {
		t.Fatal("navigation accepted totals from the previous folder")
	}
	m.cancel()
}

func TestBrowserViewFitsTerminal(t *testing.T) {
	m := browser{loc: mcli.Location{Alias: "test", Bucket: "uploads", Prefix: strings.Repeat("資料/", 40) + "reports/"}}
	for range 25 {
		m.entries = append(m.entries, mcli.Entry{Name: "報告書📊" + strings.Repeat("long", 40), Size: 1<<63 - 1})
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
					entries: []mcli.Entry{{Name: "../", Folder: true}},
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
	m := browser{loc: mcli.Location{Alias: "demo", Bucket: "uploads"}, entries: []mcli.Entry{
		{Name: "../", Folder: true},
		{Name: "unrelated.txt", Target: "demo/uploads/unrelated.txt"},
		{Name: "Annual Report.pdf", Target: "demo/uploads/Annual Report.pdf"},
	}}
	hidden, matched := m.entries[1].Target, m.entries[2].Target
	m.marked = map[string]bool{hidden: true}
	m.key("f", "f")
	m.Update(tea.PasteMsg{Content: "report"})
	entries, _, _ := m.visibleEntries()
	if len(entries) != 2 || entries[m.selected].Target != matched {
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
	if len(entries) != 2 || entries[m.selected].Target != matched {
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
		m := browser{width: size[0], height: size[1], loc: mcli.Location{Alias: "demo", Bucket: "uploads"}}
		for range 25 {
			m.entries = append(m.entries, mcli.Entry{Name: "report.pdf", Target: string(rune('a' + len(m.entries)))})
		}
		m.key("ctrl+d", "")
		_, x, y := m.listPosition()
		index := m.listStart(len(m.entries), m.selected, m.offset)
		m.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: x + 3, Y: y})
		if m.selected != index || !m.marked[m.entries[index].Target] {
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
			m := browser{width: 80, height: 24, entries: make([]mcli.Entry, count)}
			position, offset := &m.selected, &m.offset
			switch mode {
			case "picker":
				m.picker = &folderPicker{folderListing: folderListing{entries: make([]mcli.Entry, count)}}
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

func TestThemePicker(t *testing.T) {
	for _, key := range []string{"HOME", "XDG_CONFIG_HOME", "AppData"} {
		t.Setenv(key, t.TempDir())
	}
	path, err := config.Path()
	if err != nil {
		t.Fatal(err)
	}
	m := browser{width: 80, height: 24, entries: []mcli.Entry{{Name: "one"}, {Name: "two"}}, selected: 1}
	m.key("t", "t")
	m.key("j", "j")
	if got := m.View().Content; !strings.Contains(got, "38;2;254;128;25") || !strings.Contains(got, "48;2;131;165;152") || !strings.Contains(ansi.Strip(got), "▸ Gruvbox") {
		t.Fatal("moving selection should preview Gruvbox")
	}
	m.key("esc", "")
	if m.choosingTheme || m.theme != 0 || m.selected != 1 || !strings.Contains(m.View().Content, "38;2;255;165;90") {
		t.Fatal("cancel should restore Default and keep browser selection")
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("cancel should not create a config file: %v", err)
	}
	m.key("t", "t")
	m.key("up", "")
	if got := m.View(); got.BackgroundColor != ansi.XParseColor("#16161e") || !strings.Contains(ansi.Strip(got.Content), "▸ Tokyo Night") {
		t.Fatal("moving selection should preview Tokyo Night with its background")
	}
	m.key("up", "")
	m.key("enter", "")
	if got := m.View(); m.choosingTheme || m.theme != 2 || got.BackgroundColor != ansi.XParseColor("#282a36") || !strings.Contains(got.Content, "38;2;255;121;198") {
		t.Fatal("enter should apply Dracula")
	}
	if cfg, err := config.Load(); err != nil || cfg.Theme != "dracula" {
		t.Fatalf("enter should save Dracula: %+v, %v", cfg, err)
	}
	if err := os.WriteFile(path, []byte("theme: dracula # UI palette\nupdates:\n  mode: off\n"), 0600); err != nil {
		t.Fatal(err)
	}
	_, actions, x := m.footer()
	for _, action := range actions {
		if action.key == "t" {
			m.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: x, Y: m.height - 1})
			break
		}
		x += ansi.StringWidth(action.label + shortcutGap)
	}
	if !m.choosingTheme || m.themeCursor != 2 {
		t.Fatal("footer should open picker on active theme")
	}
	if got := ansi.Strip(m.View().Content); !strings.Contains(got, "╭─ Aliases ") || !strings.Contains(got, "╭─ Theme ") {
		t.Fatal("theme popup should appear over the browser panel")
	}
	_, x, y := m.themePopupPosition()
	m.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: x - 1, Y: y + 2})
	if !m.choosingTheme || m.theme != 2 {
		t.Fatal("click outside popup should leave selection unchanged")
	}
	m.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: x + 2, Y: y + 2})
	if m.choosingTheme || m.theme != 1 {
		t.Fatal("click should apply Gruvbox from the popup")
	}
	if cfg, err := config.Load(); err != nil || cfg.Theme != "gruvbox" || cfg.Updates.Mode != "off" {
		t.Fatalf("click should save Gruvbox and keep update settings: %+v, %v", cfg, err)
	}
	if data, err := os.ReadFile(path); err != nil || !strings.Contains(string(data), "# UI palette") {
		t.Fatalf("theme save should keep config comments: %s, %v", data, err)
	}
	m.key("t", "t")
	m.key("down", "")
	m.Update(tea.WindowSizeMsg{Width: 24, Height: 5})
	_, x, y = m.listPosition()
	m.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: x, Y: y})
	if m.choosingTheme || m.theme != 1 {
		t.Fatal("click should apply Gruvbox from first visible row in compact picker")
	}
	m.key("f", "f")
	m.key("t", "t")
	if m.choosingTheme || m.input != "t" {
		t.Fatal("typing in filter should leave picker closed")
	}
}

func TestHelpPopup(t *testing.T) {
	m := browser{width: 100, height: 26, updateNotice: "Update available: v1.2.3"}
	m.key("?", "?")
	view := ansi.Strip(m.View().Content)
	if !strings.Contains(view, "╭─ Alias") || !strings.Contains(view, "╭─ Keybindings ") ||
		strings.Count(view, "U  Check for Updates") != 1 || strings.Contains(view, m.updateNotice) {
		t.Fatalf("incorrect help overlay:\n%s", view)
	}
	_, _, top := m.helpPopupPosition()
	_, _, x := m.footer()
	m.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: x, Y: top + m.helpRowCount() + 2})
	m.Update(tea.PasteMsg{Content: "updates"})
	if matches := m.helpMatches(); len(matches) != 1 || matches[0].key != updateKey {
		t.Fatalf("filter should match only the update binding: %+v", matches)
	}
	m.key("enter", "")
	m.Update(tea.WindowSizeMsg{Width: 24, Height: 8})
	if view := ansi.Strip(m.View().Content); !strings.Contains(view, "Filter: updates") || strings.Contains(view, "Add Provider") {
		t.Fatalf("compact help lost filter:\n%s", view)
	}
	m.key("esc", "")
	if m.help != nil {
		t.Fatal("Escape should close help")
	}
	if cmd := m.key("shift+u", "U"); cmd == nil || !m.checkingUpdates {
		t.Fatal("uppercase U should start a manual update check")
	}
}
