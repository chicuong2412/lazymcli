package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestReleaseUpdates(t *testing.T) {
	for _, key := range []string{"HOME", "XDG_CACHE_HOME", "XDG_CONFIG_HOME", "LocalAppData", "AppData"} {
		t.Setenv(key, t.TempDir())
	}
	var lookups atomic.Int32
	const tag = "v1.10.0"
	archive := "lazymcli_" + tag + "_linux_" + runtime.GOARCH + ".tar.gz"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest":
			lookups.Add(1)
			http.Redirect(w, r, "/tag/"+tag, http.StatusFound)
		case "/tag/" + tag:
		case "/download/" + tag + "/SHA256SUMS":
			fmt.Fprintf(w, "%064x  ./%s\n", 0, archive)
		case "/download/" + tag + "/" + archive:
			fmt.Fprint(w, "corrupt archive")
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	source := releaseSource{base: server.URL, http: server.Client()}
	ctx := context.Background()
	for _, maxAge := range []time.Duration{time.Hour, time.Hour, 0} {
		if latest, err := source.latest(ctx, maxAge); err != nil || latest != tag {
			t.Fatalf("latest = %q, %v", latest, err)
		}
	}
	if lookups.Load() != 2 || !newerRelease(tag, "v1.9.9") || newerRelease(tag, "v2.0.0") || newerRelease(tag, tag) {
		t.Fatal("cache or release ordering is incorrect")
	}
	target := filepath.Join(t.TempDir(), "lazymcli")
	if err := os.WriteFile(target, []byte("previous binary"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := source.install(ctx, tag, target); err == nil || !strings.Contains(err.Error(), "checksum did not match") {
		t.Fatalf("corrupt archive should fail checksum: %v", err)
	}
	if got, err := os.ReadFile(target); err != nil || string(got) != "previous binary" {
		t.Fatalf("failed update changed binary: %q, %v", got, err)
	}

	if settings, err := loadUpdateSettings(); err != nil || settings.Mode != "notify" || settings.CacheMaxAge != time.Hour {
		t.Fatalf("unexpected defaults: %+v, %v", settings, err)
	}
	configDir, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(configDir, "lazymcli", "config.yaml")
	if err := os.MkdirAll(filepath.Dir(config), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config, []byte("updates:\n  mode: auto\n  cacheMaxAge: 2h30m\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if settings, err := loadUpdateSettings(); err != nil || settings.Mode != "auto" || settings.CacheMaxAge != 150*time.Minute {
		t.Fatalf("unexpected config: %+v, %v", settings, err)
	}

	previousSource := githubReleases
	githubReleases = source
	t.Cleanup(func() { githubReleases = previousSource })
	for _, width := range []int{80, 24} {
		m := browser{ctx: ctx, width: width, height: 24, updates: updateSettings{Mode: "off"}}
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
	if lookups.Load() != 4 {
		t.Fatal("manual checks must bypass the cache, even with startup checks off")
	}
}
