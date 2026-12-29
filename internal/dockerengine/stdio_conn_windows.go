//go:build windows

package dockerengine

import "os/exec"

func configureStdioProcessGroup(*exec.Cmd) {}

func killStdioProcessGroup(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = cmd.Process.Kill()
}
