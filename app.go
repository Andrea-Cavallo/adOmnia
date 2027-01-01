package main

import (
	"context"
	"encoding/base64"
	"encoding/json/jsontext"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/activity"
	"github.com/Andrea-Cavallo/adOmnia/internal/bootstrap"
	"github.com/Andrea-Cavallo/adOmnia/internal/clilauncher"
	"github.com/Andrea-Cavallo/adOmnia/internal/collectionsstore"
	"github.com/Andrea-Cavallo/adOmnia/internal/devlog"
	"github.com/Andrea-Cavallo/adOmnia/internal/dropfiles"
	"github.com/Andrea-Cavallo/adOmnia/internal/httpexec"
	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
	"github.com/Andrea-Cavallo/adOmnia/internal/launchfolder"
	"github.com/Andrea-Cavallo/adOmnia/internal/nettools"
	"github.com/Andrea-Cavallo/adOmnia/internal/panelwindow"
	"github.com/Andrea-Cavallo/adOmnia/internal/perf"
	pluginRuntime "github.com/Andrea-Cavallo/adOmnia/internal/plugins"
	"github.com/Andrea-Cavallo/adOmnia/internal/proxy"
	"github.com/Andrea-Cavallo/adOmnia/internal/requestwindow"
	"github.com/Andrea-Cavallo/adOmnia/internal/sidecar"
	"github.com/Andrea-Cavallo/adOmnia/internal/sse"
	"github.com/Andrea-Cavallo/adOmnia/internal/startupperf"
	"github.com/Andrea-Cavallo/adOmnia/internal/storage"
	"github.com/Andrea-Cavallo/adOmnia/internal/swaggerwindow"
	"github.com/Andrea-Cavallo/adOmnia/internal/vault"
	"github.com/Andrea-Cavallo/adOmnia/internal/windowchrome"
	"github.com/Andrea-Cavallo/adOmnia/internal/ws"
	"github.com/wailsapp/wails/v3/pkg/application"
)

type App struct {
	ctx            context.Context
	serverPort     int
	browserDebug   *BrowserDebug
	desktop        *application.App
	mainWindow     *application.WebviewWindow
	requestWindows *requestwindow.Manager
	swaggerWindow  *swaggerwindow.Manager
	panelWindows   *panelwindow.Manager
	mcpClient      *MCPClient
	agentMode      *AgentMode
	launchFolder   *launchfolder.Store
	startupStages  map[string]any
	shutdownOnce   sync.Once
}

func NewApp() *App {
	return &App{launchFolder: &launchfolder.Store{}}
}

// AttachDesktop gives the binding service access to the Wails v3 application.
// Domain code remains independent from Wails; only this root binding layer
// touches native windows, dialogs, and the application event bus.
func (a *App) AttachDesktop(desktop *application.App) {
	a.desktop = desktop
	activity.Default.SetWindowAlive(func(id string) bool {
		windowID, err := strconv.ParseUint(id, 10, 32)
		if err != nil {
			return false
		}
		_, alive := desktop.Window.GetByID(uint(windowID))
		return alive
	})
	a.requestWindows = requestwindow.New(desktop)
	a.swaggerWindow = swaggerwindow.New(desktop)
	a.panelWindows = panelwindow.New(desktop, windowchrome.IsApp(startupWindowChrome))
}

func (a *App) SetMainWindow(window *application.WebviewWindow) {
	a.mainWindow = window
	if a.requestWindows != nil {
		a.requestWindows.SetMainWindow(window)
	}
}

// DetachRequest creates a native Wails v3 window for the existing request tab.
// snapshotJSON contains the request, response and editor view state; it is kept
// in the single app process until the request is attached again.
func (a *App) DetachRequest(tabID, snapshotJSON, title string) error {
	if a.requestWindows == nil {
		return fmt.Errorf("desktop runtime is not initialized")
	}
	return a.requestWindows.Detach(tabID, snapshotJSON, title)
}

// DetachRequestAndResponse opens the composer and response in two native
// windows while keeping a single synchronized request tab session.
func (a *App) DetachRequestAndResponse(tabID, snapshotJSON, title string) error {
	if a.requestWindows == nil {
		return fmt.Errorf("desktop runtime is not initialized")
	}
	return a.requestWindows.DetachRequestAndResponse(tabID, snapshotJSON, title)
}

