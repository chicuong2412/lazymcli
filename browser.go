package main

import (
	"context"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
)

type browser struct {
	ctx              context.Context
	client           client
	start, loc       location
	downloadDir      string
	entries          []entry
	selected, offset int
	pendingG         bool
	marked           map[string]bool
	picker           *folderPicker
	provider         *providerForm
	theme            int
	choosingTheme    bool
	themeCursor      int
	width, height    int
	pattern          string
	filter           string
	filtered         []entry
	prompt, input    string
	details          []string
	detailOffset     int
	status           string
	cancel           context.CancelFunc
	quitting         bool

	help          []shortcut
	helpOffset    int
	helpFilter    string
	filteringHelp bool

	updates            updateSettings
	updateNotice       string
	checkingUpdates    bool
	pendingUpdateCheck bool
}

type result struct {
	entries       []entry
	details       []string
	folder        *folderListing
	saved         []string
	providerSaved bool
	clipboard     string
	status        string
	err           error
}

func runBrowser(ctx context.Context, client client, start location, downloadDir string, theme int) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	m := &browser{ctx: ctx, client: client, start: start, downloadDir: downloadDir, theme: theme}
	settings, err := loadUpdateSettings()
	if err != nil {
		m.updateNotice = "Update config: " + printable(err.Error())
	}
	m.updates = settings
	if _, err := tea.NewProgram(m, tea.WithContext(ctx)).Run(); err != nil {
		return errors.New("could not run terminal browser")
	}
	return nil
}

func (m *browser) Init() tea.Cmd {
	reload := m.reload()
	if m.updates.Mode == "off" || m.updates.Mode == "" || !releaseTag.MatchString(version) {
		return reload
	}
	return tea.Batch(reload, m.checkUpdates(false))
}

func (m *browser) run(status string, work func(context.Context) result) tea.Cmd {
	ctx, cancel := context.WithCancel(m.ctx)
	m.cancel, m.status = cancel, status
	return func() tea.Msg { return work(ctx) }
}

func (m *browser) reload() tea.Cmd {
	m.entries = nil
	m.marked = nil
	c, loc, pattern := m.client, m.loc, m.pattern
	if loc.alias != "" {
		m.entries = []entry{{name: "../", folder: true}}
	}
	m.applyFilter(m.filter)
	return m.run("Loading…", func(ctx context.Context) result {
		if loc.alias == "" {
			entries, err := c.aliases(ctx)
			return result{entries: entries, err: err}
		}
		entries, err := c.list(ctx, loc, pattern)
		return result{entries: entries, err: err}
	})
}

func (m *browser) back() tea.Cmd {
	switch {
	case m.pattern != "":
		m.pattern = ""
	case m.loc.prefix != "":
		prefix := strings.TrimSuffix(m.loc.prefix, "/")
		m.loc.prefix = prefix[:strings.LastIndexByte(prefix, '/')+1]
	case m.loc.bucket != "":
		m.loc.bucket = ""
	case m.loc.alias != "":
		m.loc.alias = ""
	default:
		return nil
	}
	m.filter = ""
	return m.reload()
}

func (m *browser) open(e entry) tea.Cmd {
	switch {
	case m.loc.alias == "":
		m.loc.alias = e.name
	case e.target == "":
		return m.back()
	case m.loc.bucket == "":
		m.loc.bucket = strings.TrimSuffix(e.name, "/")
	case e.folder:
		m.loc.prefix += strings.TrimSuffix(e.name, "/") + "/"
	default:
		c := m.client
		return m.run("Fetching metadata…", func(ctx context.Context) result {
			stat, err := c.stat(ctx, e.target)
			if err != nil {
				return result{err: err}
			}
			details := []string{
				"Object: " + printable(e.name),
				"Size: " + sizeLabel(stat.Size),
				"Modified: " + stat.LastModified.Format("2006-01-02 15:04:05 MST"),
				"ETag: " + printable(stat.ETag),
			}
			if stat.VersionID != "" {
				details = append(details, "Version: "+printable(stat.VersionID))
			}
			var headers []string
			for key, value := range stat.Metadata {
				headers = append(headers, printable(key)+": "+printable(value))
			}
			slices.Sort(headers)
			return result{details: append(details, headers...)}
		})
	}
	m.filter = ""
	return m.reload()
}

