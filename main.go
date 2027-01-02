// Command adomnia is the adOmnia desktop application, a local-first API development toolbox and IDE built on Wails 3.
//
// The root package only wires Wails services and their bindings; feature logic lives in the internal packages.
package main

import (
	"maps"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/systemtool"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/workspace"
	mcpclient "github.com/Andrea-Cavallo/adOmnia/internal/mcp/client"
	"github.com/Andrea-Cavallo/adOmnia/internal/netpolicy"
	"github.com/Andrea-Cavallo/adOmnia/internal/pi"
	"github.com/Andrea-Cavallo/adOmnia/internal/resources"
	"github.com/Andrea-Cavallo/adOmnia/internal/update"
	"github.com/Andrea-Cavallo/adOmnia/internal/windowfit"

	"crypto/sha256"
	"embed"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/adomniacli"
	"github.com/Andrea-Cavallo/adOmnia/internal/browser"
	"github.com/Andrea-Cavallo/adOmnia/internal/clilauncher"
	"github.com/Andrea-Cavallo/adOmnia/internal/devlog"
	"github.com/Andrea-Cavallo/adOmnia/internal/docker"
	"github.com/Andrea-Cavallo/adOmnia/internal/launchfolder"
	"github.com/Andrea-Cavallo/adOmnia/internal/plugins"
	"github.com/Andrea-Cavallo/adOmnia/internal/procutil"
	"github.com/Andrea-Cavallo/adOmnia/internal/remotessh/client"
	"github.com/Andrea-Cavallo/adOmnia/internal/templates"
	"github.com/Andrea-Cavallo/adOmnia/internal/themes"
	"github.com/Andrea-Cavallo/adOmnia/internal/windowchrome"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

//go:embed all:frontend/dist
var assets embed.FS

var (
	Version   = "dev"
	BuildDate = "unknown"
	GitCommit = "unknown"
	isDevMode bool
)

const (
	settingsBucket = "workspace"
	settingsKey    = "settings"
)

// startupWindowChrome is read in main, after the CLI dispatch: reading it at package init made every
// `adomnia mcp|run|stress` wait the 250 ms bbolt lock timeout while the desktop app held the database.
var startupWindowChrome string

// singleInstanceKey only protects the local hand-off payload between two
// launches. It is not used for application or user data encryption.
var singleInstanceKey = [32]byte{
	0x11, 0x42, 0x3a, 0x7c, 0x24, 0x5e, 0x19, 0x6b,
	0xa5, 0xd2, 0x4f, 0x88, 0x32, 0x71, 0xc6, 0x0d,
	0xf1, 0x57, 0x9a, 0x2e, 0x64, 0xb3, 0x08, 0xdc,
	0x46, 0x95, 0x1f, 0x7a, 0xce, 0x30, 0x5d, 0xe4,
}

// isCLICommand reports whether the process runs a headless subcommand instead of the desktop app.
// The words match cmd/adomnia, so `adomnia <subcommand>` behaves the same through the WSL/Git Bash
// launcher and the standalone CLI; any other argument (a project folder) opens the desktop app on
// that folder.
func isCLICommand(args []string) bool {
	if len(args) < 2 {
		return false
	}
	switch args[1] {
	case "run", "lint", "openapi", "stress", "mcp",
		"version", "--version", "-version", "-v",
		"help", "--help", "-help", "-h":
		return true
	}
	return clilauncher.Handles(args[1])
}

// runCLI executes a headless subcommand of the desktop executable: the commands of adomniacli,
// shared with cmd/adomnia, plus the ones only the desktop has.
func runCLI(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if clilauncher.Handles(args[0]) {
		executable, err := os.Executable() // not resolved: Scoop updates the folder behind its link
		if err != nil {
			fmt.Fprintf(stderr, "adomnia: %v\n", err)
			return 1
		}
		return clilauncher.Run(executable, args, stdout, stderr)
	}
	code := adomniacli.Execute(Version, args, stdin, stdout, stderr)
	switch args[0] {
	case "help", "--help", "-help", "-h":
		// Not in adomniacli.Usage: the standalone CLI cannot open the app.
		fmt.Fprint(stdout, clilauncher.Usage+"  adomnia <folder>                       Open the folder as a project in the desktop app\n"+
			"  adomnia <file>                         Open the file in its project in the desktop app\n")
	}
	return code
}

// openFolderEvent asks the frontend to switch the window to a project folder.
const openFolderEvent = "adomnia:open-folder"

// launchWindow is the part of the main window the second-launch hand-off uses;
// tests provide a fake.
type launchWindow interface {
	Restore()
	Focus()
	EmitEvent(name string, data ...any) bool
}

// seedLaunchFolder remembers the folder or file the process was started with
// (`adomnia <folder>`, after the CLI dispatch). The frontend asks for it with
// App.ConsumeLaunchTarget when it mounts, so the folder survives the gap
// between launch and first frame.
func seedLaunchFolder(store *launchfolder.Store, args []string) {
	if len(args) < 2 {
		return
	}
	if target := launchfolder.FromArgs("", args[1:]); target.Folder != "" {
		store.Set(target)
	}
}

// handleSecondLaunch focuses the running window and switches it to the
// project folder a new launch was given (adomnia <folder>). The app is single
// instance — one main window and one bbolt lock — so a second `adomnia
// <folder>` switches the window to that folder instead of opening a second
// one: unlike VS Code's `code`, adOmnia has no multi-window workbench.
func handleSecondLaunch(win launchWindow, store *launchfolder.Store, args []string, workingDir string) {
	win.Restore()
	win.Focus()
	if len(args) < 2 {
		return
	}
	target := launchfolder.FromArgs(workingDir, args[1:])
	if target.Folder == "" {
		return
	}
	store.Set(target) // the frontend takes it from here, when it mounts or when the event wakes it
	win.EmitEvent(openFolderEvent)
}

func main() {
	if client.AskpassRequested() { // started by ssh, during a Remote SSH sign-in
		os.Exit(client.RunAskpass(os.Args[1:], os.Stdout))
	}
	if len(os.Args) == 3 && os.Args[1] == "--pi-acp-bridge" {
		if err := pi.RunBridge(os.Args[2], os.Stdin, os.Stdout); err != nil {
			log.Print(err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) == 3 && os.Args[1] == "--adomnia-update-helper" {
		if err := update.RunHelper(os.Args[2], Version); err != nil {
			log.Print("[update] ", err)
			os.Exit(1)
		}
		return
	}
	systemtool.RefreshPath() // a launcher may start adOmnia without the user's part of PATH
	if isCLICommand(os.Args) {
		procutil.AttachParentConsole()
		os.Exit(runCLI(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
	}

	databaseFile := filepath.Join(dataDir(), "adomnia", "adomnia.db")
	_, databaseErr := os.Stat(databaseFile)
	mcpSetup := NewMCPSetup(os.IsNotExist(databaseErr))
	netpolicy.Configure(dataDir())
	if err := resources.ConfigureRuntime(filepath.Join(dataDir(), "resource-settings.json")); err != nil {
		log.Printf("[resources] memory settings: %v", err)
	}
	startupWindowChrome = windowchrome.ReadStartup(databaseFile, settingsBucket, settingsKey, runtime.GOOS)
	windowchrome.ConfigureBackend(startupWindowChrome)

	app := NewApp()
	seedLaunchFolder(app.launchFolder, os.Args)
	browserDebug := NewBrowserDebug()
	app.browserDebug = browserDebug
	themeManager := NewThemeManager()
	templateStore := NewTemplateStore()
	pluginManager := NewPluginManager()
	globalPluginManager = pluginManager
	wasmRuntime := NewWasmRuntime()
	plugins.AttachRuntime(pluginManager.PluginManager, wasmRuntime.WasmRuntime)
	dockerLab := NewDockerLab()
	aiEngine := NewAIEngine()
	globalAIEngine = aiEngine
	gitSync := NewGitSync(dataDir())
	mcpServerGenerator := NewMCPServerGenerator()
	collectionFS := NewCollectionFS()
	oasLint := NewOASLint()
	securityIntel := NewSecurityIntel()
	goIDE := NewGoIDE()
	devContext := NewDevContext(goIDE)
	goIDE.service.SetExtensionManager(pluginManager.PluginManager)
	devSession := NewDevSession(goIDE)
	copilotService := NewCopilot(goIDE)
	milkService := NewMilk()
	claudeService := NewClaudeCode()
	piService := NewPiAgent()
	milkService.manager.SetTurnObserver(goIDE.agentReview)
	claudeService.manager.SetTurnObserver(goIDE.agentReview)
	piService.manager.SetTurnObserver(goIDE.agentReview)
	acpAgents := NewACPAgents()
	acpAgents.setTurnObserver(goIDE.agentReview)
	agentTasks := NewAgentTasks(milkService.manager, claudeService.manager, piService.manager)
	agentTasks.configure(filepath.Join(dataDir(), "code-studio", "worktrees"), goIDE.service)
	collabService := NewCollab(goIDE.sessionRoot)
	loadTest := NewLoadTest()
	secretsService := NewSecretsService()
	secretPayloadResolver = secretsService.ResolvePayloadMarkers
	mcpClient := NewMCPClient(mcpclient.ClientOptions{ResolveSession: func(sessionID string) (workspace.Session, error) {
		sessions, err := goIDE.service.ListSessions()
		if err != nil {
			return workspace.Session{}, err
		}
		for _, session := range sessions {
			if string(session.ID) == sessionID {
				return session, nil
			}
		}
		return workspace.Session{}, fmt.Errorf("Code Studio session %q is not open", sessionID)
	}})
	mcpClient.resolveSecret = secretsService.ResolveSecretMarkers
	app.mcpClient = mcpClient
	aiRequests := newWiredAIRequests(secretsService)
	agentMode, err := newWiredAgentMode(aiRequests)
	if err != nil {
		log.Fatalf("agent mode wiring: %v", err)
	}
	app.agentMode = agentMode
	agentSpace := NewAgentSpace(app, goIDE)
	remoteSSH := NewRemoteSSH()
	remoteSSH.follow(devSession, devContext)
	sshStudio := NewSSHStudio(remoteSSH, goIDE.service)

	var mainWindow *application.WebviewWindow
	appOptions := application.Options{
		Name: "adOmnia paratus.",
		Assets: application.AssetOptions{
			Handler: desktopAssetHandler(application.BundledAssetFileServer(assets)),
		},
		Services: []application.Service{
			application.NewService(app),
			application.NewService(browserDebug),
			application.NewService(themeManager),
			application.NewService(templateStore),
			application.NewService(pluginManager),
			application.NewService(wasmRuntime),
			application.NewService(dockerLab),
			application.NewService(aiEngine),
			application.NewService(gitSync),
			application.NewService(mcpServerGenerator),
			application.NewService(mcpClient),
			application.NewService(collectionFS),
			application.NewService(oasLint),
			application.NewService(securityIntel),
			application.NewService(goIDE),
			application.NewService(devContext),
			application.NewService(devSession),
			application.NewService(copilotService),
			application.NewService(milkService),
			application.NewService(claudeService),
			application.NewService(piService),
			application.NewService(acpAgents),
			application.NewService(agentTasks),
			application.NewService(collabService),
			application.NewService(loadTest),
			application.NewService(NewHubAgent(goIDE)),
			application.NewService(agentSpace),
			application.NewService(mcpSetup),
			application.NewService(secretsService),
			application.NewService(aiRequests),
			application.NewService(agentMode),
			application.NewServiceWithOptions(remoteSSH, application.ServiceOptions{MarshalError: client.MarshalError}),
			application.NewService(sshStudio),
		},
		// Only one process may hold the bbolt lock. Additional launches focus
		// the running main window instead of starting with an empty workspace,
		// and switch it to their folder (adomnia <folder>): single instance, so
		// switching replaces the second window VS Code would open.
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID:      "com.adomnia.app.single-instance",
			EncryptionKey: singleInstanceKey,
			OnSecondInstanceLaunch: func(data application.SecondInstanceData) {
				if mainWindow == nil { // checked here: a nil *WebviewWindow is not a nil interface
					return
				}
				handleSecondLaunch(mainWindow, app.launchFolder, data.Args, data.WorkingDir)
			},
		},
		Windows: application.WindowsOptions{
			WebviewUserDataPath: dataDir(),
			// Tetto all'heap V8 dei renderer: senza, un workspace grande con molti modelli
			// Monaco fa crescere il renderer e non lo restituisce, e ogni finestra pannello
			// staccata aggiunge un renderer. 512 MiB restano molto sopra l'uso osservato
			// (~265 MB RSS) e fermano solo la crescita anomala: oltre la soglia V8 fa GC
			// più spesso invece di allocare. Non è un tetto RSS: si misura con il monitor
			// risorse integrato, non si assume.
			AdditionalBrowserArgs: webviewBrowserArgs(),
		},
		Linux: application.LinuxOptions{
			ProgramName: "adomnia",
		},
	}
	applyPlatformOptions(&appOptions)
	desktopApp := application.New(appOptions)
	app.AttachDesktop(desktopApp)
	goIDE.attachDesktop(desktopApp)
	remoteSSH.attachDesktop(desktopApp)
	sshStudio.attachDesktop(desktopApp)
	goIDE.appOperations = agentAppOperations(desktopApp, loadTest)
	maps.Copy(goIDE.appOperations, agentAIOperations(aiRequests, agentMode, desktopApp))
	maps.Copy(goIDE.appOperations, agentSpace.operations())
	goIDE.startAgentControl()
	devContext.attachDesktop(desktopApp)
	devSession.attachDesktop(desktopApp)
	copilotService.attachDesktop(desktopApp)
	milkService.attachDesktop(desktopApp)
	claudeService.attachDesktop(desktopApp)
	piService.attachDesktop(desktopApp)
	acpAgents.attachDesktop(desktopApp)
	agentTasks.attachDesktop(desktopApp)
	collabService.attachDesktop(desktopApp)
	loadTest.attachDesktop(desktopApp)
	if err := agentMode.attachDesktop(desktopApp); err != nil {
		log.Printf("[app] agent mode attach error: %v", err)
	}

	winW, winH, winMinW, winMinH := windowfit.Size(desktopApp, 1400, 900, 900, 600)
	mainWindow = desktopApp.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:      "main",
		Title:     "adOmnia paratus.",
		Width:     winW,
		Height:    winH,
		MinWidth:  winMinW,
		MinHeight: winMinH,
		URL:       desktopEntryURL(),
		Frameless: windowchrome.IsApp(startupWindowChrome),
		// Carries over the v2 DragAndDrop.EnableFileDrop behaviour. Without it
		// the drop handlers never fire and App.ReadDroppedFiles is unreachable.
		EnableFileDrop: true,
	})
	// Wails delivers native drops to Go window listeners. Forward only to the
	// receiving WebView, where the global router deduplicates HTML5 drops.
	mainWindow.OnWindowEvent(events.Common.WindowFilesDropped, func(event *application.WindowEvent) {
		if paths := event.Context().DroppedFiles(); len(paths) > 0 {
			mainWindow.EmitEvent("adomnia:files-dropped", map[string]any{"filenames": paths})
		}
	})
	windowfit.FitWhenStarted(desktopApp, mainWindow, 1400, 900, 900, 600)
	configureNativeWindowIcon(mainWindow)
	confirmUpdateWhenWindowReady(mainWindow)
	app.SetMainWindow(mainWindow)
	goIDE.attachMainWindow(mainWindow)
	app.attachPanelWindowsToMain(mainWindow)
	if err := desktopApp.Run(); err != nil {
		devlog.Init(dataDir())
		devlog.Err("DesktopRun", "webview creation or application run failed", err, map[string]any{"window": "main"})
		log.Fatal("[app] ", err)
	}
}

func dataDir() string {
	dir := os.Getenv("APPDATA")
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".config")
	}
	p := filepath.Join(dir, "adomnia")
	_ = os.MkdirAll(p, 0755) // #nosec G703 -- APPDATA (or ~/.config) is the user's own profile folder, only the fixed app name is appended
	return p
}

