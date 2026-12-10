package update

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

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

func IsRelease(version string) bool {
	return releaseTag.MatchString(version)
}

func Check(ctx context.Context, version string, install bool, cacheMaxAge time.Duration) (string, error) {
	return githubReleases.check(ctx, version, install, cacheMaxAge)
}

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

func (r releaseSource) check(ctx context.Context, version string, install bool, cacheMaxAge time.Duration) (string, error) {
	tag, err := r.latest(ctx, cacheMaxAge)
	if err != nil {
		return "", fmt.Errorf("update check failed: %w", err)
	}
	if !IsRelease(version) {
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
