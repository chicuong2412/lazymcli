package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestMCLIReadOnly(t *testing.T) {
	binary, err := exec.LookPath("mcli")
	if err != nil {
		t.Skip("official mcli binary not installed")
	}
	const content = "test contents"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		const date = "2025-01-01T00:00:00Z"
		_, location := r.URL.Query()["location"]
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/":
			fmt.Fprintf(w, `<ListAllMyBucketsResult><Buckets><Bucket><Name>uploads</Name><CreationDate>%s</CreationDate></Bucket></Buckets></ListAllMyBucketsResult>`, date)
		case r.Method == http.MethodGet && location:
			fmt.Fprint(w, `<LocationConstraint>us-east-1</LocationConstraint>`)
		case r.Method == http.MethodHead && r.URL.Path == "/uploads/":
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodGet && r.URL.Path == "/uploads/":
			if r.URL.Query().Get("prefix") == "" && r.URL.Query().Get("delimiter") == "/" {
				fmt.Fprint(w, `<ListBucketResult><CommonPrefixes><Prefix>docs/</Prefix></CommonPrefixes></ListBucketResult>`)
				return
			}
			fmt.Fprintf(w, `<ListBucketResult><Contents><Key>docs/my report.pdf</Key><LastModified>%s</LastModified><Size>%d</Size><ETag>"test"</ETag></Contents></ListBucketResult>`, date, len(content))
		case (r.Method == http.MethodHead || r.Method == http.MethodGet) && r.URL.Path == "/uploads/docs/my report.pdf":
			w.Header().Set("Content-Type", "application/pdf")
			w.Header().Set("Content-Length", fmt.Sprint(len(content)))
			w.Header().Set("Last-Modified", "Wed, 01 Jan 2025 00:00:00 GMT")
			w.Header().Set("ETag", `"test"`)
			if r.Method == http.MethodGet {
				fmt.Fprint(w, content)
			}
		case r.Method == http.MethodHead && r.URL.Path == "/uploads/docs/":
			w.WriteHeader(http.StatusNotFound)
		default:
			t.Errorf("unexpected S3 request: %s %s", r.Method, r.URL)
			http.Error(w, "unexpected request", http.StatusBadRequest)
		}
	}))
	defer server.Close()

	configDir := t.TempDir()
	config, err := json.Marshal(map[string]any{
		"version": "10",
		"aliases": map[string]map[string]string{
			"test": {"url": server.URL, "accessKey": "test-access", "secretKey": "test-secret", "api": "S3v4", "path": "on"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(configDir, "config.json"), config, 0600); err != nil {
		t.Fatal(err)
	}
	c := client{binary: binary, workdir: t.TempDir(), env: []string{
		"PATH=" + os.Getenv("PATH"), "HOME=" + configDir, "MC_CONFIG_DIR=" + configDir, "MC_UPDATE=off", "MINIO_UPDATE=off",
	}}
	ctx := t.Context()
	aliases, err := c.aliases(ctx)
	if err != nil || len(aliases) != 1 || aliases[0].name != "test" {
		t.Fatalf("aliases: %+v, %v", aliases, err)
	}
	for _, check := range []struct {
		loc           location
		pattern, want string
	}{
		{location{alias: "test"}, "", "uploads/"},
		{location{alias: "test", bucket: "uploads"}, "", "docs/"},
		{location{alias: "test", bucket: "uploads", prefix: "docs/"}, "", "my report.pdf"},
		{location{alias: "test", bucket: "uploads"}, "*.pdf", "docs/my report.pdf"},
		{location{alias: "test", bucket: "uploads", prefix: "docs/"}, "*.pdf", "my report.pdf"},
	} {
		entries, err := c.list(ctx, check.loc, check.pattern)
		if err != nil || len(entries) != 1 || entries[0].name != check.want || entries[0].target != check.loc.target()+check.want {
			t.Fatalf("list %s (%s): %+v, %v; want %s", check.loc.target(), check.pattern, entries, err, check.want)
		}
	}
	const target = "test/uploads/docs/my report.pdf"
	stat, err := c.stat(ctx, target)
	if err != nil || stat.Size != int64(len(content)) {
		t.Fatalf("stat: %+v, %v", stat, err)
	}
	base, dir, name := t.TempDir(), t.TempDir(), "renamed.pdf"
	destination, err := downloadPath(base, filepath.Join(dir, name), "report.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.download(ctx, target, filepath.Dir(destination), filepath.Base(destination)); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(data) != content {
		t.Fatalf("download: %q, %v", data, err)
	}
	if err := c.download(ctx, target, dir, name); err == nil {
		t.Fatal("download accepted an existing destination")
	}
	if err := c.addAlias(ctx, [4]string{"test", "http://127.0.0.1:1", "other-access", "other-secret"}); err == nil {
		t.Fatal("addAlias accepted an existing name")
	}
	if err := c.addAlias(ctx, [4]string{"new-provider", server.URL, "new-access", "new-secret"}); err != nil {
		t.Fatal(err)
	}
	aliases, err = c.aliases(ctx)
	if err != nil || len(aliases) != 2 || aliases[0].name != "new-provider" || aliases[1].name != "test" {
		t.Fatalf("aliases after save: %+v, %v", aliases, err)
	}
}

func TestDownloadPath(t *testing.T) {
	base, home := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	folder := filepath.Join(base, "my reports")
	if err := os.Mkdir(folder, 0700); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ input, want string }{
		{"report.pdf", filepath.Join(base, "report.pdf")},
		{"my reports", filepath.Join(folder, "report.pdf")},
		{folder + string(os.PathSeparator), filepath.Join(folder, "report.pdf")},
		{filepath.Join("my reports", "renamed.pdf"), filepath.Join(folder, "renamed.pdf")},
		{"~/renamed.pdf", filepath.Join(home, "renamed.pdf")},
		{"~", filepath.Join(home, "report.pdf")},
		{"missing/", ""},
		{"missing/report.pdf", ""},
		{"", ""},
	} {
		got, err := downloadPath(base, tc.input, "report.pdf")
		if got != tc.want || (err != nil) != (tc.want == "") {
			t.Errorf("downloadPath(%q) = %q, %v; want %q", tc.input, got, err, tc.want)
		}
	}
}