func (a *App) GetDetachedRequestSnapshot(tabID string) (string, error) {
	if a.requestWindows == nil {
		return "", fmt.Errorf("desktop runtime is not initialized")
	}
	return a.requestWindows.Snapshot(tabID)
}

func (a *App) UpdateDetachedRequestSnapshot(tabID, snapshotJSON string) error {
	if a.requestWindows == nil {
		return fmt.Errorf("desktop runtime is not initialized")
	}
	return a.requestWindows.Update(tabID, snapshotJSON)
}

func (a *App) AttachRequestToMainWindow(tabID string) error {
	if a.requestWindows == nil {
		return fmt.Errorf("desktop runtime is not initialized")
	}
	return a.requestWindows.Attach(tabID)
}

// OpenSwaggerEditorWindow opens the OpenAPI editor in its own native window.
// The editor remains local-first: its draft is persisted by the frontend in
// local storage and can be saved into any local collection from that window.
func (a *App) OpenSwaggerEditorWindow() error {
	if a.swaggerWindow == nil {
		return fmt.Errorf("desktop runtime is not initialized")
	}
	return a.swaggerWindow.Open()
}

// ServiceStartup is Wails v3's lifecycle hook. The existing OnStartup method
// remains the application lifecycle owner so no domain initialisation moves
// into the desktop shell.
func (a *App) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	a.OnStartup(ctx)
	return nil
}

func (a *App) ServiceShutdown() error {
	a.OnShutdown(a.ctx)
	return nil
}

func (a *App) OnApplicationShutdown() {
	a.OnShutdown(a.ctx)
}

func (a *App) OnStartup(ctx context.Context) {
	startupStarted := time.Now()
	stageStarted := startupStarted
	devlog.Init(dataDir())
	if addr, err := perf.StartPprofFromEnv(); err != nil {
		devlog.Err("OnStartup", "endpoint pprof non avviato", err, nil)
	} else if addr != "" {
		devlog.Log("OnStartup", "endpoint pprof dev-only attivo", map[string]any{"addr": addr})
	}
	if recorder := perf.MaybeStartFromEnv(dataDir(), nil); recorder != nil {
		devlog.Log("OnStartup", "registrazione scenario di performance avviata", map[string]any{"scenario": recorder.Scenario(), "path": recorder.Path()})
	}
	startupStages := map[string]any{
		"devlogMs": float64(time.Since(stageStarted).Microseconds()) / 1000,
	}
	a.ctx = ctx
	pluginRuntime.ConfigureNotifier(func(notification pluginRuntime.PluginNotification) {
		if a.desktop != nil {
			a.desktop.Event.Emit("plugin:notification", notification)
		}
	})
	devlog.Info("OnStartup", "avvio applicazione in corso", nil)
	stageStarted = time.Now()
	if err := storage.Open(dataDir()); err != nil {
		log.Printf("[app] WARNING: could not open bbolt DB: %v", err)
		devlog.Err("OnStartup", "apertura bbolt DB fallita", err, nil)
	} else {
		devlog.Log("OnStartup", "bbolt DB aperto con successo", nil)
	}
	startupStages["storageMs"] = float64(time.Since(stageStarted).Microseconds()) / 1000
	stageStarted = time.Now()
	if globalPluginManager != nil {
		if err := globalPluginManager.Init(); err != nil {
			log.Printf("[app] WARNING: could not initialize plugins: %v", err)
			devlog.Err("OnStartup", "inizializzazione plugin fallita", err, nil)
		} else {
			devlog.Log("OnStartup", "plugin manager inizializzato", nil)
		}
	}
	startupStages["pluginsMs"] = float64(time.Since(stageStarted).Microseconds()) / 1000
	stageStarted = time.Now()
	if err := sidecar.InitToken(); err != nil {
		log.Printf("[app] ERROR: sidecar token: %v", err)
		devlog.Err("OnStartup", "generazione token sidecar fallita", err, nil)
	} else {
		devlog.Log("OnStartup", "sidecar token generato", nil)
	}
	proxy.Configure(dataDir(), func(data []byte) error {
		return storage.Put("proxy", "rules", data)
	})
	proxy.InitRules()
	devlog.Log("OnStartup", "regole proxy inizializzate", nil)
	proxy.AutoLoadCA()
	devlog.Log("OnStartup", "CA proxy caricato", nil)
	startupStages["proxyMs"] = float64(time.Since(stageStarted).Microseconds()) / 1000
	stageStarted = time.Now()
	a.serverPort = sidecar.Start()
	startupStages["sidecarMs"] = float64(time.Since(stageStarted).Microseconds()) / 1000
	stageStarted = time.Now()
	if globalPluginManager != nil {
		globalPluginManager.FireEvent(PluginEvent{Type: "onStartup", Payload: map[string]any{}})
	}
	startupStages["pluginEventMs"] = float64(time.Since(stageStarted).Microseconds()) / 1000
	startupStages["totalMs"] = float64(time.Since(startupStarted).Microseconds()) / 1000
	startupStages["port"] = a.serverPort
	a.startupStages = startupStages
	devlog.Info("StartupPerformance", "avvio backend completato", startupStages)
	log.Printf("[app] startup performance: %+v", startupStages)
	log.Println("[app] startup complete")
}

