package main

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

func (m *browser) copyObjectPath() tea.Cmd {
	entries, selected, _ := m.visibleEntries()
	if m.loc.bucket == "" || len(entries) == 0 || entries[*selected].folder {
		m.status = "Select an object to copy its path"
		return nil
	}
	target := entries[*selected].target
	if os.Getenv("WAYLAND_DISPLAY") != "" && os.Getenv("SSH_CONNECTION") == "" {
		if binary, err := exec.LookPath("wl-copy"); err == nil {
			return m.run("Copying object path…", func(ctx context.Context) result {
				copyCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
				defer cancel()
				cmd := exec.CommandContext(copyCtx, binary, "--type", "text/plain;charset=utf-8")
				cmd.Stdin = strings.NewReader(target)
				if cmd.Run() == nil {
					return result{status: "Copied object path"}
				}
				if ctx.Err() != nil {
					return result{status: "Copy canceled"}
				}
				return result{clipboard: target, status: "Object path sent to terminal clipboard"}
			})
		}
	}
	m.status = "Object path sent to terminal clipboard"
	return tea.SetClipboard(target)
}