func (m *browser) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case updateResult:
		m.checkingUpdates = false
		m.updateNotice = msg.notice
		pending := m.pendingUpdateCheck
		m.pendingUpdateCheck = false
		if pending && !msg.manual {
			return m, m.checkUpdates(true)
		}
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		lines, offset := m.textPanel()
		*offset = min(*offset, max(0, len(lines)-m.rows()))
		if m.help != nil {
			m.helpOffset = min(m.helpOffset, max(0, len(m.helpMatches())-m.helpRowCount()))
		}
	case result:
		m.cancel()
		m.cancel = nil
		if m.quitting {
			return m, tea.Quit
		}
		m.status = msg.status
		if msg.clipboard != "" {
			return m, tea.SetClipboard(msg.clipboard)
		}
		if msg.err != nil {
			m.status = msg.err.Error()
			m.start = location{}
			return m, nil
		}
		if msg.providerSaved {
			m.provider = nil
			if msg.entries != nil {
				m.entries, m.filter = nil, ""
				m.applyFilter("")
			}
		}
		m.entries = append(m.entries, msg.entries...)
		if m.filter != "" && msg.entries != nil {
			m.applyFilter(m.filter)
		}
		if msg.folder != nil {
			m.picker.folderListing, m.picker.selected, m.picker.offset = *msg.folder, 0, 0
		}
		for _, target := range msg.saved {
			delete(m.marked, target)
		}
		if msg.details != nil {
			m.details, m.detailOffset = msg.details, 0
		}
		if m.start.alias != "" {
			start := m.start
			m.start = location{}
			for _, e := range msg.entries {
				if e.name == start.alias {
					m.loc = start
					return m, m.reload()
				}
			}
			m.status = "Requested alias not found"
		}
	case tea.PasteMsg:
		m.pendingG = false
		if m.help != nil {
			if m.filteringHelp {
				m.helpFilter += printable(msg.Content)
				m.helpOffset = 0
			}
			return m, nil
		}
		if m.provider != nil && m.cancel == nil {
			m.provider.appendInput(msg.Content)
		} else if m.prompt != "" {
			return m, m.promptKey("paste", msg.Content)
		}
	case tea.KeyPressMsg:
		return m, m.key(msg.Keystroke(), msg.Key().Text)
	case tea.MouseClickMsg:
		return m, m.click(msg.Mouse())
	case tea.MouseWheelMsg:
		switch msg.Mouse().Button {
		case tea.MouseWheelUp:
			return m, m.key("up", "")
		case tea.MouseWheelDown:
			return m, m.key("down", "")
		}
	}
	return m, nil
}

func (m *browser) key(k, text string) tea.Cmd {
	jumpToTop := m.pendingG && k == "g"
	m.pendingG = false
	if k == "ctrl+c" || (k == "q" && m.prompt == "" && (m.provider == nil || m.cancel != nil) && !(m.help != nil && m.filteringHelp)) {
		if m.cancel == nil {
			return tea.Quit
		}
		m.quitting = true
		m.cancel()
		return nil
	}
	if m.cancel != nil {
		if k == "esc" {
			m.cancel()
		}
		return nil
	}
	if m.choosingTheme {
		m.themeKey(k)
		return nil
	}
	helpKey := k == "help" || k == "f1" || k == "?" || text == "?"
	if m.help != nil {
		if k == "esc" || k == "f1" || k == "help" {
			m.help = nil
			return nil
		}
		if m.filteringHelp {
			switch k {
			case "enter":
				m.filteringHelp = false
				return nil
			case "backspace":
				_, size := utf8.DecodeLastRuneInString(m.helpFilter)
				m.helpFilter = m.helpFilter[:len(m.helpFilter)-size]
			case "ctrl+u":
				m.helpFilter = ""
			default:
				if text == "" {
					m.scrollKey(k)
					return nil
				}
				m.helpFilter += printable(text)
			}
			m.helpOffset = 0
			return nil
		}
		if helpKey || k == "enter" || k == "h" || k == "left" {
			m.help = nil
			return nil
		}
		if k == "/" || text == "/" {
			m.filteringHelp = true
			return nil
		}
	} else if k == "help" || k == "f1" || (helpKey && m.prompt == "" && m.provider == nil) {
		m.openHelp()
		return nil
	}
	if m.help == nil {
		if m.prompt != "" {
			return m.promptKey(k, text)
		}
		if m.provider != nil {
			return m.providerKey(k, text)
		}
		if k == "t" {
			m.choosingTheme, m.themeCursor = true, m.theme
			return nil
		}
		if k == updateKey || k == "shift+u" || k == "shift+U" {
			return m.checkUpdates(true)
		}
	}
	if k == "g" {
		if !jumpToTop {
			m.pendingG = true
			return nil
		}
		k = "home"
	}
	if m.scrollKey(k) || m.help != nil {
		return nil
	}
	if m.picker != nil {
		return m.folderKey(k)
	}
	if m.details != nil {
		switch k {
		case "esc", "backspace", "enter", "left", "h":
			m.details = nil
		case "y":
			return m.copyObjectPath()
		}
		return nil
	}
	entries, _, _ := m.visibleEntries()
	switch k {
	case "esc":
		if m.filter != "" {
			m.filter, m.status = "", ""
			m.applyFilter("")
			return nil
		}
		return m.back()
	case "backspace", "left", "h":
		return m.back()
	case "r":
		return m.reload()
	case "enter", "right", "l":
		if len(entries) != 0 {
			return m.open(entries[m.selected])
		}
	case "/":
		if m.loc.bucket != "" {
			m.prompt, m.input = "search", m.pattern
		}
	case "f":
		m.prompt, m.input, m.status = "filter", m.filter, ""
	case "y":
		return m.copyObjectPath()
	case "d":
		return m.pickFolder()
	case "space":
		if len(entries) != 0 && !entries[m.selected].folder {
			target := entries[m.selected].target
			if m.marked == nil {
				m.marked = make(map[string]bool)
			}
			if m.marked[target] {
				delete(m.marked, target)
			} else {
				m.marked[target] = true
			}
			m.status = ""
		}
	case "a":
		if m.loc.alias == "" {
			m.provider, m.status = &providerForm{}, ""
			return nil
		}
		mark := slices.ContainsFunc(entries, func(e entry) bool { return !e.folder && !m.marked[e.target] })
		if m.marked == nil {
			m.marked = make(map[string]bool)
		}
		for _, e := range entries {
			if e.folder {
				continue
			}
			if mark {
				m.marked[e.target] = true
			} else {
				delete(m.marked, e.target)
			}
		}
		m.status = ""
	}
	return nil
}

