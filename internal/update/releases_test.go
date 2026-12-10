package update

import (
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
)

func TestReleaseUpdates(t *testing.T) {
	for _, key := range []string{"HOME", "XDG_CACHE_HOME", "LocalAppData"} {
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
	ctx := t.Context()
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

	for range 2 {
		notice, err := source.check(ctx, "dev", false, 0)
		if err != nil || !strings.Contains(notice, tag) {
			t.Fatalf("manual check: %q, %v", notice, err)
		}
	}
	if lookups.Load() != 4 {
		t.Fatal("manual checks must bypass the cache")
	}
}
