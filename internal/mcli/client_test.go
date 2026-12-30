package mcli

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestMCLIUpload(t *testing.T) {
	binary, err := exec.LookPath("mcli")
	if err != nil {
		t.Skip("official mcli binary not installed")
	}
	const content = "upload test contents"
	const objectPath = "/uploads/reports/my report.txt"
	received := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, location := r.URL.Query()["location"]
		switch {
		case r.Method == http.MethodGet && location:
			fmt.Fprint(w, `<LocationConstraint>us-east-1</LocationConstraint>`)
		case r.Method == http.MethodPut && r.URL.Path == objectPath:
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Errorf("read upload: %v", err)
			}
			select {
			case received <- string(body):
			default:
			}
			w.Header().Set("ETag", `"test"`)
		default:
			t.Errorf("unexpected S3 request: %s %s", r.Method, r.URL)
			http.Error(w, "unexpected request", http.StatusBadRequest)
		}
	}))
	defer server.Close()

	workdir := t.TempDir()
	configDir := t.TempDir()
	c := NewClient(binary, workdir, []string{
		"PATH=" + os.Getenv("PATH"), "HOME=" + configDir, "MC_CONFIG_DIR=" + configDir,
		"MC_UPDATE=off", "MINIO_UPDATE=off",
		"MC_HOST_uploadtest=" + strings.Replace(server.URL, "://", "://test-access:test-secret@", 1),
	})
	source := filepath.Join(t.TempDir(), "my report.txt")
	if err := os.WriteFile(source, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	destination := Location{Alias: "uploadtest", Bucket: "uploads", Prefix: "reports/"}
	if err := c.Upload(t.Context(), source, destination); err != nil {
		t.Fatal(err)
	}
	select {
	case body := <-received:
		if !strings.Contains(body, content) {
			t.Fatalf("object body = %q", body)
		}
	default:
		t.Fatal("upload succeeded without sending the object")
	}

	destination.Alias = "missingalias"
	if err := c.Upload(t.Context(), source, destination); err == nil {
		t.Fatal("upload succeeded with an unknown alias")
	}
	if _, err := os.Stat(filepath.Join(workdir, "missingalias")); !os.IsNotExist(err) {
		t.Fatalf("unexpected local destination: %v", err)
	}
}

