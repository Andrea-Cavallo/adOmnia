package sshcore

import (
	"os/exec"

	"github.com/Andrea-Cavallo/adOmnia/internal/procutil"
)

func shellCommand(line string) *exec.Cmd {
	cmd := procutil.Command("cmd.exe")
	procutil.ConfigureChild(cmd)
	cmd.SysProcAttr.CmdLine = `cmd.exe /d /s /c "` + line + `"` // cmd does not follow the usual quoting rules
	return cmd
}
