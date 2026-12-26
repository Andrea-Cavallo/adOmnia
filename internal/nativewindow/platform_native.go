//go:build !(linux && gtk3)

package nativewindow

import (
	"fmt"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/fluidui/window"

	"github.com/Andrea-Cavallo/adOmnia/internal/fluidlog"
)

const platformSupported = true

const platformReason = ""

const (
	logViewerWidth     = 1100
	logViewerHeight    = 720
	logViewerMinWidth  = 640
	logViewerMinHeight = 360
)

// OpenLogViewer indexes path and shows it in a native Log Viewer window.
func (o *Opener) OpenLogViewer(path string) error {
	if err := o.ready(); err != nil {
		return err
	}
	viewer, err := fluidlog.Open(path)
	if err != nil {
		return err
	}
	native, err := window.Content(viewer.Content).NewWindow(o.app, application.WebviewWindowOptions{
		Title:     viewer.Title(),
		Width:     logViewerWidth,
		Height:    logViewerHeight,
		MinWidth:  logViewerMinWidth,
		MinHeight: logViewerMinHeight,
	})
	if err != nil {
		viewer.Close()
		return fmt.Errorf("cannot open the native Log Viewer: %w", err)
	}
	native.OnWindowEvent(events.Common.WindowClosing, func(*application.WindowEvent) { viewer.Close() })
	viewer.Start()
	native.Show()
	return nil
}
