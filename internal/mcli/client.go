package mcli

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
	"unicode"
	"unicode/utf8"
)

type Location struct {
	Alias, Bucket, Prefix string
}

func (l Location) Target() string {
	if l.Bucket == "" {
		return l.Alias + "/"
	}
	return l.Alias + "/" + l.Bucket + "/" + l.Prefix
}

func (l Location) Parent() Location {
	switch {
	case l.Prefix != "":
		prefix := strings.TrimSuffix(l.Prefix, "/")
		l.Prefix = prefix[:strings.LastIndexByte(prefix, '/')+1]
	case l.Bucket != "":
		l.Bucket = ""
	default:
		l.Alias = ""
	}
	return l
}

type Entry struct {
	Name, Target string
	Folder       bool
	Size         int64
}

type Client struct {
	binary, workdir string
	env             []string
}

func NewClient(binary, workdir string, env []string) Client {
	return Client{binary: binary, workdir: workdir, env: env}
}

func (c Client) command(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, c.binary, append([]string{"--quiet", "--no-color", "--disable-pager"}, args...)...)
	cmd.Dir = c.workdir
	cmd.Env = c.env
	return cmd
}

var (
	aliasName  = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*$`)
	bucketName = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`)
)

func ValidAlias(name string) bool  { return aliasName.MatchString(name) }
func ValidBucket(name string) bool { return bucketName.MatchString(name) }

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

func readJSON[T any](ctx context.Context, c Client, args ...string) ([]T, error) {
	var records []T
	err := scanJSON(ctx, c, 2*time.Minute, 32<<20, func(record T) error {
		records = append(records, record)
		return nil
	}, args...)
	if err != nil {
		return nil, err
	}
	return records, nil
}

func scanJSON[T any](ctx context.Context, c Client, timeout time.Duration, limit int64, visit func(T) error, args ...string) error {
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	cmd := c.command(ctx, append([]string{"--json"}, args...)...)
	stdout, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return errors.New("could not start mcli")
	}

	var output io.Reader = stdout
	capped := &io.LimitedReader{R: stdout, N: limit}
	if limit > 0 {
		output = capped
	}
	decoder := json.NewDecoder(output)
	var visitErr error
	for {
		var record T
		err = decoder.Decode(&record)
		if err != nil {
			break
		}
		if visitErr = visit(record); visitErr != nil {
			break
		}
	}
	exceeded := limit > 0 && capped.N == 0
	if exceeded || err != io.EOF {
		_ = cmd.Process.Kill()
	}
	waitErr := cmd.Wait()
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case exceeded:
		return errors.New("mcli output exceeds 32 MiB; use a narrower prefix")
	case visitErr != nil:
		return visitErr
	case err != io.EOF:
		return fmt.Errorf("mcli %s returned invalid JSON", args[0])
	case waitErr != nil:
		return commandError(args[0])
	}
	return nil
}

// mcli diagnostics can contain credentials. Never forward child stderr or error bodies.
func commandError(action string) error {
	return fmt.Errorf("mcli %s failed; check alias, connectivity and permissions", action)
}

type aliasRecord struct{ Status, Alias, URL string }

