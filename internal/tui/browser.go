package tui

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

	"lazymcli/internal/config"
	"lazymcli/internal/mcli"
	"lazymcli/internal/update"
)

type browser struct {
	ctx              context.Context
	client           mcli.Client
	start, loc       mcli.Location
	downloadDir      string
	entries          []mcli.Entry
	selected, offset int
	pendingG         bool
	marked           map[string]bool
	picker           *folderPicker
	upload           *uploadPicker
	provider         *providerForm
	theme            int
	choosingTheme    bool
	themeCursor      int
	width, height    int
	pattern          string
	filter           string
	filtered         []mcli.Entry
	prompt, input    string
	details          []string
	detailOffset     int
	status           string
	cancel           context.CancelFunc
	quitting         bool

	folderStats       *mcli.FolderStats
	cancelFolderStats context.CancelFunc
	folderStatsFailed bool

	help          []shortcut
	helpOffset    int
	helpFilter    string
	filteringHelp bool

	version            string
	releaseCheck       releaseCheck
	updates            config.UpdateSettings
	updateNotice       string
	checkingUpdates    bool
	pendingUpdateCheck bool
}

type result struct {
	entries            []mcli.Entry
	objectsListed      bool
	details            []string
	folder             *folderListing
	uploadDestinations []mcli.Entry
	uploaded           []string
	saved              []string
	providerSaved      bool
	folderCreated      bool
	clipboard          string
	status             string
	err                error
}

type folderStatsResult struct {
	ctx   context.Context
	stats *mcli.FolderStats
}

func Run(ctx context.Context, client mcli.Client, start mcli.Location, downloadDir string, themeOverride int, version string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	m := &browser{
		ctx: ctx, client: client, start: start, downloadDir: downloadDir,
		version: version, releaseCheck: update.Check,
	}
	settings, err := config.Load()
	if err != nil {
		m.updateNotice = "Config: " + printable(err.Error())
	} else {
		if err := settings.Updates.Validate(); err != nil {
			m.updateNotice = "Update config: " + printable(err.Error())
		} else {
			m.updates = settings.Updates
		}
		if themeOverride < 0 {
			if index := FindTheme(settings.Theme); index >= 0 {
				m.theme = index
			} else {
				m.updateNotice = "Config: invalid theme: " + printable(settings.Theme)
			}
		}
	}
	if themeOverride >= 0 {
		m.theme = themeOverride
	}
	if _, err := tea.NewProgram(m, tea.WithContext(ctx)).Run(); err != nil {
		return errors.New("could not run terminal browser")
	}
	return nil
}

