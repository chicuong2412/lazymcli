package tui

import (
	"image/color"
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"lazymcli/internal/config"
)

type theme struct {
	name     string
	accent   ansi.Style
	title    ansi.Style
	text     ansi.Style
	muted    ansi.Style
	folder   ansi.Style
	border   ansi.Style
	selected ansi.Style
	canvasBG color.Color
	canvasFG color.Color
}

var themes = [...]theme{
	newTheme("Default", "#36322f", "#ffa55a", "#f4e4c4", "#b9ac97", "#a9ceba", "#857868", "#654c35", "#f4e4c4"),
	// Gruvbox dark palette: orange header, green directories, blue menu selection.
	newTheme("Gruvbox", "#3c3836", "#fe8019", "#ebdbb2", "#a89984", "#b8bb26", "#665c54", "#83a598", "#282828"),
	newTheme("Dracula", "#44475a", "#ff79c6", "#f8f8f2", "#bfbfbf", "#50fa7b", "#6272a4", "#bd93f9", "#282a36").withCanvas("#282a36", "#f8f8f2"),
	newTheme("Tokyo Night", "#1a1b26", "#7aa2f7", "#c0caf5", "#a9b1d6", "#7dcfff", "#565f89", "#3d59a1", "#c0caf5").withCanvas("#16161e", "#c0caf5"),
}

func (t theme) configName() string {
	return strings.ToLower(strings.ReplaceAll(t.name, " ", "-"))
}

func FindTheme(name string) int {
	return slices.IndexFunc(themes[:], func(t theme) bool {
		return strings.EqualFold(t.configName(), name)
	})
}

func (t theme) withCanvas(background, foreground string) theme {
	t.canvasBG = ansi.XParseColor(background)
	t.canvasFG = ansi.XParseColor(foreground)
	return t
}

func (m *browser) currentTheme() theme {
	if m.choosingTheme {
		return themes[m.themeCursor]
	}
	return themes[m.theme]
}

func (m *browser) themeKey(key string) {
	switch key {
	case "down", "j", "tab":
		m.themeCursor = (m.themeCursor + 1) % len(themes)
	case "up", "k", "shift+tab":
		m.themeCursor = (m.themeCursor + len(themes) - 1) % len(themes)
	case "enter":
		m.theme = m.themeCursor
		m.choosingTheme = false
		m.status = "Theme saved"
		if err := config.SaveTheme(themes[m.theme].configName()); err != nil {
			m.status = "Could not save theme: " + printable(err.Error())
		}
	case "esc", "t", "h", "left":
		m.choosingTheme = false
	}
}

func (m *browser) themeStart() int {
	if m.compact() {
		return m.listStart(len(themes), m.themeCursor, 0)
	}
	return 0
}

func newTheme(name, background, accent, text, muted, folder, border, selectedBG, selectedFG string) theme {
	bg := ansi.XParseColor(background)
	panel := func(fg string) ansi.Style {
		return ansi.NewStyle().ForegroundColor(ansi.XParseColor(fg)).BackgroundColor(bg)
	}
	return theme{
		name:     name,
		accent:   ansi.NewStyle().Bold().ForegroundColor(ansi.XParseColor(accent)),
		title:    panel(accent).Bold(),
		text:     panel(text),
		muted:    panel(muted),
		folder:   panel(folder),
		border:   panel(border),
		selected: ansi.NewStyle().ForegroundColor(ansi.XParseColor(selectedFG)).Bold().BackgroundColor(ansi.XParseColor(selectedBG)),
	}
}
