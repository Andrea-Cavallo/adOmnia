//go:build !windows

package procutil

// AttachParentConsole does nothing here: only Windows separates desktop and console executables.
func AttachParentConsole() {}
