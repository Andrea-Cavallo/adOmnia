package nativeshell

import (
	"errors"
	"fmt"
	"strconv"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/fluidui"
	"github.com/wailsapp/wails/v3/pkg/fluidui/lucide"

	"github.com/Andrea-Cavallo/adOmnia/internal/fluidlog"
)

// Host is what the shell needs from the desktop. Every call may block (a
// dialog, a window to create), so the shell makes them off the UI goroutine.
type Host interface {
	// OpenWebModule shows a not-yet-ported module in its own web window.
	OpenWebModule(id, title string) error
	// OpenClassic shows the classic web main window.
	OpenClassic() error
	// PickLogFile asks for a log file; "" means the user cancelled.
	PickLogFile() (string, error)
}

const (
	sidebarWidth     = 236
	sidebarRowHeight = 30
	categoryPrefix   = "category-"
	statusBarHeight  = 28
	homePanelID      = "home"
	mainGroupID      = "main"
	workspaceID      = "shell-workspace"
	workspaceHostID  = "shell-workspace-host"
	statusID         = "shell-status"
)

// Shell is the native main window's content.
type Shell struct {
	host      Host
	ui        *fluidui.UI
	workspace *fluidui.Workspace
	status    *fluidui.Property[string]

	mu      sync.Mutex
	viewers map[string]*fluidlog.Viewer
	nextTab int
}

// New builds the shell UI. It runs on the goroutine that owns the UI: the
// window's render thread, or a test.
func New(host Host) (*Shell, error) {
	if host == nil {
		return nil, errors.New("the native shell needs a desktop host")
	}
	s := &Shell{
		host:    host,
		ui:      fluidui.NewUI(),
		status:  fluidui.NewProperty(readyStatus()),
		viewers: map[string]*fluidlog.Viewer{},
	}
	s.ui.SetSkin(Skin())
	if err := s.build(); err != nil {
		return nil, err
	}
	return s, nil
}

// UI is the retained FluidUI tree the window draws.
func (s *Shell) UI() *fluidui.UI { return s.ui }

// Close releases what the native tabs hold (log indexes). Safe to call twice.
func (s *Shell) Close() {
	s.mu.Lock()
	viewers := s.viewers
	s.viewers = map[string]*fluidlog.Viewer{}
	s.mu.Unlock()
	for _, viewer := range viewers {
		viewer.Close()
	}
}

func readyStatus() string {
	native, webModules := counts()
	return fmt.Sprintf("Native shell (beta) · %d native · %d still web, each opens in its own window", native, webModules)
}

func (s *Shell) build() error {
	root := fluidui.NewFlex(fluidui.FlexStyle{Direction: fluidui.Row, Width: fluidui.Percent(100), Height: fluidui.Percent(100)},
		s.sidebar(),
		fluidui.NewFlex(fluidui.FlexStyle{Direction: fluidui.Column, Grow: 1, MinWidth: fluidui.Px(0)},
			fluidui.NewFlex(fluidui.FlexStyle{Grow: 1, MinHeight: fluidui.Px(0), Padding: fluidui.AllEdges(6)}).ID(workspaceHostID),
			s.statusBar(),
		).ID("shell-main"),
	).ID("shell-root")
	if err := s.ui.AddTree(root); err != nil {
		return err
	}
	workspace, err := fluidui.NewWorkspace(
		[]fluidui.DockPanel{{ID: homePanelID, Title: "Home", Icon: lucide.House, Content: s.home(), Unclosable: true}},
		fluidui.TabGroup(mainGroupID, homePanelID, homePanelID),
	)
	if err != nil {
		return err
	}
	workspace.TabClose = true
	if err := workspace.Mount(s.ui, fluidui.WorkspaceProps{
		ID: workspaceID, Parent: workspaceHostID,
		Flex: fluidui.FlexStyle{Grow: 1, MinWidth: fluidui.Px(0), MinHeight: fluidui.Px(0)},
	}); err != nil {
		return err
	}
	workspace.OnEvent = s.onDockEvent
	s.workspace = workspace
	return nil
}

func (s *Shell) sidebar() fluidui.Element {
	nodes, expanded := sidebarTree()
	return fluidui.FlexColumn(
		fluidui.FlexRow(
			fluidui.NewIcon(lucide.Layers, fluidui.IconOptions{}).ID("brand-icon"),
			fluidui.Text("adOmnia").ID("brand").FontSize(17).Weight(700),
		).ID("brand-row").Gap(8).Padding(14, 14, 10, 14),
		fluidui.NewTreeView(fluidui.TreeViewOptions{
			Nodes: nodes, Expanded: expanded, RowHeight: sidebarRowHeight,
			OnSelect: s.openByID, OnActivate: s.openByID, RowTooltip: moduleTooltip,
		}).ID("sidebar-tree").Grow(1),
		fluidui.FlexRow(
			fluidui.Button("Classic adOmnia").ID("open-classic").Icon(lucide.AppWindow.Name()).Variant(fluidui.Outline).OnClick(s.openClassic).Grow(1),
		).ID("sidebar-footer").Padding(8, 10, 12, 10),
	).ID("sidebar").WithFlex(fluidui.FlexStyle{Direction: fluidui.Column, Width: fluidui.Px(sidebarWidth), NoShrink: true, Height: fluidui.Percent(100)})
}

