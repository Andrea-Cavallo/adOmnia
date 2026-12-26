//go:build !(linux && gtk3)

package nativewindow

import (
	"errors"
	"strings"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/fluidui/window"

	"github.com/Andrea-Cavallo/adOmnia/internal/nativeshell"
)

const (
	shellWidth     = 1400
	shellHeight    = 900
	shellMinWidth  = 900
	shellMinHeight = 600
	shellTitle     = "adOmnia"
	logFileFilter  = "*.log;*.txt;*.json;*.jsonl;*.out"
)

// OpenShell opens the native main window. Closing it quits the application;
// closing the classic window only hides it.
func (o *Opener) OpenShell(options ShellOptions) (*application.WebviewWindow, error) {
	if err := o.ready(); err != nil {
		return nil, err
	}
	if options.Panels == nil || options.Classic == nil {
		return nil, errors.New("the native shell needs the panel windows and the classic window")
	}
	host := &shellHost{app: o.app, panels: options.Panels, classic: options.Classic}
	var (
		mu    sync.Mutex
		shell *nativeshell.Shell
	)
	content := window.Retained(func() (*window.View, error) {
		built, err := nativeshell.New(host)
		if err != nil {
			return nil, err
		}
		mu.Lock()
		shell = built
		mu.Unlock()
		return &window.View{UI: built.UI(), Theme: nativeshell.Theme(options.ThemeID)}, nil
	})
	native, err := content.NewWindow(o.app, application.WebviewWindowOptions{
		Name: "native-shell", Title: shellTitle,
		Width: shellWidth, Height: shellHeight, MinWidth: shellMinWidth, MinHeight: shellMinHeight,
	})
	if err != nil {
		return nil, err
	}
	options.Classic.RegisterHook(events.Common.WindowClosing, func(event *application.WindowEvent) {
		event.Cancel()
		options.Classic.Hide()
	})
	native.RegisterHook(events.Common.WindowClosing, func(*application.WindowEvent) {
		mu.Lock()
		current := shell
		mu.Unlock()
		if current != nil {
			current.Close()
		}
		o.app.Quit()
	})
	native.Show()
	return native, nil
}

// shellHost is nativeshell.Host on the real desktop.
type shellHost struct {
	app     *application.App
	panels  PanelOpener
	classic *application.WebviewWindow
}

func (h *shellHost) OpenWebModule(id, title string) error { return h.panels.Open(id, title) }

func (h *shellHost) OpenClassic() error {
	h.classic.Show()
	h.classic.Restore()
	h.classic.Focus()
	return nil
}

func (h *shellHost) PickLogFile() (string, error) {
	path, err := h.app.Dialog.OpenFile().
		CanChooseFiles(true).CanChooseDirectories(false).
		SetTitle("Open a log file").
		AddFilter("Log files", logFileFilter).
		PromptForSingleSelection()
	return strings.TrimSpace(path), err
}
