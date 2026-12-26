package main

import "github.com/Andrea-Cavallo/adOmnia/internal/nativewindow"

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
