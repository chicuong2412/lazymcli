package tui

import (
	"context"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"lazymcli/internal/mcli"
)

var providerLabels = [...]string{"Alias", "Endpoint URL", "Access key", "Secret key"}

type providerForm struct {
	values [len(providerLabels)]string
	focus  int
}

func (m *browser) providerKey(key, text string) tea.Cmd {
	p := m.provider
	switch key {
	case "esc":
		m.provider, m.status = nil, ""
	case "tab", "down":
		p.focus = (p.focus + 1) % len(p.values)
	case "shift+tab", "up":
		p.focus = (p.focus + len(p.values) - 1) % len(p.values)
	case "enter":
		if p.focus == len(p.values)-1 {
			return m.saveProvider()
		}
		p.focus++
	case "save-provider":
		return m.saveProvider()
	case "ctrl+u":
		p.values[p.focus] = ""
	case "backspace":
		value := p.values[p.focus]
		_, size := utf8.DecodeLastRuneInString(value)
		p.values[p.focus] = value[:len(value)-size]
	default:
		p.appendInput(text)
	}
	return nil
}

func (p *providerForm) appendInput(text string) {
	field := &p.values[p.focus]
	if len(*field)+len(text) <= 2048 && printable(text) == text {
		*field += text
	}
}

func (m *browser) saveProvider() tea.Cmd {
	p := m.provider
	fields := p.values
	fields[0], fields[1] = strings.TrimSpace(fields[0]), strings.TrimSpace(fields[1])
	if index, err := mcli.ValidateProvider(fields); err != nil {
		p.focus, m.status = index, err.Error()
		return nil
	}
	p.values[2], p.values[3] = "", ""
	p.focus = 2
	c := m.client
	return m.run("Saving provider…", func(ctx context.Context) result {
		err := c.AddAlias(ctx, fields)
		fields[2], fields[3] = "", ""
		if err != nil {
			return result{err: err}
		}
		entries, err := c.Aliases(ctx)
		if err != nil {
			return result{providerSaved: true, status: "Alias saved; press r to refresh the list"}
		}
		return result{providerSaved: true, entries: entries, status: "Added " + fields[0] + " · open alias to connect"}
	})
}
