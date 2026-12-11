//go:build !darwin && !linux && !windows

package ui

func detectSystemDarkMode() (dark, available bool) { return false, false }
