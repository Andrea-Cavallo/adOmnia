package remotessh

import (
	"cmp"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Listing is one page of a remote folder for the desktop folder picker.
type Listing struct {
	Path       string       `json:"path"` // canonical absolute path
	Parent     string       `json:"parent"`
	Home       string       `json:"home"`
	Entries    []BrowseItem `json:"entries"`
	Total      int          `json:"total"`
	NextOffset int          `json:"nextOffset"` // 0 when this is the last page
}

// BrowseItem is a child of the listed folder.
type BrowseItem struct {
	Name   string `json:"name"`
	Dir    bool   `json:"dir"`
	Hidden bool   `json:"hidden"`
}

const maxBrowsePage = 500

// BrowseDirectory lists path ("" = home) before any session exists. It only reads names; the
// picker shows what the Linux user can already see with ls.
func BrowseDirectory(path string, offset, limit int) (Listing, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return Listing{}, err
	}
	if path == "" || path == "~" {
		path = home
	} else if strings.HasPrefix(path, "~/") {
		path = filepath.Join(home, path[2:])
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(home, path)
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return Listing{}, err
	}
	entries, err := os.ReadDir(real)
	if err != nil {
		return Listing{}, err
	}
	items := make([]BrowseItem, 0, len(entries))
	for _, entry := range entries {
		dir := entry.IsDir()
		if entry.Type()&os.ModeSymlink != 0 {
			info, err := os.Stat(filepath.Join(real, entry.Name()))
			dir = err == nil && info.IsDir()
		}
		items = append(items, BrowseItem{Name: entry.Name(), Dir: dir, Hidden: strings.HasPrefix(entry.Name(), ".")})
	}
	slices.SortFunc(items, func(a, b BrowseItem) int {
		if a.Dir != b.Dir {
			if a.Dir {
				return -1
			}
			return 1
		}
		return cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	if limit <= 0 || limit > maxBrowsePage {
		limit = maxBrowsePage
	}
	offset = min(max(offset, 0), len(items))
	end := min(offset+limit, len(items))
	next := 0
	if end < len(items) {
		next = end
	}
	return Listing{Path: real, Parent: filepath.Dir(real), Home: home, Entries: items[offset:end], Total: len(items), NextOffset: next}, nil
}
