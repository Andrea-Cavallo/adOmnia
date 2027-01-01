package procutil

import (
	"os"

	"golang.org/x/sys/windows"
)

// AttachParentConsole gives the command line of the desktop executable the console it was started
// from. Windows starts a windowsgui executable without one, so in cmd and PowerShell everything it
// prints would be lost. Redirected streams (pipes, files, MCP clients) stay as they are.
func AttachParentConsole() {
	noOut, noErr, noIn := missingStream(os.Stdout), missingStream(os.Stderr), missingStream(os.Stdin)
	if !noOut && !noErr && !noIn {
		return
	}
	const parentProcess = ^uintptr(0) // ATTACH_PARENT_PROCESS
	attach := windows.NewLazySystemDLL("kernel32.dll").NewProc("AttachConsole")
	if ok, _, _ := attach.Call(parentProcess); ok == 0 {
		return // started without a console (Explorer, a service): there is nowhere to print
	}
	if noOut || noErr {
		if console, err := os.OpenFile("CONOUT$", os.O_RDWR, 0); err == nil {
			if noOut {
				os.Stdout = console
			}
			if noErr {
				os.Stderr = console
			}
		}
	}
	if noIn {
		if console, err := os.OpenFile("CONIN$", os.O_RDWR, 0); err == nil {
			os.Stdin = console
		}
	}
}

func missingStream(file *os.File) bool {
	kind, err := windows.GetFileType(windows.Handle(file.Fd()))
	return err != nil || kind == windows.FILE_TYPE_UNKNOWN
}
