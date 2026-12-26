package fluidlog

import (
	"context"
	"fmt"
	"image/color"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/fluidui"

	"github.com/Andrea-Cavallo/adOmnia/internal/logindex"
)

// filterDebounce waits for the user to stop typing before scanning again.
const filterDebounce = 250 * time.Millisecond

// allLevels is the Select value that shows every level.
const allLevels = "all"

var levelOptions = []fluidui.SelectOption{
	{Value: allLevels, Label: "All levels"},
	{Value: "fatal", Label: "Fatal"},
	{Value: "error", Label: "Error"},
	{Value: "warn", Label: "Warn"},
	{Value: "info", Label: "Info"},
	{Value: "debug", Label: "Debug"},
	{Value: "trace", Label: "Trace"},
}

// Viewer is one native Log Viewer window over one indexed file.
type Viewer struct {
	name   string
	source Source
	closer func()

	rows   *fluidui.Property[[]Row]
	status *fluidui.Property[string]
	text   *fluidui.Property[string]
	level  *fluidui.Property[string]

	mu      sync.Mutex
	cancel  context.CancelFunc
	pending *time.Timer
	closed  bool
}

// Open indexes path with logindex and returns a viewer ready to show.
func Open(path string) (*Viewer, error) {
	if path == "" {
		return nil, fmt.Errorf("choose a log file to open")
	}
	job, err := logindex.Open(path)
	if err != nil {
		return nil, err
	}
	id := job.ID()
	return newViewer(filepath.Base(path), job, func() { logindex.Close(id) }), nil
}

func newViewer(name string, source Source, closer func()) *Viewer {
	v := &Viewer{
		name:   name,
		source: source,
		closer: closer,
		rows:   fluidui.NewProperty([]Row{}),
		status: fluidui.NewProperty("Indexing…"),
		text:   fluidui.NewProperty(""),
		level:  fluidui.NewProperty(allLevels),
	}
	v.text.Watch(func(string) { v.scheduleReload() })
	v.level.Watch(func(string) { v.reload() })
	return v
}

// Name is the file name, for a tab title.
func (v *Viewer) Name() string { return v.name }

// Title is the window title.
func (v *Viewer) Title() string { return v.name + " · adOmnia Log Viewer" }

// Start runs the first scan. Call it once, after the window exists.
func (v *Viewer) Start() { v.reload() }

// Close stops scanning and releases the index. Safe to call more than once.
func (v *Viewer) Close() {
	v.mu.Lock()
	if v.closed {
		v.mu.Unlock()
		return
	}
	v.closed = true
	v.stopLocked()
	v.mu.Unlock()
	if v.closer != nil {
		v.closer()
	}
}

func (v *Viewer) currentFilter() Filter {
	filter := Filter{Text: v.text.Get()}
	if level := v.level.Get(); level != allLevels {
		filter.Level = level
	}
	return filter
}

func (v *Viewer) scheduleReload() {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.closed {
		return
	}
	if v.pending != nil {
		v.pending.Stop()
	}
	v.pending = time.AfterFunc(filterDebounce, v.reload)
}

// reload cancels the running scan and starts one for the current filter.
func (v *Viewer) reload() {
	v.mu.Lock()
	if v.closed {
		v.mu.Unlock()
		return
	}
	v.stopLocked()
	ctx, cancel := context.WithCancel(context.Background())
	v.cancel = cancel
	v.mu.Unlock()

	filter := v.currentFilter()
	go Load(ctx, v.source, filter, func(p Progress) {
		if ctx.Err() != nil {
			return
		}
		v.rows.Set(p.Rows)
		v.status.Set(statusLine(p))
	})
}

func (v *Viewer) stopLocked() {
	if v.pending != nil {
		v.pending.Stop()
		v.pending = nil
	}
	if v.cancel != nil {
		v.cancel()
		v.cancel = nil
	}
}

func statusLine(p Progress) string {
	if p.Err != nil {
		return "Error: " + p.Err.Error()
	}
	line := fmt.Sprintf("%d shown · %d records", len(p.Rows), p.Records)
	switch {
	case p.Truncated:
		line += fmt.Sprintf(" · first %d matches only, refine the filter", maxRows)
	case p.Indexing:
		line += " · indexing…"
	case !p.Done:
		line += " · scanning…"
	}
	return line
}

// Content builds the window's element tree. It runs on the UI goroutine.
func (v *Viewer) Content() fluidui.Element {
	toolbar := fluidui.FlexRow(
		fluidui.Text(v.name).ID("file-name").Weight(600).Truncate(),
		fluidui.Input().ID("filter-text").Placeholder("Filter text").BindValue(v.text).Grow(1),
		fluidui.Select().ID("filter-level").Options(levelOptions).BindValue(v.level).Width(fluidui.Px(140)),
	).ID("toolbar").Gap(8).Padding(8, 12)

	list := fluidui.List(v.rows, rowElement).Key(func(r Row) string { return r.Key }).ID("records").Grow(1)

	statusBar := fluidui.FlexRow(
		fluidui.Text("").ID("status").BindText(v.status).Muted().FontSize(12),
	).ID("status-bar").Padding(4, 12)

	return fluidui.FlexColumn(toolbar, fluidui.NewSeparator().ID("toolbar-rule"), list, statusBar).ID("log-viewer").Fill()
}

// rowHeight keeps the list dense, like the WebView Log Inspector.
const rowHeight = 24

// Level inks match the Log Inspector's semantic status colours.
var levelInks = map[string]color.NRGBA{
	"fatal": {R: 0xf8, G: 0x71, B: 0x71, A: 0xff},
	"error": {R: 0xf8, G: 0x71, B: 0x71, A: 0xff},
	"warn":  {R: 0xfb, G: 0xbf, B: 0x24, A: 0xff},
	"info":  {R: 0x60, G: 0xa5, B: 0xfa, A: 0xff},
}

func rowElement(r Row) fluidui.Element {
	level := fluidui.Text(levelLabel(r.Level)).ID("level").FontSize(12).Weight(600).Width(fluidui.Px(56))
	if ink, ok := levelInks[r.Level]; ok {
		level = level.Color(ink)
	}
	return fluidui.FlexRow(
		fluidui.Text(r.Time).ID("time").Muted().FontSize(12).Width(fluidui.Px(170)),
		level,
		fluidui.Text(firstLine(r.Text)).ID("text").FontSize(12).Truncate().Grow(1),
	).Gap(8).Padding(0, 12).Height(fluidui.Px(rowHeight))
}

func levelLabel(level string) string {
	if level == "" || level == "unknown" {
		return "·"
	}
	return level
}

// firstLine keeps a row one line high; a stack trace stays in the record.
func firstLine(text string) string {
	if head, _, found := strings.Cut(text, "\n"); found {
		return head + " …"
	}
	return text
}