func (a *App) GetServerPort() int {
	devlog.Log("GetServerPort", "porta HTTP sidecar richiesta dal frontend", map[string]any{"port": a.serverPort})
	return a.serverPort
}

func (a *App) GetSidecarToken() string {
	return sidecar.Token()
}

func (a *App) ReadDroppedFiles(paths []string) (string, error) {
	files, err := dropfiles.Read(paths)
	if err != nil {
		return "", err
	}
	out, err := jsonutil.Marshal(files)
	if err != nil {
		return "", fmt.Errorf("failed to serialize dropped files: %w", err)
	}
	return string(out), nil
}

// ConsumeLaunchTarget returns the project folder, and the file in it, the process was launched
// with (adomnia <folder>, adomnia <file>) and clears it; the frontend calls it once when it
// mounts. A later launch reaches the running window as the adomnia:open-folder
// event instead.
func (a *App) ConsumeLaunchTarget() launchfolder.Target {
	return a.launchFolder.Consume()
}

// InstallTerminalCommand adds the adomnia command to the user's terminals, like `adomnia install-cli`.
func (a *App) InstallTerminalCommand() (string, error) {
	executable, err := os.Executable() // not resolved: Scoop updates the folder behind its link
	if err != nil {
		return "", err
	}
	return clilauncher.Install(executable)
}

// InstallWSLCommand adds the adomnia command inside every WSL distribution, like `adomnia install-wsl-cli`.
func (a *App) InstallWSLCommand() (string, error) {
	executable, err := os.Executable() // not resolved: Scoop updates the folder behind its link
	if err != nil {
		return "", err
	}
	return clilauncher.WSL(executable, "", false)
}