func (m *browser) scrollKey(key string) bool {
	entries, pos, offset := m.visibleEntries()
	rows := max(1, m.rows())
	last := max(0, len(entries)-1)
	if m.help != nil {
		rows = max(1, m.helpRowCount())
		pos, offset = &m.helpOffset, nil
		last = max(0, len(m.helpMatches())-rows)
	} else if lines, panelOffset := m.textPanel(); lines != nil {
		pos, offset = panelOffset, nil
		last = max(0, len(lines)-rows)
	}

	var step int
	var scrollPage bool
	switch key {
	case "up", "k":
		step = -1
	case "down", "j":
		step = 1
	case "u", "ctrl+u":
		step, scrollPage = -max(1, rows/2), true
	case "ctrl+d":
		step, scrollPage = max(1, rows/2), true
	case "pgup", "ctrl+b":
		step, scrollPage = -rows, true
	case "pgdown", "ctrl+f":
		step, scrollPage = rows, true
	case "home":
		step = -*pos
	case "end", "G", "shift+g", "shift+G":
		step = last - *pos
	default:
		return false
	}
	next := min(max(0, *pos+step), last)
	if offset != nil {
		start := m.listStart(len(entries), *pos, *offset)
		if scrollPage {
			start += step
		}
		*offset = m.listStart(len(entries), next, start)
	}
	*pos = next
	return true
}

func (m *browser) applyFilter(query string) {
	m.filtered = nil
	m.selected, m.offset = 0, 0
	if query == "" {
		return
	}
	m.filtered = []entry{}
	query = strings.ToLower(query)
	for _, e := range m.entries {
		if e.name == "../" || strings.Contains(strings.ToLower(e.name), query) {
			m.filtered = append(m.filtered, e)
		}
	}
	if len(m.filtered) > 1 && m.filtered[0].name == "../" {
		m.selected = 1
	}
}

func (m *browser) promptKey(key, text string) tea.Cmd {
	previous := m.input
	switch key {
	case "esc":
		if m.prompt == "filter" && m.input != m.filter {
			m.applyFilter(m.filter)
		}
		m.prompt, m.input = "", ""
	case "backspace":
		_, size := utf8.DecodeLastRuneInString(m.input)
		m.input = m.input[:len(m.input)-size]
	case "ctrl+u":
		m.input = ""
	case "enter":
		prompt, input := m.prompt, m.input
		m.prompt, m.input = "", ""
		if prompt == "filter" {
			m.filter = input
			return nil
		}
		if prompt == "search" {
			if _, err := filepath.Match(input, ""); err != nil {
				m.status = "Invalid wildcard pattern"
				return nil
			}
			m.pattern, m.filter = input, ""
			return m.reload()
		}
		if prompt == "folder" {
			dir, err := resolveLocalPath(m.picker.dir, input)
			if err != nil {
				m.status = err.Error()
				return nil
			}
			return m.loadFolder(dir)
		}
		p := m.picker
		destination, err := downloadPath(p.dir, input, path.Base(p.files[0].name))
		if err != nil {
			m.status = err.Error()
			return nil
		}
		return m.savePicked(filepath.Dir(destination), filepath.Base(destination))
	default:
		if len(m.input)+len(text) <= 4096 && printable(text) == text {
			m.input += text
		}
	}
	if m.prompt == "filter" && m.input != previous {
		m.applyFilter(m.input)
	}
	return nil
}

func printable(text string) string {
	return strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return '�'
		}
		return r
	}, text)
}

func sizeLabel(n int64) string {
	value := float64(n)
	for _, unit := range []string{"KiB", "MiB", "GiB", "TiB"} {
		if value < 1024 {
			break
		}
		value /= 1024
		if value < 1024 || unit == "TiB" {
			return fmt.Sprintf("%.1f %s", value, unit)
		}
	}
	return fmt.Sprintf("%d B", n)
}