func (c Client) aliasRecords(ctx context.Context) ([]aliasRecord, error) {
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

func (c Client) Aliases(ctx context.Context) ([]Entry, error) {
	records, err := c.aliasRecords(ctx)
	if err != nil {
		return nil, err
	}
	var entries []Entry
	seen := make(map[string]bool)
	for _, record := range records {
		u, err := url.Parse(record.URL)
		if err != nil || !validEndpointHost(u) || !ValidAlias(record.Alias) || seen[record.Alias] {
			continue
		}
		seen[record.Alias] = true
		entries = append(entries, Entry{Name: record.Alias, Folder: true})
	}
	slices.SortFunc(entries, func(a, b Entry) int { return strings.Compare(a.Name, b.Name) })
	return entries, nil
}

func validEndpointHost(u *url.URL) bool {
	return u.Hostname() != "" && (u.Scheme == "http" || u.Scheme == "https") && u.User == nil
}

// ValidateProvider returns the index of the invalid field if validation fails.
func ValidateProvider(fields [4]string) (int, error) {
	if !ValidAlias(fields[0]) {
		return 0, errors.New("alias must start with a letter; use letters, digits, - or _")
	}
	endpoint := fields[1]
	u, err := url.Parse(endpoint)
	if err != nil || !validEndpointHost(u) || u.ForceQuery || u.RawQuery != "" ||
		strings.ContainsRune(endpoint, '#') || (u.EscapedPath() != "" && u.EscapedPath() != "/") {
		return 1, errors.New("enter an HTTP(S) endpoint without credentials, bucket path, query or fragment")
	}
	for i := 2; i < len(fields); i++ {
		key := fields[i]
		if strings.TrimSpace(key) == "" || len(key) > 2048 || !utf8.ValidString(key) ||
			strings.ContainsFunc(key, func(r rune) bool { return !unicode.IsPrint(r) }) {
			return i, errors.New("enter a non-empty access key and secret key")
		}
	}
	return 0, nil
}

func (c Client) AddAlias(ctx context.Context, fields [4]string) error {
	if _, err := ValidateProvider(fields); err != nil {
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

type listRecord struct {
	Status, Type, Key string
	Size              int64
}

func (c Client) List(ctx context.Context, l Location, pattern string) ([]Entry, error) {
	target := l.Target()
	action := "ls"
	args := []string{"ls", "--", target}
	if pattern != "" {
		action = "find"
		args = []string{"find", "--name=" + pattern, "--", target}
	}
	records, err := readJSON[listRecord](ctx, c, args...)
	if err != nil {
		return nil, err
	}
	var entries []Entry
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
		if l.Bucket == "" && (!folder || !ValidBucket(strings.TrimSuffix(key, "/"))) {
			continue
		}
		entries = append(entries, Entry{Name: key, Target: target + key, Size: record.Size, Folder: folder})
	}
	slices.SortStableFunc(entries, func(a, b Entry) int {
		if a.Folder != b.Folder {
			if a.Folder {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Name, b.Name)
	})
	return entries, nil
}

func (c Client) CreateFolder(ctx context.Context, l Location, folder string) error {
	if !ValidAlias(l.Alias) || !ValidBucket(l.Bucket) || l.Prefix != "" && !strings.HasSuffix(l.Prefix, "/") {
		return errors.New("open a bucket before creating a folder")
	}
	folder = strings.TrimSuffix(folder, "/")
	key := l.Prefix + folder + "/"
	if !remoteKey(folder) || strings.HasPrefix(key, "/") || strings.Contains(key, "//") ||
		!remoteKey(key) || len(key) > 1024 || !utf8.ValidString(key) ||
		strings.ContainsFunc(key, func(r rune) bool { return !unicode.IsPrint(r) }) {
		return errors.New("enter a relative folder path, such as reports/2026")
	}

	// Block mcli mb from falling back to a local mkdir if the alias is missing.
	dir, err := os.MkdirTemp(c.workdir, "mkdir-*")
	if err != nil {
		return errors.New("could not prepare folder creation")
	}
	defer os.RemoveAll(dir)
	if err := os.WriteFile(filepath.Join(dir, l.Alias), nil, 0600); err != nil {
		return errors.New("could not prepare folder creation")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := c.command(ctx, "--custom-header=If-None-Match:*", "mb", "--", l.Alias+"/"+l.Bucket+"/"+key)
	cmd.Dir = dir
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New("could not create folder; check if it already exists or if the bucket allows writes")
	}
	return nil
}

type ObjectStat struct {
	Status, Type, ETag, VersionID string
	Size                          int64
	LastModified                  time.Time
	Metadata                      map[string]string
}

func (c Client) Stat(ctx context.Context, target string) (ObjectStat, error) {
	records, err := readJSON[ObjectStat](ctx, c, "stat", "--no-list", "--", target)
	if err != nil {
		return ObjectStat{}, err
	}
	if len(records) != 1 || records[0].Status != "success" || records[0].Type != "file" {
		return ObjectStat{}, commandError("stat")
	}
	return records[0], nil
}

func LocalName(name string) bool {
	return filepath.IsLocal(name) && filepath.Base(name) == name && name != "." &&
		!strings.ContainsAny(name, "/\\\x00")
}

func ResolveLocalPath(base, input string) (string, error) {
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

func DownloadPath(base, input, name string) (string, error) {
	destination, err := ResolveLocalPath(base, input)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(destination)
	if err == nil && info.IsDir() {
		if !LocalName(name) {
			return "", errors.New("enter a full destination path with a valid filename")
		}
		return filepath.Join(destination, name), nil
	}
	if os.IsPathSeparator(input[len(input)-1]) {
		return "", errors.New("destination folder must already exist")
	}
	if !LocalName(filepath.Base(input)) {
		return "", errors.New("enter a valid destination filename")
	}
	if parent, err := os.Stat(filepath.Dir(destination)); err != nil || !parent.IsDir() {
		return "", errors.New("destination folder must already exist")
	}
	return destination, nil
}

func (c Client) Download(ctx context.Context, target, directory, name string) error {
	if !LocalName(name) {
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

func (c Client) Upload(ctx context.Context, source string, destination Location) error {
	name := filepath.Base(source)
	if !filepath.IsAbs(source) || !LocalName(name) {
		return errors.New("invalid local filename")
	}
	if !ValidAlias(destination.Alias) || !ValidBucket(destination.Bucket) ||
		destination.Prefix != "" && (!remoteKey(destination.Prefix) ||
			strings.HasPrefix(destination.Prefix, "/") || !strings.HasSuffix(destination.Prefix, "/")) {
		return errors.New("choose a valid upload bucket or folder")
	}
	info, err := os.Stat(source)
	if err != nil || !info.Mode().IsRegular() {
		return errors.New("source must be a readable regular file")
	}

	// Unlike cp, put rejects local destinations if the alias cannot be resolved.
	// Some mcli versions report preparation errors in JSON but still exit zero.
	type putRecord struct{ Status, Target string }
	uploaded := false
	err = scanJSON(ctx, c, 0, 32<<20, func(record putRecord) error {
		if record.Status != "success" {
			return commandError("put")
		}
		uploaded = uploaded || record.Target != ""
		return nil
	}, "put", "--", source, destination.Target()+name)
	if err != nil {
		return err
	}
	if !uploaded {
		return commandError("put")
	}
	return nil
}
