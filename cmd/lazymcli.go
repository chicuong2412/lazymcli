package cmd

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"lazymcli/internal/mcli"
	"lazymcli/internal/tui"
	"lazymcli/internal/update"
)

// Run dispatches the command line or opens the terminal browser.
func Run(args []string, version string) error {
	const usage = "Usage: lazymcli [--theme default|gruvbox|dracula|tokyo-night] [ALIAS[/BUCKET]]\n       lazymcli --version\n       lazymcli update [check]"
	if slices.Equal(args, []string{"--version"}) {
		fmt.Println("lazymcli", version)
		return nil
	}
	if slices.Equal(args, []string{"--help"}) || slices.Equal(args, []string{"-h"}) {
		fmt.Println(usage)
		return nil
	}
	if len(args) > 0 && args[0] == "update" {
		if len(args) > 1 && !slices.Equal(args[1:], []string{"check"}) {
			return errors.New("Usage: lazymcli update [check]")
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		message, err := update.Check(ctx, version, len(args) == 1, 0)
		if err == nil {
			fmt.Println(message)
		}
		return err
	}
	flags := flag.NewFlagSet("lazymcli", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	themeName := flags.String("theme", "default", "color theme")
	if err := flags.Parse(args); err != nil {
		return errors.New(usage)
	}
	themeIndex := tui.FindTheme(*themeName)
	if themeIndex < 0 {
		return errors.New("invalid theme: choose default, gruvbox, dracula, or tokyo-night")
	}
	if flags.NFlag() == 0 {
		themeIndex = -1 // Let the saved configuration choose the startup theme.
	}
	args = flags.Args()
	var start mcli.Location
	if len(args) > 1 {
		return errors.New(usage)
	}
	if len(args) == 1 {
		alias, bucket, scoped := strings.Cut(args[0], "/")
		if !mcli.ValidAlias(alias) || scoped && !mcli.ValidBucket(bucket) {
			return errors.New(usage)
		}
		start = mcli.Location{Alias: alias, Bucket: bucket}
	}
	binary, err := exec.LookPath("mcli")
	if errors.Is(err, exec.ErrNotFound) && runtime.GOOS == "linux" {
		// Debian and Ubuntu package the MinIO executable under this name.
		binary, err = exec.LookPath("minio-client")
	}
	if err != nil || !filepath.IsAbs(binary) {
		return errors.New("install the MinIO Client (mcli) in an absolute PATH directory")
	}
	downloadDir, err := os.Getwd()
	if err != nil {
		return errors.New("could not get the download directory")
	}
	// mcli can interpret an unknown alias as a local path. Isolate relative paths.
	workdir, err := os.MkdirTemp("", "lazymcli-*")
	if err != nil {
		return errors.New("could not create a private mcli working directory")
	}
	defer os.Remove(workdir)
	var env []string
	for _, item := range os.Environ() {
		key, _, _ := strings.Cut(item, "=")
		switch strings.ToUpper(key) {
		case "MC_CONFIG_DIR", "MC_DEBUG", "MC_INSECURE", "MC_JSON", "MC_UPDATE", "MINIO_UPDATE":
			continue
		}
		env = append(env, item)
	}
	if config := os.Getenv("MC_CONFIG_DIR"); config != "" {
		if !filepath.IsAbs(config) {
			config = filepath.Join(downloadDir, config)
		}
		env = append(env, "MC_CONFIG_DIR="+config)
	}
	env = append(env, "MC_UPDATE=off", "MINIO_UPDATE=off")
	c := mcli.NewClient(binary, workdir, env)
	return tui.Run(context.Background(), c, start, downloadDir, themeIndex, version)
}
