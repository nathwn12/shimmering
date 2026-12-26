//go:build windows

package main

import (
	"os/exec"
	"strings"
	"syscall"
)

// terminalCmdLine builds the cmd.exe command line that runs muse.cmd with
// args. The path is always quoted and /s makes cmd strip the outer quote
// pair, so install paths containing spaces work with quoted arguments too.
func terminalCmdLine(cmdExe, cmdPath string, args []string) string {
	parts := make([]string, 0, len(args)+1)
	parts = append(parts, "\""+cmdPath+"\"")
	for _, a := range args {
		parts = append(parts, syscall.EscapeArg(a))
	}
	return "\"" + cmdExe + "\" /s /c \"" + strings.Join(parts, " ") + "\""
}

func setRawCmdLine(cmd *exec.Cmd, cmdExe, cmdPath string, args []string) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: terminalCmdLine(cmdExe, cmdPath, args)}
}