// sidebarTree lays the catalogue out as expanded categories. The badge says
// where a module runs: a chip for native modules, an outward arrow for those
// that still open a web window.
func sidebarTree() ([]fluidui.TreeNode, []string) {
	var nodes []fluidui.TreeNode
	var expanded []string
	for ci, category := range Catalog {
		categoryID := categoryPrefix + strconv.Itoa(ci)
		expanded = append(expanded, categoryID)
		nodes = append(nodes, fluidui.TreeNode{ID: categoryID, Text: category.Title, Icon: category.Icon, Branch: true})
		for _, module := range category.Modules {
			badge := lucide.ExternalLink
			if module.Kind == KindNative {
				badge = lucide.Cpu
			}
			nodes = append(nodes, fluidui.TreeNode{ID: module.ID, Parent: categoryID, Text: module.Label, Badges: []lucide.Icon{badge}})
		}
	}
	return nodes, expanded
}

func moduleTooltip(id string) string {
	module, ok := findModule(id)
	if !ok {
		return ""
	}
	switch module.Kind {
	case KindNative:
		return "Native module: opens as a tab here"
	case KindClassic:
		return "Opens in the classic adOmnia window"
	default:
		return "Not ported yet: opens in its own web window"
	}
}

// openByID opens the sidebar row the user picked; category rows do nothing.
func (s *Shell) openByID(id string) {
	if module, ok := findModule(id); ok {
		s.Open(module)
	}
}

func (s *Shell) statusBar() fluidui.Element {
	return fluidui.NewFlex(fluidui.FlexStyle{Height: fluidui.Px(statusBarHeight), NoShrink: true, AlignItems: fluidui.AlignCenter, Padding: fluidui.Edges{Left: 14, Right: 14}},
		fluidui.Text("").ID(statusID).BindText(s.status).FontSize(12).Muted().Truncate(),
	).ID("shell-status-bar")
}

func (s *Shell) home() fluidui.Element {
	return fluidui.NewFlex(fluidui.FlexStyle{Direction: fluidui.Column, Width: fluidui.Percent(100), Height: fluidui.Percent(100), Gap: 12, Padding: fluidui.AllEdges(28)},
		fluidui.Text("adOmnia").ID("home-title").FontSize(28).Weight(700),
		fluidui.Text("Native shell, drawn on the GPU without a WebView.").ID("home-subtitle").Muted(),
		fluidui.NewSeparator().ID("home-rule").Margin(6, 0),
		fluidui.Text("Native modules open here as tabs: drag a tab to split, dock or float it.").ID("home-native").FontSize(13),
		fluidui.Text("Modules not ported yet open in their own web window, with all their features.").ID("home-web").FontSize(13),
		fluidui.FlexRow(
			fluidui.Button("Open a log file").ID("home-open-log").Icon(lucide.ScrollText.Name()).OnClick(func() { s.Open(Module{ID: NativeLogViewer, Label: "Log Viewer", Kind: KindNative}) }),
			fluidui.Button("Classic adOmnia").ID("home-open-classic").Icon(lucide.AppWindow.Name()).Variant(fluidui.Outline).OnClick(s.openClassic),
		).ID("home-actions").Gap(8).Margin(8, 0, 0, 0),
	).ID("home-body")
}

// Open runs a sidebar module. It returns at once: dialogs and windows open
// off the UI goroutine, and the status bar reports the outcome.
func (s *Shell) Open(module Module) {
	switch module.Kind {
	case KindNative:
		s.openNative(module)
	case KindClassic:
		s.openClassic()
	default:
		s.background("Opening "+module.Label+"…", func() error { return s.host.OpenWebModule(module.ID, module.Label) }, module.Label+" opened in its own window")
	}
}

func (s *Shell) openClassic() {
	s.background("Opening the classic window…", s.host.OpenClassic, "Classic adOmnia window shown")
}

func (s *Shell) openNative(module Module) {
	if module.ID != NativeLogViewer {
		s.status.Set("Unknown native module: " + module.ID)
		return
	}
	s.status.Set("Choose a log file…")
	go func() {
		path, err := s.host.PickLogFile()
		if err != nil || path == "" {
			s.status.Set(cancelled(err))
			return
		}
		viewer, err := fluidlog.Open(path)
		if err != nil {
			s.status.Set("Cannot open the log: " + err.Error())
			return
		}
		if !s.ui.Post(func() { s.addLogTab(viewer) }) {
			viewer.Close()
		}
	}()
}

// addLogTab docks a Log Viewer tab. It runs on the UI goroutine.
func (s *Shell) addLogTab(viewer *fluidlog.Viewer) {
	s.mu.Lock()
	s.nextTab++
	id := "log-" + strconv.Itoa(s.nextTab)
	s.viewers[id] = viewer
	s.mu.Unlock()
	err := s.workspace.AddPanel(fluidui.DockPanel{ID: id, Title: viewer.Name(), Icon: lucide.ScrollText, Content: viewer.Content()},
		fluidui.DockTarget{Node: mainGroupID, Edge: fluidui.DockCenter})
	if err != nil {
		s.releaseViewer(id)
		s.status.Set("Cannot open the tab: " + err.Error())
		return
	}
	viewer.Start()
	s.status.Set(viewer.Name() + " opened in the native Log Viewer")
}

// onDockEvent releases a tab's resources when the user closes it.
func (s *Shell) onDockEvent(event fluidui.DockEvent) {
	if event.Kind != fluidui.DockHiddenEvent {
		return
	}
	for _, id := range event.PanelIDs {
		s.releaseViewer(id)
	}
}

func (s *Shell) releaseViewer(id string) {
	s.mu.Lock()
	viewer := s.viewers[id]
	delete(s.viewers, id)
	s.mu.Unlock()
	if viewer != nil {
		viewer.Close()
	}
}

func (s *Shell) background(pending string, action func() error, done string) {
	s.status.Set(pending)
	go func() {
		if err := action(); err != nil {
			s.status.Set("Error: " + err.Error())
			return
		}
		s.status.Set(done)
	}()
}

func cancelled(err error) string {
	if err != nil {
		return "Error: " + err.Error()
	}
	return readyStatus()
}
