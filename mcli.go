package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"
)

type location struct {
	alias, bucket, prefix string
}

func (l location) target() string {
	if l.bucket == "" {
		return l.alias + "/"
	}
	return l.alias + "/" + l.bucket + "/" + l.prefix
}

type entry struct {
	name, target string
	folder       bool
	size         int64
}

type client struct {
	binary, workdir string
	env             []string
}

func (c client) command(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, c.binary, append([]string{"--quiet", "--no-color", "--disable-pager"}, args...)...)
	cmd.Dir = c.workdir
	cmd.Env = c.env
	return cmd
}

var (
	aliasName  = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*$`)
	bucketName = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`)
)

func remoteKey(key string) bool {
	if key == "" || strings.ContainsRune(key, 0) || runtime.GOOS == "windows" && strings.Contains(key, `\`) {
		return false
	}
	for segment := range strings.SplitSeq(key, "/") {
		if segment == "." || segment == ".." {
			return false
		}
	}
	return true
}

func readJSON[T any](ctx context.Context, c client, args ...string) ([]T, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	cmd := c.command(ctx, append([]string{"--json"}, args...)...)
	stdout, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return nil, errors.New("could not start mcli")
	}

	// ponytail: cap buffered results; use incremental rendering for larger listings.
	output := &io.LimitedReader{R: stdout, N: 32 << 20}
	decoder := json.NewDecoder(output)
	var records []T
	for {
		var record T
		err = decoder.Decode(&record)
		if err != nil {
			break
		}
		records = append(records, record)
	}
	if output.N == 0 || err != io.EOF {
		_ = cmd.Process.Kill()
	}
	waitErr := cmd.Wait()
	switch {
	case ctx.Err() != nil:
		return nil, ctx.Err()
	case output.N == 0:
		return nil, errors.New("mcli output exceeds 32 MiB; use a narrower prefix")
	case err != io.EOF:
		return nil, fmt.Errorf("mcli %s returned invalid JSON", args[0])
	case waitErr != nil:
		return nil, commandError(args[0])
	}
	return records, nil
}

// mcli diagnostics can contain credentials. Never forward child stderr or error bodies.
func commandError(action string) error {
	return fmt.Errorf("mcli %s failed; check alias, connectivity and permissions", action)
}

type aliasRecord struct{ Status, Alias, URL string }

func (c client) aliasRecords(ctx context.Context) ([]aliasRecord, error) {
	records, err := readJSON[aliasRecord](ctx, c, "alias", "list")
	if err != nil {
		return nil, err
	}
	for _, record := range records {
		if record.Status != "success" {
			return nil, commandError("alias list")
		}
	}
	return records, nil
}

func (c client) aliases(ctx context.Context) ([]entry, error) {
	records, err := c.aliasRecords(ctx)
	if err != nil {
		return nil, err
	}
	var entries []entry
	seen := make(map[string]bool)
	for _, record := range records {
		u, err := url.Parse(record.URL)
		if err != nil || !validEndpointHost(u) || !aliasName.MatchString(record.Alias) || seen[record.Alias] {
			continue
		}
		seen[record.Alias] = true
		entries = append(entries, entry{name: record.Alias, folder: true})
	}
	slices.SortFunc(entries, func(a, b entry) int { return strings.Compare(a.name, b.name) })
	return entries, nil
}

func validEndpointHost(u *url.URL) bool {
	return u.Hostname() != "" && (u.Scheme == "http" || u.Scheme == "https") && u.User == nil
}

func (c client) addAlias(ctx context.Context, fields [4]string) error {
	if _, err := validateProvider(fields); err != nil {
		return err
	}
	name, endpoint, accessKey, secretKey := fields[0], fields[1], fields[2], fields[3]
	records, err := c.aliasRecords(ctx)
	if err != nil {
		return err
	}
	for _, record := range records {
		if record.Alias == name {
			return errors.New("alias already exists; choose a different name")
		}
	}
	for _, entry := range c.env {
		key, _, _ := strings.Cut(entry, "=")
		if key == "MC_HOST_"+name {
			return errors.New("alias already exists in the environment; choose a different name")
		}
	}

	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	// Explicit S3v4 lets mcli save the alias without probing the endpoint.
	cmd := c.command(ctx, "alias", "set", "--api=S3v4", "--", name, endpoint)
	cmd.Stdin = io.MultiReader(strings.NewReader(accessKey), strings.NewReader("\n"), strings.NewReader(secretKey), strings.NewReader("\n"))
	if cmd.Run() != nil {
		if ctx.Err() != nil {
			return errors.New("alias save interrupted; refresh the alias list before retrying")
		}
		return errors.New("mcli could not save alias; check endpoint, key format and config permissions")
	}
	return nil
}

func (c client) list(ctx context.Context, l location, pattern string) ([]entry, error) {
	type object struct {
		Status, Type, Key string
		Size              int64
	}
	target := l.target()
	action := "ls"
	args := []string{"ls", "--", target}
	if pattern != "" {
		action = "find"
		args = []string{"find", "--name=" + pattern, "--", target}
	}
	records, err := readJSON[object](ctx, c, args...)
	if err != nil {
		return nil, err
	}
	var entries []entry
	for _, record := range records {
		if record.Status != "success" {
			return nil, commandError(action)
		}
		key := record.Key
		if pattern != "" {
			var ok bool
			key, ok = strings.CutPrefix(key, target)
			if !ok || record.Type == "folder" || strings.HasSuffix(key, "/") {
				continue
			}
		}
		if !remoteKey(key) {
			continue
		}
		folder := record.Type == "folder"
		if l.bucket == "" && (!folder || !bucketName.MatchString(strings.TrimSuffix(key, "/"))) {
			continue
		}
		entries = append(entries, entry{name: key, target: target + key, size: record.Size, folder: folder})
	}
	slices.SortStableFunc(entries, func(a, b entry) int {
		if a.folder != b.folder {
			if a.folder {
				return -1
			}
			return 1
		}
		return strings.Compare(a.name, b.name)
	})
	return entries, nil
}

type objectStat struct {
	Status, Type, ETag, VersionID string
	Size                          int64
	LastModified                  time.Time
	Metadata                      map[string]string
}

func (c client) stat(ctx context.Context, target string) (objectStat, error) {
	records, err := readJSON[objectStat](ctx, c, "stat", "--no-list", "--", target)
	if err != nil {
		return objectStat{}, err
	}
	if len(records) != 1 || records[0].Status != "success" || records[0].Type != "file" {
		return objectStat{}, commandError("stat")
	}
	return records[0], nil
}

func localName(name string) bool {
	return filepath.IsLocal(name) && filepath.Base(name) == name && name != "." &&
		!strings.ContainsAny(name, "/\\\x00")
}

func resolveLocalPath(base, input string) (string, error) {
	if input == "" || strings.ContainsRune(input, 0) {
		return "", errors.New("enter a local file or folder path")
	}
	if input == "~" || len(input) > 1 && input[0] == '~' && os.IsPathSeparator(input[1]) {
		home, err := os.UserHomeDir()
		if err != nil || !filepath.IsAbs(home) {
			return "", errors.New("could not find home directory")
		}
		input = filepath.Join(home, input[1:])
	}
	destination := filepath.Clean(input)
	if !filepath.IsAbs(destination) {
		if filepath.VolumeName(destination) != "" || os.IsPathSeparator(destination[0]) {
			return "", errors.New("enter an absolute path or a path relative to the launch directory")
		}
		destination = filepath.Join(base, destination)
	}
	return destination, nil
}

func downloadPath(base, input, name string) (string, error) {
	destination, err := resolveLocalPath(base, input)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(destination)
	if err == nil && info.IsDir() {
		if !localName(name) {
			return "", errors.New("enter a full destination path with a valid filename")
		}
		return filepath.Join(destination, name), nil
	}
	if os.IsPathSeparator(input[len(input)-1]) {
		return "", errors.New("destination folder must already exist")
	}
	if !localName(filepath.Base(input)) {
		return "", errors.New("enter a valid destination filename")
	}
	if parent, err := os.Stat(filepath.Dir(destination)); err != nil || !parent.IsDir() {
		return "", errors.New("destination folder must already exist")
	}
	return destination, nil
}

func (c client) download(ctx context.Context, target, directory, name string) error {
	if !localName(name) {
		return errors.New("enter a single local filename")
	}
	destination := filepath.Join(directory, name)
	if _, err := os.Lstat(destination); err == nil {
		return errors.New("destination already exists")
	} else if !errors.Is(err, os.ErrNotExist) {
		return errors.New("could not check destination")
	}
	file, err := os.CreateTemp(directory, ".lazymcli-*")
	if err != nil {
		return errors.New("could not create temporary download")
	}
	defer os.Remove(file.Name())

	// Stream only a remote source. mcli never receives a writable target.
	cmd := c.command(ctx, "cat", "--", target)
	cmd.Stdout = file
	runErr := cmd.Run()
	closeErr := file.Close()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if runErr != nil || closeErr != nil {
		return errors.New("download failed; check alias, permissions and free disk space")
	}
	// Publish only complete files. Link also refuses concurrent writes and symlinks.
	if err := os.Link(file.Name(), destination); err != nil {
		if errors.Is(err, os.ErrExist) {
			return errors.New("destination already exists")
		}
		return errors.New("could not save download; destination must support hard links")
	}
	return nil
}
