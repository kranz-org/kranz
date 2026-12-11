//go:build unix

package shell

import "os/exec"

func Default() string             { return "sh" }
func DefaultServiceShell() string { return "/bin/bash" }
func DefaultLogShell() string     { return "/bin/sh" }

func configure(*exec.Cmd, string) {}
