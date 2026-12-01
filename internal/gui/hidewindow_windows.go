package gui

import (
	"os/exec"
	"syscall"
)

// relaunchLater starts exe again in a moment, from a hidden console, once
// this Linkcord has closed. The command line is given as it is: Go's
// quoting of the arguments is not what cmd.exe reads.
func relaunchLater(exe string) error {
	cmd := exec.Command("cmd.exe")
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x08000000, // CREATE_NO_WINDOW
		CmdLine:       `cmd.exe /c ping -n 3 127.0.0.1 >nul & start "" "` + exe + `"`,
	}
	return cmd.Start()
}
