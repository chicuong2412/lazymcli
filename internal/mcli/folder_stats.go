package mcli

import (
	"context"
	"strings"
	"time"
)

type FolderTotals struct {
	Bytes, Files, Folders int64
}

type FolderStats struct {
	Total    FolderTotals
	Children map[string]FolderTotals
}

func (c Client) FolderStats(ctx context.Context, loc Location) (*FolderStats, error) {
	stats := &FolderStats{Children: make(map[string]FolderTotals)}
	seen := make(map[string]bool)
	// One flat listing supplies totals for the current prefix and each direct
	// child folder. Deduplicate implied folders and explicit folder markers.
	err := scanJSON(ctx, c, 2*time.Minute, 0, func(record listRecord) error {
		if record.Status != "success" {
			return commandError("ls")
		}
		key := record.Key
		if !remoteKey(key) || key == "/" {
			return nil
		}
		folder := record.Type == "folder" || strings.HasSuffix(key, "/")
		if folder && !strings.HasSuffix(key, "/") {
			key += "/"
		}
		var first string
		var child FolderTotals
		for i := 0; i < len(key); i++ {
			if key[i] != '/' {
				continue
			}
			prefix := key[:i+1]
			if first == "" {
				first = prefix
				child = stats.Children[first]
			}
			if !seen[prefix] {
				seen[prefix] = true
				stats.Total.Folders++
				if prefix != first {
					child.Folders++
				}
			}
		}
		if !folder {
			stats.Total.Files++
			stats.Total.Bytes += record.Size
			child.Files++
			child.Bytes += record.Size
		}
		if first != "" {
			stats.Children[first] = child
		}
		return nil
	}, "ls", "--recursive", "--", loc.Target())
	if err != nil {
		return nil, err
	}
	return stats, nil
}
