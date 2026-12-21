//go:build windows

package process

import (
	"os"
	"os/exec"
	"testing"
)

func TestCovProcessWindowsHelpers(t *testing.T) {
	if shell, args := DefaultShell(); shell == "" || len(args) != 0 {
		t.Fatalf("DefaultShell = %q %v", shell, args)
	}
	t.Setenv("COMSPEC", `C:\Windows\System32\cmd.exe`)
	if shell, _ := DefaultShell(); shell != `C:\Windows\System32\cmd.exe` {
		t.Fatalf("DefaultShell with COMSPEC = %q", shell)
	}
	if err := TerminateTree(nil); err != nil {
		t.Fatalf("TerminateTree(nil) = %v", err)
	}
	if err := TerminateTree(&exec.Cmd{}); err != nil {
		t.Fatalf("TerminateTree without Process = %v", err)
	}
	if err := TerminateTreeByPID(0); err != nil {
		t.Fatalf("TerminateTreeByPID(0) = %v", err)
	}
	if err := TerminateTreeByPID(-5); err != nil {
		t.Fatalf("TerminateTreeByPID(-5) = %v", err)
	}
	command := exec.Command(os.Args[0], "-test.run=^$")
	Configure(command, false)
	if command.SysProcAttr == nil {
		t.Fatal("Configure must set SysProcAttr")
	}
	detached := exec.Command(os.Args[0], "-test.run=^$")
	ConfigureDetachedGUI(detached)
	if detached.SysProcAttr == nil || detached.SysProcAttr.CreationFlags == 0 {
		t.Fatal("ConfigureDetachedGUI must set SysProcAttr")
	}
}
