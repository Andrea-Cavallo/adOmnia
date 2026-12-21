//go:build windows

package process

import (
	"fmt"
	"os"
	"os/exec"
	"testing"
	"time"
)

func TestConfigureDetachedGUIKeepsWindowVisible(t *testing.T) {
	command := exec.Command("adomnia.exe")
	ConfigureDetachedGUI(command)
	if command.SysProcAttr == nil {
		t.Fatal("missing Windows process attributes")
	}
	if command.SysProcAttr.HideWindow {
		t.Fatal("desktop relaunch must not set HideWindow")
	}
	if command.SysProcAttr.CreationFlags&createNoWindow != 0 {
		t.Fatal("desktop relaunch must not set CREATE_NO_WINDOW")
	}
	want := uint32(detachedProcess | createNewProcessGroup)
	if command.SysProcAttr.CreationFlags != want {
		t.Fatalf("creation flags = %#x, want %#x", command.SysProcAttr.CreationFlags, want)
	}
}

func TestReportedProcessesExited(t *testing.T) {
	command := exec.Command("ping.exe", "-n", "30", "127.0.0.1")
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	pid := command.Process.Pid
	output := fmt.Appendf(nil, "ERROR: PID %d (child of PID %d) could not be terminated.", pid, os.Getpid())
	alive := reportedProcessesExited(output, 50*time.Millisecond)
	_ = command.Process.Kill()
	_ = command.Wait()
	if alive {
		t.Fatal("a running process must keep the failure")
	}
	if !reportedProcessesExited(output, time.Second) {
		t.Fatal("an exited process must clear the failure")
	}
	if reportedProcessesExited([]byte("access denied"), 0) {
		t.Fatal("output without process ids must keep the failure")
	}
}
