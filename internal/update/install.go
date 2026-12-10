package update

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

func updateTarget(ctx context.Context) (target, guidance string) {
	exe, _ := os.Executable()
	home, _ := os.UserHomeDir()
	switch {
	case strings.Contains(exe, "/Cellar/"), strings.Contains(exe, "/linuxbrew/"):
		return "", "Run brew upgrade lazymcli"
	case strings.HasPrefix(exe, "/nix/store/"):
		return "", "Upgrade through your Nix profile or system configuration"
	case strings.HasPrefix(exe, "/snap/"), strings.HasPrefix(exe, "/var/lib/snapd/snap/"):
		return "", "Run sudo snap refresh lazymcli"
	}
	if exe != "" && runtime.GOOS == "linux" {
		ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		for _, pkg := range []struct {
			query    []string
			guidance string
		}{
			{[]string{"dpkg-query", "-S"}, "Run sudo apt install --only-upgrade lazymcli"},
			{[]string{"pacman", "-Qo"}, "Upgrade with pacman (sudo pacman -Syu)"},
			{[]string{"apk", "info", "--who-owns"}, "Run sudo apk upgrade lazymcli"},
			{[]string{"rpm", "-qf"}, "Upgrade with your RPM package manager (dnf or zypper)"},
		} {
			if cmd := exec.CommandContext(ctx, pkg.query[0], append(pkg.query[1:], exe)...); cmd.Run() == nil {
				return "", pkg.guidance
			}
		}
	}
	// ponytail: only replace the installer's default path. Track install provenance before adding custom paths.
	if runtime.GOOS == "linux" && (runtime.GOARCH == "amd64" || runtime.GOARCH == "arm64") &&
		home != "" && exe == filepath.Join(home, ".local", "bin", "lazymcli") {
		return exe, ""
	}
	return "", "Upgrade with your package manager or rerun the standalone installer"
}

const maxUpdateBinary = 32 << 20

func (r releaseSource) download(ctx context.Context, url string, limit int64) ([]byte, error) {
	resp, err := r.request(ctx, http.MethodGet, url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if int64(len(data)) > limit {
		return nil, errors.New("release asset exceeds size limit")
	}
	return data, err
}

func (r releaseSource) install(ctx context.Context, tag, target string) error {
	url := r.base + "/download/" + tag + "/"
	archive := "lazymcli_" + tag + "_linux_" + runtime.GOARCH + ".tar.gz"
	sums, err := r.download(ctx, url+"SHA256SUMS", 64<<10)
	if err != nil {
		return err
	}
	var expected string
	for line := range strings.SplitSeq(string(sums), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[1] == "./"+archive {
			expected = fields[0]
			break
		}
	}
	if len(expected) != sha256.Size*2 {
		return errors.New("missing release archive checksum")
	}
	data, err := r.download(ctx, url+archive, maxUpdateBinary)
	if err != nil {
		return err
	}
	if fmt.Sprintf("%x", sha256.Sum256(data)) != expected {
		return errors.New("release archive checksum did not match")
	}
	return replaceExecutable(ctx, target, data)
}

func replaceExecutable(ctx context.Context, target string, data []byte) error {
	r, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return err
	}
	defer r.Close()
	archive := tar.NewReader(r)
	header, err := archive.Next()
	if err != nil || header.Name != "lazymcli" || header.Typeflag != tar.TypeReg || header.Size <= 0 || header.Size > maxUpdateBinary {
		return errors.New("invalid lazymcli release archive")
	}
	stage, err := os.CreateTemp(filepath.Dir(target), ".lazymcli-*")
	if err != nil {
		return err
	}
	defer os.Remove(stage.Name())
	defer stage.Close()
	if _, err := io.Copy(stage, archive); err != nil {
		return err
	}
	if err := stage.Chmod(0755); err != nil {
		return err
	}
	if err := stage.Sync(); err != nil {
		return err
	}
	if err := stage.Close(); err != nil {
		return err
	}
	unlock, err := lockUpdate(target)
	if err != nil {
		return err
	}
	defer unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	return os.Rename(stage.Name(), target)
}
