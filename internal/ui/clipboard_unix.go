//go:build !windows

package ui

import "io"

func writeClipboard(writer io.Writer, payload string) error {
	return writeOSCClipboard(writer, payload)
}
