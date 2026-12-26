// Package nativeshell is the native adOmnia main window (issue #421): a sidebar,
// docking tabs and the adOmnia theme, drawn by FluidUI with no WebView.
//
// Modules already ported run inside the shell as docked tabs. The others open
// in their own web window for now, so the whole application stays usable while
// the migration goes on one module at a time.
//
// The package draws only. Windows, dialogs and the web fallback reach it through
// Host, so it builds and tests without a desktop.
package nativeshell

import "github.com/wailsapp/wails/v3/pkg/fluidui/lucide"

// Kind says where a module runs.
type Kind int

const (
	// KindWeb opens the React panel in its own web window (internal/panelwindow).
	KindWeb Kind = iota
	// KindClassic shows the classic web main window: modules that cannot live
	// in a window of their own (Settings, Code Studio).
	KindClassic
	// KindNative runs inside the shell as a docked FluidUI tab.
	KindNative
)

// Module is one sidebar entry. ID is the frontend rail id for web modules.
type Module struct {
	ID    string
	Label string
	Kind  Kind
}

// Category is one sidebar section, in the order of the frontend rail.
type Category struct {
	Title   string
	Icon    lucide.Icon
	Modules []Module
}

// NativeLogViewer is the ID of the native Log Viewer module.
const NativeLogViewer = "native-logviewer"

func web(id, label string) Module { return Module{ID: id, Label: label, Kind: KindWeb} }

// Catalog mirrors RAIL_CATEGORIES in frontend/src/lib/featureRegistry.ts, with
// the tools hidden by default left out. catalog_test.go checks the web ids
// against the frontend rail, so a rename there fails here.
var Catalog = []Category{
	{Title: "Code Studio", Icon: lucide.Code, Modules: []Module{
		{ID: "codestudio", Label: "Code Studio", Kind: KindClassic},
	}},
	{Title: "API Core", Icon: lucide.Globe, Modules: []Module{
		web("collections", "API Workspace"),
		web("history", "Request History"),
		web("apidocs", "Swagger Editor"),
		web("flows", "Flows"),
		web("mock", "Mock Server"),
		web("proxy", "Proxy Interceptor"),
	}},
	{Title: "Protocols", Icon: lucide.Radio, Modules: []Module{
		web("websocket", "WebSocket"),
		web("broker", "Broker Studio"),
		web("sse", "SSE Client"),
		web("grpc", "gRPC Client"),
		web("soap", "SOAP Studio"),
	}},
	{Title: "Local Data", Icon: lucide.Database, Modules: []Module{
		web("database", "Database Studio"),
		web("vault", "Vault"),
		web("storage", "Storage Explorer"),
	}},
	{Title: "Diagram Studio", Icon: lucide.FileText, Modules: []Module{
		web("diagrams", "Diagram Studio"),
		web("mdreader", "Markdown Reader"),
		web("pdfeditor", "PDF Editor & Sign"),
	}},
	{Title: "Power Tools", Icon: lucide.Wrench, Modules: []Module{
		{ID: NativeLogViewer, Label: "Log Viewer", Kind: KindNative},
		web("loginspector", "Log Inspector"),
		web("jsonviewer", "JSON Studio"),
		web("powertools", "Extra Tools"),
		web("browser", "Browser Debug"),
	}},
	{Title: "Security", Icon: lucide.Shield, Modules: []Module{
		web("security", "Security Center"),
	}},
	{Title: "Workspace", Icon: lucide.Settings, Modules: []Module{
		{ID: "settings", Label: "Settings", Kind: KindClassic},
	}},
}

// findModule returns the catalogue module with id.
func findModule(id string) (Module, bool) {
	for _, category := range Catalog {
		for _, module := range category.Modules {
			if module.ID == id {
				return module, true
			}
		}
	}
	return Module{}, false
}

// counts returns how many modules are native and how many still web.
func counts() (native, webModules int) {
	for _, category := range Catalog {
		for _, module := range category.Modules {
			if module.Kind == KindNative {
				native++
			} else {
				webModules++
			}
		}
	}
	return native, webModules
}
