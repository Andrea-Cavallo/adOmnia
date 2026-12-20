package main

import (
	"fmt"
	"log"
	"path/filepath"
	"sync/atomic"

	"github.com/Andrea-Cavallo/adOmnia/internal/activity"
	"github.com/Andrea-Cavallo/adOmnia/internal/codestudio"
	"github.com/Andrea-Cavallo/adOmnia/internal/codestudiowindow"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/agentcontrol"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/agentreview"
	"github.com/Andrea-Cavallo/adOmnia/internal/plugins"
	"github.com/Andrea-Cavallo/adOmnia/internal/resources"

	"github.com/Andrea-Cavallo/adOmnia/internal/windowchrome"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

type GoIDE struct {
	agentControl *agentcontrol.Server
	// appOperations are the agent bridge operations of the whole app (Broker Studio, Performance Lab).
	appOperations      map[string]agentcontrol.Operation
	service            *codestudio.Service
	desktop            *application.App
	mainWindow         *application.WebviewWindow
	dirtyDocumentCount atomic.Int64
	allowAppClose      atomic.Bool
	// windows possiede le finestre Code Studio separate (una per progetto).
	windows *codestudiowindow.Manager
	// previewWindows possiede le finestre native delle Live Preview.
	previewWindows *codestudiowindow.PreviewWindows
	// serviceListeners ricevono gli eventi gO lato backend (es. DevContext).
	serviceListeners []func(codestudio.EventEnvelope)
	// runtimeLock segnala ai prossimi avvii se questo si è chiuso in modo anomalo.
	runtimeLock *codestudio.RuntimeLock
	// agentReview raccoglie i file cambiati dagli agenti ACP (milk, Claude Code) per la revisione.
	agentReview *agentreview.Tracker
}

// GetWorkspaceLoadPerformance exposes local, timing-only load diagnostics:
// per-stage count, latest and maximum duration. No paths or contents.
func (g *GoIDE) GetWorkspaceLoadPerformance() map[string]float64 {
	return g.service.GetWorkspaceLoadPerformance()
}
func NewGoIDE() *GoIDE {
	var binding *GoIDE
	service := codestudio.NewService(codestudio.StateBoltStore, func(event codestudio.EventEnvelope) {
		if binding != nil && binding.desktop != nil {
			binding.desktop.Event.Emit("code-studio:event", event)
		}
		forwardGoIDEPluginEvent(event)
		if binding != nil {
			for _, listener := range binding.serviceListeners {
				listener(event)
			}
		}
	})
	service.SetActivityManager(activity.Default)
	budget, budgetErr := resources.DefaultMemoryBudget()
	if budgetErr != nil {
		log.Printf("[resources] %v; using 1536 MiB target", budgetErr)
		budget = 1536 * resources.MiB
	}
	service.EnableMemoryBudget(budget)
	_ = service.ConfigureToolchainStorage(filepath.Join(dataDir(), "goide", "toolchains"))
	service.ConfigureGraphStore(filepath.Join(dataDir(), "goide", "graphs"))
	_ = service.ConfigureRecoveryStore(codestudio.RecoveryBoltStore)
	_ = service.ConfigureHistoryStore(codestudio.HistoryBoltStore)
	_ = service.ConfigureSupervisorStore(codestudio.SupervisorBoltStore)
	binding = &GoIDE{service: service, agentReview: agentreview.NewTracker()}
	// Prima del runtime lock: lo sweep dei figli orfani deve poter leggere il
	// lock dell'istanza precedente per capire se qualcuno li possiede ancora.
	if orphaned := codestudio.SweepOrphanChildren(filepath.Join(dataDir(), "goide")); len(orphaned) > 0 {
		log.Printf("[goide] orphaned child processes terminated at startup: %v", orphaned)
	}
	if lock, status, err := codestudio.AcquireRuntimeLock(filepath.Join(dataDir(), "goide"), nil); err == nil {
		binding.runtimeLock = lock
		service.SetCrashStatus(status)
	}
	return binding
}
func init() {
	plugins.RegisterHookEvents(codestudio.PluginEvents...)
}

// forwardGoIDEPluginEvent consegna ai plugin, in modo asincrono e in sola lettura, gli eventi del contratto Code Studio.
func forwardGoIDEPluginEvent(event codestudio.EventEnvelope) {
	if globalPluginManager == nil {
		return
	}
	if eventType, payload, ok := codestudio.PluginEventFor(event); ok {
		globalPluginManager.FireEvent(PluginEvent{Type: eventType, Payload: payload})
	}
}

// ProjectServices elenca i servizi esterni (database, broker, osservabilità) usati dal progetto.
func (g *GoIDE) ProjectServices(sessionID string) ([]codestudio.ProjectService, error) {
	return g.service.ProjectServices(sessionID)
}
func (g *GoIDE) attachDesktop(desktop *application.App) {
	g.desktop = desktop
	g.agentReview.SetEmitter(func(event string, payload any) { desktop.Event.Emit(event, payload) })
	g.windows = codestudiowindow.New(desktop, windowchrome.IsApp(startupWindowChrome), func(windowID string) {
		g.service.ReleaseWindow(windowID)
	})
	g.attachPreviewWindows()
}
func (g *GoIDE) attachMainWindow(window *application.WebviewWindow) {
	g.mainWindow = window
	window.RegisterHook(events.Common.WindowClosing, func(event *application.WindowEvent) {
		if !g.allowAppClose.Swap(false) && g.cancelMainClose(event) {
			return
		}
		// La finestra principale si chiude davvero: le finestre Code Studio, già
		// verificate senza buffer non salvati, si chiudono con lei.
		if g.windows != nil {
			g.windows.CloseAll()
		}
		g.previewWindows.CloseAll()
	})
}

// onServiceEvent lets other backend services react to gO events (saves,
// closed sessions). Register listeners before the app starts.
func (g *GoIDE) onServiceEvent(listener func(codestudio.EventEnvelope)) {
	g.serviceListeners = append(g.serviceListeners, listener)
}

// sessionRoot resolves the project folder of an open gO session.
func (g *GoIDE) sessionRoot(sessionID string) (string, error) {
	return g.service.SessionRoot(sessionID)
}

// cancelMainClose annulla la chiusura quando restano buffer non salvati o
// processi attivi. I buffer di una finestra separata vivono solo in quella
// finestra: la si porta in primo piano perché sia lei a chiedere conferma.
func (g *GoIDE) cancelMainClose(event *application.WindowEvent) bool {
	if g.desktop == nil {
		return false
	}
	if g.windows != nil {
		if windowID, dirty, ok := g.windows.FirstDirty(); ok {
			event.Cancel()
			_ = g.windows.Focus(windowID)
			g.desktop.Event.Emit(codestudiowindow.CloseRequestedEvent, map[string]any{"windowId": windowID, "dirtyDocumentCount": dirty})
			return true
		}
	}
	dirtyCount := g.dirtyDocumentCount.Load()
	activeRuns := g.service.HasAnyActiveRuns()
	if dirtyCount == 0 && !activeRuns {
		return false
	}
	event.Cancel()
	g.desktop.Event.Emit("code-studio:close-requested", map[string]any{
		"dirtyDocumentCount": dirtyCount,
		"activeRuns":         activeRuns,
	})
	return true
}

// GetCapabilities restituisce soltanto le capacità Code Studio realmente disponibili.
func (g *GoIDE) GetCapabilities() codestudio.Capabilities {
	return g.service.GetCapabilities()
}

// SetDirtyDocumentCount sincronizza il solo conteggio dei buffer dirty per la chiusura sicura.
func (g *GoIDE) SetDirtyDocumentCount(count int) {
	if count < 0 {
		count = 0
	}
	g.dirtyDocumentCount.Store(int64(count))
}

// ConfirmAppClose conferma la chiusura dopo che il frontend ha salvato o scartato i buffer.
func (g *GoIDE) ConfirmAppClose() error {
	if g.mainWindow == nil {
		return fmt.Errorf("finestra principale non inizializzata")
	}
	g.allowAppClose.Store(true)
	g.mainWindow.Close()
	return nil
}

// ServiceShutdown rilascia processi e risorse posseduti dal servizio.
func (g *GoIDE) ServiceShutdown() error {
	if g.agentControl != nil {
		_ = g.agentControl.Close()
	}
	g.service.Shutdown()
	// Chiusura pulita: il prossimo avvio non proporrà il ripristino dopo crash.
	g.runtimeLock.Release()
	return nil
}

// CrashRecoveryStatus dice se l'avvio precedente si è chiuso in modo anomalo (heartbeat fermo).
func (g *GoIDE) CrashRecoveryStatus() codestudio.CrashStatus {
	return g.service.CrashRecoveryStatus()
}

// AcknowledgeCrash chiude la proposta di ripristino dopo la scelta dell'utente.
func (g *GoIDE) AcknowledgeCrash() {
	g.service.AcknowledgeCrash()
}
