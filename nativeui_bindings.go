package main

import (
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/Andrea-Cavallo/adOmnia/internal/devlog"
	"github.com/Andrea-Cavallo/adOmnia/internal/nativewindow"
	"github.com/Andrea-Cavallo/adOmnia/internal/themes"
)

// NativeUIStatus says whether the experimental native (FluidUI) modules can
// open on this build, so the UI offers them only where they work (#421).
func (a *App) NativeUIStatus() nativewindow.Status {
	return nativewindow.Available()
}

// OpenNativeLogViewer opens path in the native GPU-drawn Log Viewer window.
// The WebView Log Inspector stays the default and the fallback.
func (a *App) OpenNativeLogViewer(path string) error {
	return a.nativeWindows.OpenLogViewer(path)
}

// startNativeShell makes the FluidUI shell the main window once the services
// have started (the theme lives in local storage). If it cannot open, the
// classic web window comes back, so the user is never left without one.
func (a *App) startNativeShell(themeManager *themes.ThemeManager) {
	a.desktop.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		a.openNativeShell(themeManager)
	})
}

func (a *App) openNativeShell(themeManager *themes.ThemeManager) {
	themeID, err := themeManager.GetActiveThemeID()
	if err != nil || themeID == "" {
		themeID = "builtin-dark"
	}
	shell, err := a.nativeWindows.OpenShell(nativewindow.ShellOptions{Panels: a.panelWindows, Classic: a.mainWindow, ThemeID: themeID})
	if err != nil {
		devlog.Err("NativeShell", "native shell unavailable, showing the classic window", err, nil)
		a.attachPanelWindowsToMain(a.mainWindow)
		a.mainWindow.Show()
		return
	}
	a.shellWindow = shell
}

// focusPrimaryWindow brings the main window forward: the shell when it runs,
// otherwise the classic window.
func (a *App) focusPrimaryWindow() {
	window := a.shellWindow
	if window == nil {
		window = a.mainWindow
	}
	if window == nil {
		return
	}
	window.Restore()
	window.Focus()
}
