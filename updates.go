package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"go.yaml.in/yaml/v3"
)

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
	ctx, maxAge, install := m.ctx, m.updates.CacheMaxAge, m.updates.Mode == "auto"
	if manual {
		maxAge, install = 0, false
	}
	return func() tea.Msg {
		notice, err := githubReleases.update(ctx, install, maxAge)
		if err != nil && (manual || install) {
			notice = printable(err.Error())
		}
		return updateResult{notice: notice, manual: manual}
	}
}

type updateSettings struct {
	Mode        string        `yaml:"mode"`
	CacheMaxAge time.Duration `yaml:"cacheMaxAge"`
}

func loadUpdateSettings() (updateSettings, error) {
	config := struct {
		Updates updateSettings `yaml:"updates"`
	}{Updates: updateSettings{Mode: "notify", CacheMaxAge: time.Hour}}
	dir, err := os.UserConfigDir()
	if err != nil {
		return updateSettings{}, err
	}
	f, err := os.Open(filepath.Join(dir, "lazymcli", "config.yaml"))
	if errors.Is(err, os.ErrNotExist) {
		return config.Updates, nil
	}
	if err != nil {
		return updateSettings{}, err
	}
	defer f.Close()
	decoder := yaml.NewDecoder(f)
	decoder.KnownFields(true)
	if err := decoder.Decode(&config); err != nil && !errors.Is(err, io.EOF) {
		return updateSettings{}, err
	}
	if config.Updates.Mode != "off" && config.Updates.Mode != "notify" && config.Updates.Mode != "auto" {
		return updateSettings{}, errors.New("updates.mode must be off, notify, or auto")
	}
	if config.Updates.CacheMaxAge <= 0 {
		return updateSettings{}, errors.New("updates.cacheMaxAge must be a positive duration")
	}
	return config.Updates, nil
}

type releaseSource struct {
	base string
	http *http.Client
}

var githubReleases = releaseSource{
	base: "https://github.com/chicuong2412/lazymcli/releases",
	http: &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" || len(via) >= 10 {
			return errors.New("invalid release redirect")
		}
		return nil
	}},
}

var releaseTag = regexp.MustCompile(`^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

func newerRelease(latest, current string) bool {
	currentParts := strings.Split(current[1:], ".")
	for i, part := range strings.Split(latest[1:], ".") {
		if n := cmp.Compare(len(part), len(currentParts[i])); n != 0 {
			return n > 0
		}
		if part != currentParts[i] {
			return part > currentParts[i]
		}
	}
	return false
}

type releaseLookup struct {
	Tag       string    `json:"tag"`
	CheckedAt time.Time `json:"checkedAt"`
}

func (r releaseSource) latest(ctx context.Context, cacheMaxAge time.Duration) (string, error) {
	cacheDir, _ := os.UserCacheDir()
	cache := filepath.Join(cacheDir, "lazymcli", "release.json")
	if cacheDir != "" && cacheMaxAge > 0 {
		if data, err := os.ReadFile(cache); err == nil {
			var lookup releaseLookup
			if json.Unmarshal(data, &lookup) == nil && releaseTag.MatchString(lookup.Tag) {
				if age := time.Since(lookup.CheckedAt); age >= 0 && age < cacheMaxAge {
					return lookup.Tag, nil
				}
			}
		}
	}
	resp, err := r.request(ctx, http.MethodHead, r.base+"/latest")
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	tag, ok := strings.CutPrefix(resp.Request.URL.String(), r.base+"/tag/")
	if !ok || !releaseTag.MatchString(tag) {
		return "", errors.New("GitHub did not return a stable release tag")
	}
	if cacheDir != "" {
		// Cache writes are best-effort; a failed write must not block updates.
		if os.MkdirAll(filepath.Dir(cache), 0700) == nil {
			data, _ := json.Marshal(releaseLookup{Tag: tag, CheckedAt: time.Now()})
			if f, err := os.CreateTemp(filepath.Dir(cache), ".release-*"); err == nil {
				defer os.Remove(f.Name())
				_, writeErr := f.Write(data)
				if f.Close() == nil && writeErr == nil {
					_ = os.Rename(f.Name(), cache)
				}
			}
		}
	}
	return tag, nil
}

func (r releaseSource) request(ctx context.Context, method, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "lazymcli")
	if method == http.MethodHead {
		req.Header.Set("Cache-Control", "no-cache")
	}
	resp, err := r.http.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("GitHub release request returned HTTP %d", resp.StatusCode)
	}
	return resp, nil
}

func (r releaseSource) update(ctx context.Context, install bool, cacheMaxAge time.Duration) (string, error) {
	tag, err := r.latest(ctx, cacheMaxAge)
	if err != nil {
		return "", fmt.Errorf("update check failed: %w", err)
	}
	if !releaseTag.MatchString(version) {
		return "Latest release: " + tag + " (development build; rebuild from source)", nil
	}
	if !newerRelease(tag, version) {
		if cacheMaxAge > 0 {
			return "", nil
		}
		return "Up to date (" + version + ")", nil
	}
	available := "Update available: " + tag
	if !install {
		return available + " · Run lazymcli update", nil
	}
	target, guidance := updateTarget(ctx)
	if target == "" {
		return available + " · " + guidance, nil
	}
	if err := r.install(ctx, tag, target); err != nil {
		return "", fmt.Errorf("could not install %s: %w", tag, err)
	}
	return "Installed " + tag + " · Restart lazymcli", nil
}
