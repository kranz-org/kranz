//go:build !darwin && !linux && !windows

package main

import "syscall"

func backgroundProcessAttributes() *syscall.SysProcAttr { return &syscall.SysProcAttr{} }
