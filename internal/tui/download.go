package tui

import (
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"

	tea "charm.land/bubbletea/v2"

	"lazymcli/internal/mcli"
)

type folderListing struct {
	dir     string
	entries []mcli.Entry
}

type folderPicker struct {
	folderListing
	selected, offset int
	files            []mcli.Entry
}

func (m *browser) pickFolder() tea.Cmd {
	files := make([]mcli.Entry, 0, len(m.marked))
	for _, e := range m.entries {
		if !e.Folder && m.marked[e.Target] {
			files = append(files, e)
		}
	}
	if len(files) == 0 {
		entries, _, _ := m.visibleEntries()
		if len(entries) == 0 || entries[m.selected].Folder {
			return nil
		}
		files = append(files, entries[m.selected])
	}
	m.picker = &folderPicker{folderListing: folderListing{dir: m.downloadDir}, files: files}
	return m.loadFolder(m.downloadDir)
}

func (m *browser) loadFolder(dir string) tea.Cmd {
	includeFiles := m.upload != nil
	return m.run("Reading local directory…", func(ctx context.Context) result {
		contents, err := os.ReadDir(dir)
		if err != nil {
			return result{err: fmt.Errorf("could not open folder: %s", printable(dir))}
		}
		listing := &folderListing{dir: dir}
		if parent := filepath.Dir(dir); parent != dir {
			listing.entries = append(listing.entries, mcli.Entry{Name: "../", Target: parent, Folder: true})
		}
		for _, item := range contents {
			if ctx.Err() != nil {
				return result{err: ctx.Err()}
			}
			target := filepath.Join(dir, item.Name())
			isDir, isFile := item.IsDir(), item.Type().IsRegular()
			if item.Type()&os.ModeSymlink != 0 {
				info, err := os.Stat(target)
				isDir = err == nil && info.IsDir()
				isFile = err == nil && info.Mode().IsRegular()
			}
			if isDir {
				listing.entries = append(listing.entries, mcli.Entry{Name: item.Name() + "/", Target: target, Folder: true})
			} else if includeFiles && isFile {
				listing.entries = append(listing.entries, mcli.Entry{Name: item.Name(), Target: target})
			}
		}
		return result{folder: listing}
	})
}

func (m *browser) folderKey(key string) tea.Cmd {
	p := m.picker
	switch key {
	case "esc":
		m.picker, m.status = nil, ""
	case "backspace", "left", "h":
		if parent := filepath.Dir(p.dir); parent != p.dir {
			return m.loadFolder(parent)
		}
	case "enter", "right", "l":
		if len(p.entries) != 0 {
			return m.loadFolder(p.entries[p.selected].Target)
		}
	case "s":
		return m.savePicked(p.dir, "")
	case "p":
		m.prompt, m.input = "folder", ""
	case "n":
		if len(p.files) == 1 {
			m.prompt, m.input = "download", ""
			name := path.Base(p.files[0].Name)
			if mcli.LocalName(name) && printable(name) == name {
				m.input = name
			}
		}
	}
	return nil
}

func (m *browser) savePicked(dir, rename string) tea.Cmd {
	p := m.picker
	m.picker = nil
	c := m.client
	return m.run(fmt.Sprintf("Downloading %d file(s)…", len(p.files)), func(ctx context.Context) result {
		var r result
		failed, firstError, lastName := 0, "", ""
		for _, e := range p.files {
			if ctx.Err() != nil {
				break
			}
			name := path.Base(e.Name)
			if rename != "" {
				name = rename
			}
			if err := c.Download(ctx, e.Target, dir, name); err != nil {
				if ctx.Err() != nil {
					break
				}
				failed++
				if firstError == "" {
					firstError = err.Error() + " (" + printable(name) + ")"
				}
				continue
			}
			r.saved = append(r.saved, e.Target)
			lastName = name
		}
		switch {
		case ctx.Err() != nil:
			r.status = fmt.Sprintf("Cancelled · %d/%d saved", len(r.saved), len(p.files))
		case failed > 0:
			r.status = fmt.Sprintf("%d saved, %d failed · %s", len(r.saved), failed, firstError)
		case len(p.files) == 1:
			r.status = "Saved " + printable(filepath.Join(dir, lastName))
		default:
			r.status = fmt.Sprintf("Saved %d files to %s", len(r.saved), printable(dir))
		}
		return r
	})
}
