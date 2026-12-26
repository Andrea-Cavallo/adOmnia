//go:build linux && gtk3

package nativewindow

import "github.com/wailsapp/wails/v3/pkg/application"

// OpenShell always refuses on the GTK3 build: the classic window stays the main one.
func (o *Opener) OpenShell(ShellOptions) (*application.WebviewWindow, error) {
	return nil, o.ready()
}