func (m *browser) Init() tea.Cmd {
	reload := m.reload()
	if m.updates.Mode == "off" || m.updates.Mode == "" || !update.IsRelease(m.version) {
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
	return m.reloadWithStatus("")
}

func (m *browser) reloadWithStatus(status string) tea.Cmd {
	if m.cancelFolderStats != nil {
		m.cancelFolderStats()
		m.cancelFolderStats = nil
	}
	m.folderStats, m.folderStatsFailed = nil, false
	m.entries = nil
	m.marked = nil
	c, loc, pattern := m.client, m.loc, m.pattern
	if loc.Alias != "" {
		m.entries = []mcli.Entry{{Name: "../", Folder: true}}
	}
	m.applyFilter(m.filter)
	return m.run("Loading…", func(ctx context.Context) result {
		if loc.Alias == "" {
			entries, err := c.Aliases(ctx)
			return result{entries: entries, err: err}
		}
		entries, err := c.List(ctx, loc, pattern)
		return result{entries: entries, objectsListed: loc.Bucket != "" && pattern == "", status: status, err: err}
	})
}

func (m *browser) loadFolderStats() tea.Cmd {
	ctx, cancel := context.WithCancel(m.ctx)
	m.cancelFolderStats = cancel
	c, loc := m.client, m.loc
	return func() tea.Msg {
		stats, _ := c.FolderStats(ctx, loc)
		return folderStatsResult{ctx: ctx, stats: stats}
	}
}

func (m *browser) back() tea.Cmd {
	if m.pattern != "" {
		m.pattern = ""
	} else if parent := m.loc.Parent(); parent != m.loc {
		m.loc = parent
	} else {
		return nil
	}
	m.filter = ""
	return m.reload()
}

func (m *browser) open(e mcli.Entry) tea.Cmd {
	switch {
	case m.loc.Alias == "":
		m.loc.Alias = e.Name
	case e.Target == "":
		return m.back()
	case m.loc.Bucket == "":
		m.loc.Bucket = strings.TrimSuffix(e.Name, "/")
	case e.Folder:
		m.loc.Prefix += strings.TrimSuffix(e.Name, "/") + "/"
	default:
		c := m.client
		return m.run("Fetching metadata…", func(ctx context.Context) result {
			stat, err := c.Stat(ctx, e.Target)
			if err != nil {
				return result{err: err}
			}
			details := []string{
				"Object: " + printable(e.Name),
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
	case folderStatsResult:
		if msg.ctx.Err() == nil {
			m.cancelFolderStats()
			m.cancelFolderStats = nil
			m.folderStats, m.folderStatsFailed = msg.stats, msg.stats == nil
		}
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
			if msg.status != "" {
				m.status = msg.status + " · " + m.status
			}
			m.start = mcli.Location{}
			return m, nil
		}
		if msg.providerSaved {
			m.provider = nil
			if msg.entries != nil {
				m.entries, m.filter = nil, ""
				m.applyFilter("")
			}
		}
		if msg.folderCreated {
			m.pattern, m.filter = "", ""
			return m, m.reloadWithStatus(msg.status)
		}
		m.entries = append(m.entries, msg.entries...)
		if m.filter != "" && msg.entries != nil {
			m.applyFilter(m.filter)
		}
		if msg.folder != nil {
			if m.upload != nil {
				m.upload.local, m.upload.selected, m.upload.offset = *msg.folder, 0, 0
			} else {
				m.picker.folderListing, m.picker.selected, m.picker.offset = *msg.folder, 0, 0
			}
		}
		if msg.uploadDestinations != nil {
			m.upload.remote = append(m.upload.remote, msg.uploadDestinations...)
		}
		if msg.uploaded != nil {
			p := m.upload
			p.uploadedAny = p.uploadedAny || len(msg.uploaded) != 0
			p.files = slices.DeleteFunc(p.files, func(file string) bool { return slices.Contains(msg.uploaded, file) })
			if len(p.files) == 0 {
				m.upload, m.loc, m.pattern, m.filter = nil, p.destination, "", ""
				return m, m.reloadWithStatus(msg.status)
			}
		}
		for _, target := range msg.saved {
			delete(m.marked, target)
		}
		if msg.details != nil {
			m.details, m.detailOffset = msg.details, 0
		}
		if m.start.Alias != "" {
			start := m.start
			m.start = mcli.Location{}
			for _, e := range msg.entries {
				if e.Name == start.Alias {
					m.loc = start
					return m, m.reload()
				}
			}
			m.status = "Requested alias not found"
		}
		if msg.objectsListed {
			return m, m.loadFolderStats()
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
	if m.upload != nil {
		return m.uploadKey(k)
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
		if m.loc.Bucket != "" {
			m.prompt, m.input = "search", m.pattern
		}
	case "f":
		m.prompt, m.input, m.status = "filter", m.filter, ""
	case "y":
		return m.copyObjectPath()
	case "d":
		return m.pickFolder()
	case "i":
		return m.pickUpload()
	case "m":
		if m.loc.Bucket != "" {
			m.prompt, m.input, m.status = "mkdir", "", ""
		}
	case "space":
		if len(entries) != 0 && !entries[m.selected].Folder {
			target := entries[m.selected].Target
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
		if m.loc.Alias == "" {
			m.provider, m.status = &providerForm{}, ""
			return nil
		}
		mark := slices.ContainsFunc(entries, func(e mcli.Entry) bool { return !e.Folder && !m.marked[e.Target] })
		if m.marked == nil {
			m.marked = make(map[string]bool)
		}
		for _, e := range entries {
			if e.Folder {
				continue
			}
			if mark {
				m.marked[e.Target] = true
			} else {
				delete(m.marked, e.Target)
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
	m.filtered = []mcli.Entry{}
	query = strings.ToLower(query)
	for _, e := range m.entries {
		if e.Name == "../" || strings.Contains(strings.ToLower(e.Name), query) {
			m.filtered = append(m.filtered, e)
		}
	}
	if len(m.filtered) > 1 && m.filtered[0].Name == "../" {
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
			var base string
			if m.upload != nil {
				base = m.upload.local.dir
			} else {
				base = m.picker.dir
			}
			dir, err := mcli.ResolveLocalPath(base, input)
			if err != nil {
				m.status = err.Error()
				return nil
			}
			return m.loadFolder(dir)
		}
		if prompt == "mkdir" {
			c, loc := m.client, m.loc
			return m.run("Creating folder…", func(ctx context.Context) result {
				if err := c.CreateFolder(ctx, loc, input); err != nil {
					return result{err: err}
				}
				return result{folderCreated: true, status: "Folder created: " + input}
			})
		}
		p := m.picker
		destination, err := mcli.DownloadPath(p.dir, input, path.Base(p.files[0].Name))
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
