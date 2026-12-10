package tui

import (
	"context"
	"time"

	tea "charm.land/bubbletea/v2"
)

type releaseCheck func(context.Context, string, bool, time.Duration) (string, error)

type updateResult struct {
	notice string
	manual bool
}

func (m *browser) checkUpdates(manual bool) tea.Cmd {
	if manual {
		m.status = ""
		m.updateNotice = "Checking for updates…"
	}
	if m.checkingUpdates {
		m.pendingUpdateCheck = manual
		return nil
	}
	m.checkingUpdates = true
	check, ctx, version := m.releaseCheck, m.ctx, m.version
	maxAge, install := m.updates.CacheMaxAge, m.updates.Mode == "auto"
	if manual {
		maxAge, install = 0, false
	}
	return func() tea.Msg {
		notice, err := check(ctx, version, install, maxAge)
		if err != nil && (manual || install) {
			notice = printable(err.Error())
		}
		return updateResult{notice: notice, manual: manual}
	}
}
