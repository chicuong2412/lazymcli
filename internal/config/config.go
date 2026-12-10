package config

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"

	"go.yaml.in/yaml/v3"
)

type Settings struct {
	Theme   string         `yaml:"theme"`
	Updates UpdateSettings `yaml:"updates"`
}

type UpdateSettings struct {
	Mode        string        `yaml:"mode"`
	CacheMaxAge time.Duration `yaml:"cacheMaxAge"`
}

func (s UpdateSettings) Validate() error {
	if s.Mode != "off" && s.Mode != "notify" && s.Mode != "auto" {
		return errors.New("updates.mode must be off, notify, or auto")
	}
	if s.CacheMaxAge <= 0 {
		return errors.New("updates.cacheMaxAge must be a positive duration")
	}
	return nil
}

func Path() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "lazymcli", "config.yaml"), nil
}

func Load() (Settings, error) {
	settings := Settings{
		Theme:   "default",
		Updates: UpdateSettings{Mode: "notify", CacheMaxAge: time.Hour},
	}
	path, err := Path()
	if err != nil {
		return Settings{}, err
	}
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return settings, nil
	}
	if err != nil {
		return Settings{}, err
	}
	defer f.Close()
	decoder := yaml.NewDecoder(f)
	decoder.KnownFields(true)
	if err := decoder.Decode(&settings); err != nil && !errors.Is(err, io.EOF) {
		return Settings{}, err
	}
	return settings, nil
}

func SaveTheme(name string) error {
	path, err := Path()
	if err != nil {
		return err
	}
	if info, err := os.Lstat(path); err == nil && info.Mode()&os.ModeSymlink != 0 {
		path, err = filepath.EvalSymlinks(path)
		if err != nil {
			return err
		}
	}
	root, err := readConfigMapping(path)
	if err != nil {
		return err
	}
	key := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "theme"}
	value := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: name}
	found := false
	for i := 0; i < len(root.Content); i += 2 {
		if root.Content[i].ShortTag() == "!!str" && root.Content[i].Value == key.Value {
			if found {
				return errors.New("config.yaml contains duplicate theme settings")
			}
			old := root.Content[i+1]
			value.HeadComment, value.LineComment, value.FootComment = old.HeadComment, old.LineComment, old.FootComment
			value.Anchor = old.Anchor
			root.Content[i+1] = value
			found = true
		}
	}
	if !found {
		root.Content = append(root.Content, key, value)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".config-*.yaml")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	encoder := yaml.NewEncoder(f)
	encoder.SetIndent(2)
	writeErr := encoder.Encode(root)
	if writeErr == nil {
		writeErr = encoder.Close()
	}
	closeErr := f.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func readConfigMapping(path string) (*yaml.Node, error) {
	empty := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return empty, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var doc yaml.Node
	decoder := yaml.NewDecoder(f)
	if err := decoder.Decode(&doc); errors.Is(err, io.EOF) {
		return empty, nil
	} else if err != nil {
		return nil, err
	}
	var extra yaml.Node
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if err != nil {
			return nil, err
		}
		return nil, errors.New("config.yaml must contain a single document")
	}
	root := doc.Content[0]
	if root.ShortTag() == "!!null" {
		return empty, nil
	}
	if root.Kind != yaml.MappingNode {
		return nil, errors.New("config.yaml must contain a mapping")
	}
	return root, nil
}
