package main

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
	"slices"
	"strings"
)

var version = "dev" // Set by the release build with -ldflags.

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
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
		message, err := githubReleases.update(ctx, len(args) == 1, 0)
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
	themeIndex := slices.IndexFunc(themes[:], func(t theme) bool {
		return strings.EqualFold(strings.ReplaceAll(t.name, " ", "-"), *themeName)
	})
	if themeIndex < 0 {
		return errors.New("invalid theme: choose default, gruvbox, dracula, or tokyo-night")
	}
	args = flags.Args()
	var start location
	if len(args) > 1 {
		return errors.New(usage)
	}
	if len(args) == 1 {
		alias, bucket, scoped := strings.Cut(args[0], "/")
		if !aliasName.MatchString(alias) || scoped && !bucketName.MatchString(bucket) {
			return errors.New(usage)
		}
		start = location{alias: alias, bucket: bucket}
	}
	binary, err := exec.LookPath("mcli")
	if err != nil || !filepath.IsAbs(binary) {
		return errors.New("install the official mcli binary on an absolute PATH directory")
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
	c := client{binary: binary, workdir: workdir}
	for _, item := range os.Environ() {
		key, _, _ := strings.Cut(item, "=")
		switch strings.ToUpper(key) {
		case "MC_CONFIG_DIR", "MC_DEBUG", "MC_INSECURE", "MC_JSON", "MC_UPDATE", "MINIO_UPDATE":
			continue
		}
		c.env = append(c.env, item)
	}
	if config := os.Getenv("MC_CONFIG_DIR"); config != "" {
		if !filepath.IsAbs(config) {
			config = filepath.Join(downloadDir, config)
		}
		c.env = append(c.env, "MC_CONFIG_DIR="+config)
	}
	c.env = append(c.env, "MC_UPDATE=off", "MINIO_UPDATE=off")
	return runBrowser(context.Background(), c, start, downloadDir, themeIndex)
}
