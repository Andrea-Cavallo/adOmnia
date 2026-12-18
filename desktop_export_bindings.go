package main

import "github.com/Andrea-Cavallo/adOmnia/internal/dropfiles"

// ExportToDesktop writes an export (a collection dragged out of the window) to the user's Desktop and
// returns its path; an existing file is never overwritten.
func (a *App) ExportToDesktop(name, content string) (string, error) {
	return dropfiles.WriteToDesktop(name, content)
}
