package database

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/unicode"
)

// Shared plumbing of Database Studio §5 (import/export) and §6 (sync): long jobs
// stream NDJSON frames ({"progress":…}, then {"done":…} or {"error":…}) so the UI
// shows progress and can cancel by aborting the request (r.Context()).

// jobStream writes the NDJSON frames of a long job.
type jobStream struct {
	w    http.ResponseWriter
	last time.Time
}

func newJobStream(w http.ResponseWriter) *jobStream {
	w.Header().Set("Content-Type", "application/x-ndjson")
	return &jobStream{w: w}
}

func (s *jobStream) send(v any) {
	data, err := jsonutil.Marshal(v)
	if err != nil {
		data = []byte(`{"error":"cannot encode the job state"}`)
	}
	if _, err := s.w.Write(append(data, '\n')); err != nil {
		return // the client went away; the job notices through its context
	}
	if f, ok := s.w.(http.Flusher); ok {
		f.Flush()
	}
}

// progress sends at most ~6 frames a second; force sends anyway (phase changes).
func (s *jobStream) progress(v any, force bool) {
	if !force && time.Since(s.last) < 150*time.Millisecond {
		return
	}
	s.last = time.Now()
	s.send(map[string]any{"progress": v})
}

func (s *jobStream) done(v any) { s.send(map[string]any{"done": v}) }

func (s *jobStream) fail(err error) {
	msg := safeDatabaseError(err)
	if errors.Is(err, context.Canceled) {
		msg = "cancelled"
	}
	s.send(map[string]any{"error": msg})
}

// openSQL prepares a saved or ad-hoc connection and returns its database/sql pool.
// Unlike withTable it applies no query timeout: imports, exports and syncs run
// until done or cancelled.
func openSQL(ctx context.Context, req *dbQueryRequest) (*sql.DB, string, func(), int, error) {
	cleanup, status, err := prepareConnection(ctx, req)
	if err != nil {
		return nil, "", nil, status, err
	}
	db, driver, closeDB, err := sqlDB(*req)
	if err != nil {
		cleanup()
		return nil, "", nil, http.StatusBadRequest, errors.New(safeDatabaseError(err))
	}
	if !editableDrivers[driver] {
		closeDB()
		cleanup()
		return nil, "", nil, http.StatusBadRequest, errors.New("import, export and sync are available for PostgreSQL, MySQL, SQLite, SQL Server and Oracle; use the console export for " + driver)
	}
	return db, driver, func() { closeDB(); cleanup() }, 0, nil
}

// writePolicy is the backend rule every writing job shares with the console.
func writePolicy(req dbQueryRequest) (int, error) {
	if req.Connection.ReadOnly {
		return http.StatusForbidden, errReadOnly
	}
	if req.Connection.safeMode() && !req.Confirm {
		return http.StatusConflict, errSafeModeEdit
	}
	return 0, nil
}

// textOptions are the CSV/text settings shared by import and export.
type textOptions struct {
	// Delimiter is one character; "\t" or "tab" for tab. Default ",".
	Delimiter string `json:"delimiter,omitempty"`
	NoHeader  bool   `json:"noHeader,omitempty"`
	// Encoding: utf-8 (default), utf-8-bom, utf-16le, windows-1252, iso-8859-1.
	Encoding string `json:"encoding,omitempty"`
	// DateFormat: iso (default), datetime, date, eu, us, unix.
	DateFormat string `json:"dateFormat,omitempty"`
	// NullText is written for NULL in CSV (default empty).
	NullText string `json:"nullText,omitempty"`
}

func (o textOptions) delimiter() (rune, error) {
	switch d := o.Delimiter; d {
	case "":
		return ',', nil
	case "\\t", "\t", "tab":
		return '\t', nil
	default:
		r := []rune(d)
		if len(r) != 1 || r[0] == '"' || r[0] == '\n' || r[0] == '\r' {
			return 0, errors.New("the delimiter must be one character other than quote or newline")
		}
		return r[0], nil
	}
}

// textEncoding maps the encoding name to a codec; nil is plain UTF-8.
func textEncoding(name string) (encoding.Encoding, error) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "", "utf-8", "utf8":
		return nil, nil
	case "utf-8-bom":
		return unicode.UTF8BOM, nil
	case "utf-16le", "utf-16":
		return unicode.UTF16(unicode.LittleEndian, unicode.UseBOM), nil
	case "windows-1252", "cp1252":
		return charmap.Windows1252, nil
	case "iso-8859-1", "latin1":
		return charmap.ISO8859_1, nil
	}
	return nil, errors.New("unknown encoding " + name)
}

// dateLayouts are the date/time presets offered by the dialogs.
var dateLayouts = map[string]string{
	"":         time.RFC3339Nano,
	"iso":      time.RFC3339Nano,
	"datetime": "2006-01-02 15:04:05",
	"date":     "2006-01-02",
	"eu":       "02/01/2006 15:04:05",
	"us":       "01/02/2006 15:04:05",
}

func formatTime(t time.Time, preset string) any {
	if preset == "unix" {
		return t.Unix()
	}
	layout, ok := dateLayouts[preset]
	if !ok {
		layout = time.RFC3339Nano
	}
	return t.Format(layout)
}

// parseTime reads a date in the chosen preset, then in the common layouts.
func parseTime(s, preset string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	layouts := []string{dateLayouts[preset], time.RFC3339Nano, "2006-01-02 15:04:05.999999999", "2006-01-02T15:04:05", "2006-01-02", "02/01/2006 15:04:05", "02/01/2006"}
	for _, l := range layouts {
		if l == "" {
			continue
		}
		if t, err := time.Parse(l, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// targetFile validates an output path chosen in the save dialog.
func targetFile(path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" || !filepath.IsAbs(path) {
		return "", errors.New("choose where to save the file")
	}
	path = filepath.Clean(path)
	if info, err := os.Stat(filepath.Dir(path)); err != nil || !info.IsDir() {
		return "", errors.New("the destination folder does not exist")
	}
	return path, nil
}

// sourceFile validates an input file chosen in the open dialog.
func sourceFile(path string) (string, int64, error) {
	path = strings.TrimSpace(path)
	if path == "" || !filepath.IsAbs(path) {
		return "", 0, errors.New("choose the file to import")
	}
	path = filepath.Clean(path)
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return "", 0, errors.New("file not found: " + filepath.Base(path))
	}
	return path, info.Size(), nil
}

// atomicFile writes to path.partial and renames on success, so a cancelled or
// failed export never leaves a truncated file behind the chosen name.
type atomicFile struct {
	*os.File
	path string
}

func createAtomic(path string) (*atomicFile, error) {
	f, err := os.Create(path + ".partial") // #nosec G304 -- path chosen by the user in the save dialog
	if err != nil {
		return nil, err
	}
	return &atomicFile{File: f, path: path}, nil
}

func (f *atomicFile) commit() error {
	if err := f.Close(); err != nil {
		_ = os.Remove(f.Name())
		return err
	}
	return os.Rename(f.Name(), f.path)
}

func (f *atomicFile) discard() {
	_ = f.Close()
	_ = os.Remove(f.Name())
}

// countingWriter tracks the bytes written for the progress frames.
type countingWriter struct {
	w io.Writer
	n int64
}

func (c *countingWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err
}
