//go:build windows

package main

import (
	"os"
	"os/exec"
)

func prepareCommand(cmd *exec.Cmd) {}

func cancelProcess(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return os.ErrProcessDone
	}
	return cmd.Process.Kill()
}