func TestMCLICreateFolder(t *testing.T) {
	binary, err := exec.LookPath("mcli")
	if err != nil {
		t.Skip("official mcli binary not installed")
	}
	request := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Query().Has("location") {
			fmt.Fprint(w, `<LocationConstraint>us-east-1</LocationConstraint>`)
			return
		}
		body, err := io.ReadAll(r.Body)
		empty := len(body) == 0 || r.Header.Get("X-Amz-Decoded-Content-Length") == "0"
		if r.Method != http.MethodPut || r.URL.Path != "/uploads/current/reports/2026/" ||
			r.Header.Get("If-None-Match") != "*" || !empty || err != nil {
			t.Errorf("unexpected folder request: %s %s, If-None-Match=%q, body length=%d, read error=%v", r.Method, r.URL, r.Header.Get("If-None-Match"), len(body), err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		select {
		case request <- struct{}{}:
			w.Header().Set("ETag", `"test"`)
		default:
			w.WriteHeader(http.StatusPreconditionFailed)
		}
	}))
	defer server.Close()

	configDir := t.TempDir()
	c := NewClient(binary, t.TempDir(), []string{
		"PATH=" + os.Getenv("PATH"), "HOME=" + configDir, "MC_CONFIG_DIR=" + configDir,
		"MC_UPDATE=off", "MINIO_UPDATE=off",
		"MC_HOST_foldertest=" + strings.Replace(server.URL, "://", "://test-access:test-secret@", 1),
	})
	destination := Location{Alias: "foldertest", Bucket: "uploads", Prefix: "current/"}
	for _, invalid := range []string{"", "/reports", "../reports", "reports//2026"} {
		if err := c.CreateFolder(t.Context(), destination, invalid); err == nil {
			t.Errorf("accepted invalid folder %q", invalid)
		}
	}
	if err := c.CreateFolder(t.Context(), destination, "reports/2026/"); err != nil {
		t.Fatal(err)
	}
	if err := c.CreateFolder(t.Context(), destination, "reports/2026"); err == nil {
		t.Fatal("creation succeeded over an existing folder marker")
	}
	destination.Alias = "missingalias"
	if err := c.CreateFolder(t.Context(), destination, "reports"); err == nil {
		t.Fatal("creation succeeded with an unknown alias")
	}
}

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
			prefix, delimiter := r.URL.Query().Get("prefix"), r.URL.Query().Get("delimiter")
			if prefix == "" && delimiter == "/" {
				fmt.Fprint(w, `<ListBucketResult><CommonPrefixes><Prefix>docs/</Prefix></CommonPrefixes></ListBucketResult>`)
				return
			}
			if delimiter == "" && prefix == "docs/" {
				fmt.Fprint(w, `<ListBucketResult>`)
				for _, object := range []struct {
					key  string
					size int
				}{
					{"docs/", 0},
					{"docs/empty/", 0},
					{"docs/my report.pdf", len(content)},
					{"docs/sub/deeper/first.txt", 7},
					{"docs/sub/deeper/second.txt", 5},
					{"docs/sub/empty.txt", 0},
				} {
					fmt.Fprintf(w, `<Contents><Key>%s</Key><LastModified>%s</LastModified><Size>%d</Size></Contents>`, object.key, date, object.size)
				}
				fmt.Fprint(w, `</ListBucketResult>`)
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
	c := NewClient(binary, t.TempDir(), []string{
		"PATH=" + os.Getenv("PATH"), "HOME=" + configDir, "MC_CONFIG_DIR=" + configDir, "MC_UPDATE=off", "MINIO_UPDATE=off",
	})
	ctx := t.Context()
	aliases, err := c.Aliases(ctx)
	if err != nil || len(aliases) != 1 || aliases[0].Name != "test" {
		t.Fatalf("aliases: %+v, %v", aliases, err)
	}
	for _, check := range []struct {
		loc           Location
		pattern, want string
	}{
		{Location{Alias: "test"}, "", "uploads/"},
		{Location{Alias: "test", Bucket: "uploads"}, "", "docs/"},
		{Location{Alias: "test", Bucket: "uploads", Prefix: "docs/"}, "", "my report.pdf"},
		{Location{Alias: "test", Bucket: "uploads"}, "*.pdf", "docs/my report.pdf"},
		{Location{Alias: "test", Bucket: "uploads", Prefix: "docs/"}, "*.pdf", "my report.pdf"},
	} {
		entries, err := c.List(ctx, check.loc, check.pattern)
		if err != nil || len(entries) != 1 || entries[0].Name != check.want || entries[0].Target != check.loc.Target()+check.want {
			t.Fatalf("list %s (%s): %+v, %v; want %s", check.loc.Target(), check.pattern, entries, err, check.want)
		}
	}
	const target = "test/uploads/docs/my report.pdf"
	stats, err := c.FolderStats(ctx, Location{Alias: "test", Bucket: "uploads", Prefix: "docs/"})
	if err != nil {
		t.Fatal(err)
	}
	if stats.Total != (FolderTotals{Bytes: int64(len(content)) + 12, Files: 4, Folders: 3}) ||
		stats.Children["sub/"] != (FolderTotals{Bytes: 12, Files: 3, Folders: 1}) ||
		len(stats.Children) != 2 || stats.Children["empty/"] != (FolderTotals{}) {
		t.Fatalf("folder stats: %+v", stats)
	}
	stat, err := c.Stat(ctx, target)
	if err != nil || stat.Size != int64(len(content)) {
		t.Fatalf("stat: %+v, %v", stat, err)
	}
	base, dir, name := t.TempDir(), t.TempDir(), "renamed.pdf"
	destination, err := DownloadPath(base, filepath.Join(dir, name), "report.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Download(ctx, target, filepath.Dir(destination), filepath.Base(destination)); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(data) != content {
		t.Fatalf("download: %q, %v", data, err)
	}
	if err := c.Download(ctx, target, dir, name); err == nil {
		t.Fatal("download accepted an existing destination")
	}
	if err := c.AddAlias(ctx, [4]string{"test", "http://127.0.0.1:1", "other-access", "other-secret"}); err == nil {
		t.Fatal("addAlias accepted an existing name")
	}
	if err := c.AddAlias(ctx, [4]string{"new-provider", server.URL, "new-access", "new-secret"}); err != nil {
		t.Fatal(err)
	}
	aliases, err = c.Aliases(ctx)
	if err != nil || len(aliases) != 2 || aliases[0].Name != "new-provider" || aliases[1].Name != "test" {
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
		got, err := DownloadPath(base, tc.input, "report.pdf")
		if got != tc.want || (err != nil) != (tc.want == "") {
			t.Errorf("downloadPath(%q) = %q, %v; want %q", tc.input, got, err, tc.want)
		}
	}
}
