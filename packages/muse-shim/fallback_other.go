//go:build !windows

package main

import "os/exec"

// The official muse chain is Windows-only (cmd.exe + PowerShell), so off
// Windows there is no terminal fallback to delegate to: run() lands in
// fallbackPS, which fails loudly if pwsh is absent. These stubs keep the
// cross-platform build and tests green without faking a Windows chain.
func terminalCmdLine(cmdExe, cmdPath string, args []string) string { return "" }

func setRawCmdLine(cmd *exec.Cmd, cmdExe, cmdPath string, args []string) {}
