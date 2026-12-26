package nativeshell

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/fluidui"
)

type fakeHost struct {
	mu      sync.Mutex
	opened  []string
	classic int
	logPath string
	pickErr error
	openErr error
}

func (h *fakeHost) OpenWebModule(id, _ string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.opened = append(h.opened, id)
	return h.openErr
}

func (h *fakeHost) OpenClassic() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.classic++
	return nil
}

func (h *fakeHost) PickLogFile() (string, error) { return h.logPath, h.pickErr }

func (h *fakeHost) snapshot() ([]string, int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]string(nil), h.opened...), h.classic
}

func newShell(t *testing.T, host Host) *Shell {
	t.Helper()
	s, err := New(host)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(s.Close)
	if err := s.ui.Layout(fluidui.Rect{W: 1280, H: 800}); err != nil {
		t.Fatalf("Layout: %v", err)
	}
	return s
}

// eventually flushes the UI queue until cond holds, as the render loop would.
func eventually(t *testing.T, s *Shell, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		s.ui.Flush()
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s (status %q)", what, s.status.Get())
}

func TestNew_LaysOutSidebarWorkspaceAndStatus(t *testing.T) {
	s := newShell(t, &fakeHost{})
	for _, id := range []string{"sidebar", "brand", "sidebar-tree", workspaceHostID, statusID, "open-classic"} {
		if _, ok := s.ui.Bounds(id); !ok {
			t.Errorf("%s not laid out", id)
		}
	}
	if !strings.Contains(s.status.Get(), "native") {
		t.Errorf("status = %q", s.status.Get())
	}
}

func TestOpenByID_IgnoresCategoriesAndOpensModules(t *testing.T) {
	host := &fakeHost{}
	s := newShell(t, host)
	s.openByID(categoryPrefix + "0")
	s.openByID("broker")
	eventually(t, s, "broker opened", func() bool {
		opened, _ := host.snapshot()
		return len(opened) == 1 && opened[0] == "broker"
	})
	if moduleTooltip(NativeLogViewer) == moduleTooltip("broker") || moduleTooltip("nope") != "" {
		t.Error("tooltips do not tell native and web modules apart")
	}
}

func TestNew_RequiresHost(t *testing.T) {
	if _, err := New(nil); err == nil {
		t.Fatal("nil host accepted")
	}
}

func TestOpen_WebAndClassicModulesGoToTheHost(t *testing.T) {
	host := &fakeHost{}
	s := newShell(t, host)
	s.Open(Module{ID: "database", Label: "Database Studio", Kind: KindWeb})
	s.Open(Module{ID: "settings", Label: "Settings", Kind: KindClassic})
	eventually(t, s, "host calls", func() bool {
		opened, classic := host.snapshot()
		return len(opened) == 1 && opened[0] == "database" && classic == 1
	})
}

func TestOpen_ReportsHostErrors(t *testing.T) {
	s := newShell(t, &fakeHost{openErr: errors.New("no window")})
	s.Open(Module{ID: "grpc", Label: "gRPC", Kind: KindWeb})
	eventually(t, s, "error status", func() bool { return strings.Contains(s.status.Get(), "no window") })
}

func TestOpen_NativeLogViewerDocksATabAndReleasesIt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.log")
	if err := os.WriteFile(path, []byte("2026-12-26T10:00:00Z INFO up\n2026-12-26T10:00:01Z ERROR down\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := newShell(t, &fakeHost{logPath: path})
	s.Open(Module{ID: NativeLogViewer, Kind: KindNative})
	eventually(t, s, "log tab", func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		return len(s.viewers) == 1
	})
	s.onDockEvent(fluidui.DockEvent{Kind: fluidui.DockHiddenEvent, PanelIDs: []string{"log-1"}})
	s.mu.Lock()
	left := len(s.viewers)
	s.mu.Unlock()
	if left != 0 {
		t.Fatalf("viewer not released on close: %d left", left)
	}
}

func TestOpen_CancelledPickLeavesNoTab(t *testing.T) {
	s := newShell(t, &fakeHost{})
	s.Open(Module{ID: NativeLogViewer, Kind: KindNative})
	eventually(t, s, "ready status", func() bool { return strings.HasPrefix(s.status.Get(), "Native shell") })
	if len(s.viewers) != 0 {
		t.Fatal("a tab opened without a file")
	}
}

// The sidebar must not drift from the frontend rail: every web module id is a
// rail item the React app knows how to show in its own window.
func TestCatalog_MatchesFrontendRail(t *testing.T) {
	source, err := os.ReadFile(filepath.Join("..", "..", "frontend", "src", "lib", "navigation.ts"))
	if err != nil {
		t.Skipf("frontend sources not available: %v", err)
	}
	block := regexp.MustCompile(`(?s)RAIL_ITEMS = \[(.*?)\] as const`).FindSubmatch(source)
	if block == nil {
		t.Fatal("RAIL_ITEMS not found in navigation.ts")
	}
	rail := map[string]bool{}
	for _, m := range regexp.MustCompile(`'([a-z]+)'`).FindAllSubmatch(block[1], -1) {
		rail[string(m[1])] = true
	}
	seen := map[string]bool{}
	for _, category := range Catalog {
		for _, module := range category.Modules {
			if seen[module.ID] {
				t.Errorf("duplicate module %s", module.ID)
			}
			seen[module.ID] = true
			if module.Kind != KindNative && !rail[module.ID] {
				t.Errorf("%s is not a frontend rail item", module.ID)
			}
		}
	}
}

func TestTheme_UsesAdOmniaTokens(t *testing.T) {
	graphiteTheme := Theme(DefaultThemeID)
	if want, _ := parseHex("#191919"); graphiteTheme.Background != want || !graphiteTheme.Dark {
		t.Errorf("graphite background = %v dark=%v", graphiteTheme.Background, graphiteTheme.Dark)
	}
	if want, _ := parseHex("#1C202A"); Theme("builtin-anthracite").Background != want {
		t.Error("anthracite background not applied")
	}
	if light := Theme("builtin-light"); light.Dark {
		t.Error("light theme is dark")
	}
	if Theme("nope").Background != graphiteTheme.Background {
		t.Error("unknown theme does not fall back to graphite")
	}
	if _, ok := parseHex("oklch(70% 0.1 20)"); ok {
		t.Error("oklch parsed as hex")
	}
}