// The adapters below keep Wails runtime method names under go.main for React.
type BrowserDebug struct{ *browser.BrowserDebug }

func NewBrowserDebug() *BrowserDebug { return &BrowserDebug{BrowserDebug: browser.NewBrowserDebug()} }

type ThemeManager struct{ *themes.ThemeManager }

func NewThemeManager() *ThemeManager { return &ThemeManager{ThemeManager: themes.NewThemeManager()} }

type TemplateStore struct{ *templates.TemplateStore }

func NewTemplateStore() *TemplateStore {
	return &TemplateStore{TemplateStore: templates.NewTemplateStore()}
}

type DockerLab struct{ *docker.DockerLab }

func NewDockerLab() *DockerLab { return &DockerLab{DockerLab: docker.NewDockerLab()} }

type PluginEvent = plugins.PluginEvent
type PluginManager struct{ *plugins.PluginManager }

var globalPluginManager *PluginManager

func NewPluginManager() *PluginManager {
	plugins.Configure(dataDir())
	return &PluginManager{PluginManager: plugins.NewPluginManager()}
}

type WasmRuntime struct{ *plugins.WasmRuntime }

func NewWasmRuntime() *WasmRuntime { return &WasmRuntime{WasmRuntime: plugins.NewWasmRuntime()} }

// The WebView profile survives executable updates; the entry page must track the embedded bundle.
func desktopEntryURL() string {
	index, err := assets.ReadFile("frontend/dist/index.html")
	if err != nil {
		return "/"
	}
	return fmt.Sprintf("/?bundle=%x", sha256.Sum256(index))
}

func desktopAssetHandler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

// webviewBrowserArgs are the WebView2 flags. ADOMNIA_WEBVIEW2_ARGS appends space-separated
// flags for measuring startup and memory variants without a rebuild (development only).
func webviewBrowserArgs() []string {
	args := []string{
		"--js-flags=--max-old-space-size=512",
		"--disable-background-networking",
		"--disable-component-update",
	}
	return append(args, strings.Fields(os.Getenv("ADOMNIA_WEBVIEW2_ARGS"))...)
}
