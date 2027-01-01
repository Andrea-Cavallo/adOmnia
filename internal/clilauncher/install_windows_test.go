package clilauncher

import (
	"strings"
	"testing"
)

func TestCmdLauncher(t *testing.T) {
	home := `C:\Users\Nicolò`
	got, err := cmdLauncher(home+`\100% apps\adomnia-1.0.0.exe`, home)
	if err != nil || !strings.Contains(got, "\r\n\"%USERPROFILE%\\100%% apps\\adomnia-1.0.0.exe\" %*\r\n") || !strings.Contains(got, marker) {
		t.Errorf("launcher = %q, %v", got, err)
	}
	if got, err = cmdLauncher(`C:\Users\NicolòX\adomnia.exe`, `C:\Users\Nicol`); err == nil {
		t.Errorf("a path cmd cannot read was accepted: %q", got)
	}
}

func TestShellLauncherHoldsThePath(t *testing.T) {
	if got := shellLauncher(`C:\it's\adomnia.exe`); !strings.Contains(got, "\ninstalled='C:/it'\\''s/adomnia.exe'\n") || !strings.Contains(got, marker) {
		t.Error("the path is not in the launcher")
	}
}
