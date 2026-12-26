package dropfiles

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// maxExportBytes bounds what a drag to the desktop may write.
const maxExportBytes = 200 * 1024 * 1024

// WriteToDesktop saves content as name on the user's Desktop (a collection dragged out of the app) and
// returns the path. An existing file is never overwritten: "name (2).json", "name (3).json"…
func WriteToDesktop(name, content string) (string, error) {
	dir, err := desktopDir()
	if err != nil {
		return "", err
	}
	return writeUnique(dir, name, content)
}

func writeUnique(dir, name, content string) (string, error) {
	if len(content) > maxExportBytes {
		return "", errors.New("export too large for a desktop drop")
	}
	base := filepath.Base(strings.TrimSpace(name))
	if base == "" || base == "." || base == string(filepath.Separator) || strings.ContainsAny(base, `<>:"/\|?*`) {
		return "", fmt.Errorf("invalid file name %q", name)
	}
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	if strings.HasSuffix(stem, ".adomnia") || strings.HasSuffix(stem, ".postman") {
		// keep double extensions together: "orders.adomnia.json" → "orders (2).adomnia.json"
		inner := filepath.Ext(stem)
		stem, ext = strings.TrimSuffix(stem, inner), inner+ext
	}
	for attempt := 1; attempt < 1000; attempt++ {
		candidate := base
		if attempt > 1 {
			candidate = fmt.Sprintf("%s (%d)%s", stem, attempt, ext)
		}
		path := filepath.Join(dir, candidate)
		file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) // #nosec G304 G302 -- a new file on the user's Desktop, by their drag
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		if _, err := file.WriteString(content); err != nil {
			_ = file.Close()
			return "", err
		}
		return path, file.Close()
	}
	return "", errors.New("too many files with the same name on the Desktop")
}
