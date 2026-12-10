package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"lazymcli/internal/config"
)

func TestManualUpdateCheck(t *testing.T) {
	const tag = "v1.10.0"
	for _, width := range []int{80, 24} {
		m := browser{
			ctx: t.Context(), width: width, height: 24,
			updates: config.UpdateSettings{Mode: "off", CacheMaxAge: time.Hour},
			releaseCheck: func(_ context.Context, _ string, install bool, cacheMaxAge time.Duration) (string, error) {
				if install || cacheMaxAge != 0 {
					t.Fatalf("manual check must bypass the cache and skip installation")
				}
				return "Latest release: " + tag, nil
			},
		}
		_, actions, x := m.footer()
		var cmd tea.Cmd
		for _, action := range actions {
			if action.key == updateKey && strings.HasPrefix(action.label, updateKey+" ") {
				cmd = m.click(tea.Mouse{Button: tea.MouseLeft, X: x, Y: m.height - 1})
				break
			}
			x += ansi.StringWidth(action.label + shortcutGap)
		}
		if cmd == nil {
			t.Fatalf("width %d: update button did not start a check", width)
		}
		m.Update(cmd())
		if !strings.Contains(ansi.Strip(m.View().Content), tag) || m.checkingUpdates {
			t.Fatalf("width %d: update result not shown", width)
		}
	}
}