func (a *App) CompareFolders(left, right string, maxFileMB int64) (string, error) {
	result, err := nettools.ScanFolderDiff(left, right, maxFileMB)
	if err != nil {
		return "", err
	}
	data, err := jsonutil.Marshal(result)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func (a *App) ReadFolderDiffFile(scanID, path string, maxBytes int64) (string, error) {
	result, err := nettools.ReadFolderDiffFile(scanID, path, maxBytes)
	if err != nil {
		return "", err
	}
	data, err := jsonutil.Marshal(result)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func (a *App) SelectFolder(title string) (string, error) {
	if strings.TrimSpace(title) == "" {
		title = "Select folder"
	}
	if a.desktop == nil {
		return "", fmt.Errorf("desktop runtime not initialized")
	}
	path, err := a.desktop.Dialog.OpenFile().
		CanChooseFiles(false).
		CanChooseDirectories(true).
		SetTitle(title).
		PromptForSingleSelection()
	if err != nil {
		devlog.Err("SelectFolder", "selezione cartella fallita", err, map[string]any{"title": title})
		return "", err
	}
	devlog.Log("SelectFolder", "cartella selezionata", map[string]any{"path": path})
	return path, nil
}

// SelectFile opens a native single-file picker with an optional filter ("Protocol Buffers", "*.proto") and
// returns the path only: the file is never read here.
func (a *App) SelectFile(title, filterLabel, pattern string) (string, error) {
	if a.desktop == nil {
		return "", fmt.Errorf("desktop runtime not initialized")
	}
	dialog := a.desktop.Dialog.OpenFile().CanChooseFiles(true).CanChooseDirectories(false).SetTitle(strings.TrimSpace(title))
	if pattern = strings.TrimSpace(pattern); pattern != "" {
		dialog = dialog.AddFilter(strings.TrimSpace(filterLabel), pattern)
	}
	path, err := dialog.PromptForSingleSelection()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(path), nil
}

// SelectSaveFile opens a native save dialog and returns the chosen path only:
// the caller (e.g. a Database Studio export) writes the file itself.
func (a *App) SelectSaveFile(title, defaultName string) (string, error) {
	if a.desktop == nil {
		return "", fmt.Errorf("desktop runtime not initialized")
	}
	path, err := a.desktop.Dialog.SaveFile().
		SetMessage(strings.TrimSpace(title)).
		SetFilename(filepath.Base(strings.TrimSpace(defaultName))).
		PromptForSingleSelection()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(path), nil
}

// maxDevLogEntries: voci al massimo per lettura, come il limite dello store dei log nel frontend.
const maxDevLogEntries = 2000

func (a *App) GetDevLogs() string {
	path := devlog.CurrentPath()
	entries, err := devlog.ReadEntries(path, maxDevLogEntries)
	if err != nil {
		devlog.Err("GetDevLogs", "lettura file dev logs fallita", err, map[string]any{"path": path})
	}
	return marshalLogEntries(entries)
}

// GetDevLogsSince restituisce solo le voci scritte dopo offset (byte) e l'offset da cui riprendere:
// il polling periodico del frontend non rilegge più l'intero file.
func (a *App) GetDevLogsSince(offset int64) devlog.Chunk {
	chunk, err := devlog.ReadSince(devlog.CurrentPath(), offset, maxDevLogEntries)
	if err != nil && !os.IsNotExist(err) {
		// Niente devlog.Err qui: scriverebbe una riga che il giro successivo rileggerebbe.
		return devlog.Chunk{Entries: []devlog.Entry{}, Next: offset}
	}
	return chunk
}

func marshalLogEntries(entries []devlog.Entry) string {
	if entries == nil {
		return "[]"
	}
	out, err := jsonutil.Marshal(entries)
	if err != nil {
		devlog.Err("marshalLogEntries", "serializzazione dev logs fallita", err, nil)
		return "[]"
	}
	return string(out)
}

func (a *App) ClearDevLogs() {
	devlog.Clear()
	devlog.Info("ClearDevLogs", "dev logs puliti", nil)
}

func (a *App) RecordFrontendLog(level string, message string) {
	level = strings.ToUpper(strings.TrimSpace(level))
	if level == "" {
		level = "LOG"
	}
	devlog.WriteSource("frontend", level, "console", message, nil)
}

// IsDevMode returns whether developer mode is enabled.
func (a *App) IsDevMode() bool {
	return isDevMode
}

// SetDevMode enables or disables developer mode.
func (a *App) SetDevMode(enabled bool) {
	isDevMode = enabled
	devlog.Info("SetDevMode", "developer mode changed", map[string]any{"enabled": enabled})
}

// OpenDevLogsFolder opens the dev logs directory in the OS file manager.
func (a *App) OpenDevLogsFolder() {
	if err := devlog.OpenDir(); err != nil {
		devlog.Err("OpenDevLogsFolder", "apertura cartella log fallita", err, map[string]any{"path": devlog.Dir()})
	}
}

// GetVaultTimeout returns the vault auto-lock timeout in minutes.
func (a *App) GetVaultTimeout() int {
	return vault.TimeoutMinutes()
}

// SetVaultTimeout sets the vault auto-lock timeout in minutes.
func (a *App) SetVaultTimeout(minutes int) {
	if minutes < 1 {
		minutes = 1
	}
	if minutes > 120 {
		minutes = 120
	}
	vault.SetTimeoutMinutes(minutes)
	devlog.Info("SetVaultTimeout", "vault timeout aggiornato", map[string]any{"minutes": minutes})
}

// ListLogFiles returns the list of JSONL log files in the logs directory.
func (a *App) ListLogFiles() []devlog.FileInfo {
	files, err := devlog.ListFiles()
	if err != nil {
		devlog.Err("ListLogFiles", "lettura cartella log fallita", err, map[string]any{"dir": devlog.Dir()})
	}
	return files
}

// ReadLogFile reads a JSONL log file and returns its entries as a JSON array.
func (a *App) ReadLogFile(filename string) string {
	entries, err := devlog.ReadFile(filename)
	if err != nil {
		devlog.Err("ReadLogFile", "lettura file log fallita", err, map[string]any{"filename": filename})
	}
	return marshalLogEntries(entries)
}

func (a *App) OnDomReady(ctx context.Context) {
	devlog.Info("OnDomReady", "DOM frontend pronto", nil)
	log.Println("[app] frontend DOM ready")
}

func (a *App) OnShutdown(ctx context.Context) {
	a.shutdownOnce.Do(func() { a.shutdown(ctx) })
}

func (a *App) shutdown(_ context.Context) {
	devlog.Info("OnShutdown", "arresto applicazione", nil)
	if recorder := perf.Current(); recorder != nil {
		if err := recorder.Stop(); err != nil {
			log.Printf("[app] perf recording stop error: %v", err)
		}
	}
	if globalAIEngine != nil {
		if err := globalAIEngine.StopGateway(); err != nil {
			log.Printf("[app] AI gateway stop error: %v", err)
		}
	}
	if globalPluginManager != nil {
		globalPluginManager.EmitEvent(PluginEvent{Type: "onShutdown", Payload: map[string]any{}})
		globalPluginManager.Shutdown()
	}
	pluginRuntime.ConfigureNotifier(nil)
	if a.browserDebug != nil {
		if err := a.browserDebug.StopBrowser(); err != nil {
			log.Printf("[app] browser debug stop error: %v", err)
		}
	}
	if a.mcpClient != nil {
		if err := a.mcpClient.close(); err != nil {
			log.Printf("[app] MCP client shutdown error: %v", err)
		}
	}
	if a.agentMode != nil {
		if err := a.agentMode.ServiceShutdown(); err != nil {
			log.Printf("[app] agent mode shutdown error: %v", err)
		}
	}
	ws.WsShutdown()
	sse.SseShutdown()
	sidecar.Stop()
	if updaterInstance != nil {
		updaterInstance.Cancel()
		if err := updaterInstance.StartScheduled(); err != nil {
			log.Printf("[update] %v", err)
		}
	}
	// The deferred v2 downgrade snapshot is rebuilt before the store closes so a
	// downgraded build still finds complete collections.
	if err := collectionsstore.FlushLegacySnapshot(); err != nil {
		log.Printf("[app] collections legacy snapshot flush error: %v", err)
	}
	storage.Close()
	log.Println("[app] shutdown complete")
}

// secretPayloadResolver, when set (main.go wires the SecretsService), resolves
// {{adomniaRef:...}} secret markers in the outgoing payload before execution.
var secretPayloadResolver func(payloadJSON string) (string, error)

// ExecuteHTTP preserves the public Wails binding while execution lives in the HTTP module.
func (a *App) ExecuteHTTP(reqJSON string) string {
	if secretPayloadResolver != nil {
		resolved, err := secretPayloadResolver(reqJSON)
		if err != nil {
			data, marshalErr := jsonutil.Marshal(httpexec.HTTPExecResponse{
				Error: &httpexec.HTTPExecError{Code: "SECRET_RESOLVE_ERR", Message: err.Error()},
			})
			if marshalErr != nil {
				return `{"error":{"code":"SECRET_RESOLVE_ERR","message":"secret resolution failed"}}`
			}
			return string(data)
		}
		reqJSON = resolved
	}
	if globalPluginManager != nil {
		return httpexec.ExecuteWithHooks(reqJSON, globalPluginManager.ApplyEventJSON)
	}
	return httpexec.Execute(reqJSON)
}

// CancelHTTP aborts an in-flight ExecuteHTTP request by its frontend id.
func (a *App) CancelHTTP(id string) {
	httpexec.Cancel(id)
}

// ExecuteHTTPBatch sends many requests in parallel: either a list of requests
// (each with its own body) or one request expanded over several bodies. Items
// keep their input order and one failing request never aborts the others.
func (a *App) ExecuteHTTPBatch(batchJSON string) string {
	if globalPluginManager != nil {
		return httpexec.ExecuteBatchWithHooks(batchJSON, globalPluginManager.ApplyEventJSON)
	}
	return httpexec.ExecuteBatch(batchJSON)
}

func (a *App) GetStartupWindowChrome() string {
	return startupWindowChrome
}

// LoadBootstrapState keeps the Wails binding thin while the internal package
// performs one transaction for all state required by the first workspace.
func (a *App) LoadBootstrapState() (bootstrap.State, error) {
	return bootstrap.Load()
}

func (a *App) LoadBootstrapStateV2() (bootstrap.StateV2, error) {
	return bootstrap.LoadV2()
}

// LoadCollectionWorkspace hydrates one non-active workspace on first access.
func (a *App) LoadCollectionWorkspace(workspaceID string) (string, error) {
	return collectionsstore.LoadWorkspace(workspaceID)
}

// LoadCollectionWorkspaceV2 returns the structured workspace payload: tree
// metadata is parsed for the first render while request contents stay JSON text
// until the renderer hydrates them.
func (a *App) LoadCollectionWorkspaceV2(workspaceID string) (collectionsstore.WorkspacePayload, error) {
	return collectionsstore.LoadWorkspacePayload(workspaceID)
}

// SaveCollectionWorkspaces atomically updates the v3 shards and schedules the
// complete v2 compatibility snapshot outside the save path.
func (a *App) SaveCollectionWorkspaces(indexJSON string, workspaceJSON []string) error {
	return collectionsstore.Save(indexJSON, workspaceJSON)
}

// RecordStartupPerformance appends one timing-only sample after the renderer's
// first stable frame. The internal recorder is local-only and independent from
// Dev Log cleanup, so medians can be calculated across process launches.
func (a *App) RecordStartupPerformance(frontendJSON string) error {
	return startupperf.Record(dataDir(), frontendJSON, a.startupStages)
}

func (a *App) LoadSettings() (string, error) {
	if storage.DB() == nil {
		return "{}", nil
	}
	data, err := storage.Get(settingsBucket, settingsKey)
	if err != nil {
		return "{}", fmt.Errorf("failed to load settings: %w", err)
	}
	if data == nil {
		return "{}", nil
	}
	return string(data), nil
}

func (a *App) SaveSettings(settingsJSON string) error {
	if storage.DB() == nil {
		return fmt.Errorf("storage not initialized")
	}
	if !jsontext.Value([]byte(settingsJSON)).IsValid() {
		return fmt.Errorf("invalid settings JSON")
	}
	return storage.Put(settingsBucket, settingsKey, []byte(settingsJSON))
}

type StorageEntry struct {
	Bucket string `json:"bucket"`
	Key    string `json:"key"`
	Value  string `json:"value"`
}

func (a *App) StorageGet(bucket, key string) (string, error) {
	if storage.DB() == nil {
		return "", fmt.Errorf("storage not initialized")
	}
	data, err := storage.Get(bucket, key)
	if err != nil || data == nil {
		return "", err
	}
	return string(data), nil
}

func (a *App) StoragePut(bucket, key, value string) error {
	if storage.DB() == nil {
		return fmt.Errorf("storage not initialized")
	}
	return storage.Put(bucket, key, []byte(value))
}

func (a *App) StorageDelete(bucket, key string) error {
	if storage.DB() == nil {
		return fmt.Errorf("storage not initialized")
	}
	return storage.Delete(bucket, key)
}

func (a *App) StorageList(bucket, prefix string) ([]string, error) {
	if storage.DB() == nil {
		return nil, fmt.Errorf("storage not initialized")
	}
	return storage.List(bucket, prefix)
}

func (a *App) StorageGetAll(bucket string) ([]StorageEntry, error) {
	keys, err := a.StorageList(bucket, "")
	if err != nil {
		return nil, err
	}
	entries := make([]StorageEntry, 0, len(keys))
	for _, key := range keys {
		value, err := storage.Get(bucket, key)
		if err == nil {
			entries = append(entries, StorageEntry{Bucket: bucket, Key: key, Value: string(value)})
		}
	}
	return entries, nil
}

func (a *App) SaveBinaryFileBase64(defaultName, dataBase64 string) (string, error) {
	if a.desktop == nil {
		return "", fmt.Errorf("app context not initialized")
	}
	if strings.TrimSpace(defaultName) == "" {
		defaultName = "export.bin"
	}
	data, err := base64.StdEncoding.DecodeString(dataBase64)
	if err != nil {
		return "", fmt.Errorf("invalid base64 payload: %w", err)
	}
	path, err := a.desktop.Dialog.SaveFile().
		SetFilename(filepath.Base(defaultName)).
		PromptForSingleSelection()
	if err != nil {
		return "", err
	}
	if path == "" {
		return "", nil
	}
	if err := os.WriteFile(path, data, 0644); err != nil {
		return "", fmt.Errorf("failed to write file: %w", err)
	}
	return path, nil
}
