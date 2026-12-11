//go:build unix

package main

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"syscall"
)

func prepareBackgroundReadiness(cmd *exec.Cmd) (io.ReadCloser, func(), error) {
	reader, writer, err := os.Pipe()
	if err != nil {
		return nil, nil, err
	}
	cmd.ExtraFiles = []*os.File{writer}
	return reader, func() { _ = writer.Close() }, nil
}

func openBackgroundReadinessWriter() (io.WriteCloser, error) {
	writer := os.NewFile(3, "kranz-readiness")
	if writer == nil {
		return nil, errors.New("background readiness descriptor is missing")
	}
	syscall.CloseOnExec(3)
	return writer, nil
}

func terminateBackgroundChild(process *os.Process) error { return process.Signal(syscall.SIGTERM) }

func watchBackgroundReadiness(*os.Process, io.ReadCloser) func() {
	return func() {} // Closing the child descriptor already unblocks the reader.
}
