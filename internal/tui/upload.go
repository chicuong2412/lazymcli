package tui

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"lazymcli/internal/mcli"
)

type uploadPicker struct {
	local              folderListing
	selected, offset   int
	files              []string
	pickingDestination bool
	destination        mcli.Location
	remote             []mcli.Entry
	remoteRow          int
	remoteOffset       int
	uploadedAny        bool
	confirming         bool
}

func (m *browser) pickUpload() tea.Cmd {
	m.upload = &uploadPicker{
		local:       folderListing{dir: m.downloadDir},
		destination: m.loc,
	}
	return m.loadFolder(m.downloadDir)
}

func (m *browser) uploadKey(key string) tea.Cmd {
	p := m.upload
	if p.pickingDestination {
		return m.uploadDestinationKey(key)
	}
	switch key {
	case "esc":
		m.upload, m.status = nil, ""
		if p.uploadedAny {
			return m.reload()
		}
	case "backspace", "left", "h":
		if parent := filepath.Dir(p.local.dir); parent != p.local.dir {
			return m.loadFolder(parent)
		}
	case "enter", "right", "l", "space":
		if len(p.local.entries) == 0 {
			return nil
		}
		e := p.local.entries[p.selected]
		if e.Folder {
			if key != "space" {
				return m.loadFolder(e.Target)
			}
			return nil
		}
		m.status = ""
		if i := slices.Index(p.files, e.Target); i >= 0 {
			p.files = slices.Delete(p.files, i, i+1)
		} else if !mcli.LocalName(e.Name) {
			m.status = "This filename cannot be uploaded"
		} else if slices.ContainsFunc(p.files, func(file string) bool { return filepath.Base(file) == e.Name }) {
			m.status = "Another selected file already has this name"
		} else {
			p.files = append(p.files, e.Target)
		}
	case "p":
		m.prompt, m.input = "folder", ""
	case "n":
		if len(p.files) == 0 {
			m.status = "Select at least one file with Space or Enter"
			return nil
		}
		return m.loadUploadDestination(p.destination)
	}
	return nil
}

func (m *browser) loadUploadDestination(loc mcli.Location) tea.Cmd {
	p := m.upload
	p.pickingDestination, p.destination = true, loc
	p.remote, p.remoteRow, p.remoteOffset = nil, 0, 0
	if loc.Alias != "" {
		p.remote = []mcli.Entry{{Name: "../", Folder: true}}
	}
	c := m.client
	return m.run("Reading upload destinations…", func(ctx context.Context) result {
		if loc.Alias == "" {
			entries, err := c.Aliases(ctx)
			return result{uploadDestinations: entries, err: err}
		}
		entries, err := c.List(ctx, loc, "")
		return result{uploadDestinations: slices.DeleteFunc(entries, func(e mcli.Entry) bool {
			return !e.Folder
		}), err: err}
	})
}

func (m *browser) uploadDestinationKey(key string) tea.Cmd {
	p, loc := m.upload, m.upload.destination
	if p.confirming {
		switch key {
		case "esc":
			p.confirming, m.status = false, ""
		case "enter":
			p.confirming = false
			return m.sendUpload()
		}
		return nil
	}
	switch key {
	case "esc":
		p.pickingDestination, m.status = false, ""
	case "backspace", "left", "h":
		if parent := loc.Parent(); parent != loc {
			return m.loadUploadDestination(parent)
		}
	case "enter", "right", "l":
		if len(p.remote) == 0 {
			return nil
		}
		e := p.remote[p.remoteRow]
		switch {
		case loc.Alias == "":
			loc.Alias = e.Name
		case e.Target == "":
			loc = loc.Parent()
		case loc.Bucket == "":
			loc.Bucket = strings.TrimSuffix(e.Name, "/")
		default:
			loc.Prefix += strings.TrimSuffix(e.Name, "/") + "/"
		}
		return m.loadUploadDestination(loc)
	case "r":
		return m.loadUploadDestination(loc)
	case "s":
		if loc.Bucket != "" {
			p.confirming, m.status = true, "May replace existing objects with the same names"
		}
	}
	return nil
}

func (m *browser) sendUpload() tea.Cmd {
	c, loc, files := m.client, m.upload.destination, m.upload.files
	return m.run(fmt.Sprintf("Uploading %d file(s)…", len(files)), func(ctx context.Context) result {
		r := result{uploaded: make([]string, 0, len(files))}
		failed, firstError := 0, ""
		for _, file := range files {
			if ctx.Err() != nil {
				break
			}
			if err := c.Upload(ctx, file, loc); err != nil {
				if ctx.Err() != nil {
					break
				}
				failed++
				if firstError == "" {
					firstError = printable(filepath.Base(file)) + ": " + err.Error()
				}
				continue
			}
			r.uploaded = append(r.uploaded, file)
		}
		switch {
		case ctx.Err() != nil:
			r.status = fmt.Sprintf("Cancelled · %d/%d uploaded", len(r.uploaded), len(files))
		case failed > 0:
			r.status = fmt.Sprintf("%d uploaded, %d failed · %s", len(r.uploaded), failed, firstError)
		default:
			r.status = fmt.Sprintf("Uploaded %d file(s)", len(r.uploaded))
		}
		return r
	})
}
