//go:build windows

package main

import (
	"os"
	"os/exec"
)

func prepareCommand(cmd *exec.Cmd) {
	// Windows has no POSIX process groups; CommandContext cancellation kills the process.
}

func cancelProcess(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return os.ErrProcessDone
	}
	return cmd.Process.Kill()
}
