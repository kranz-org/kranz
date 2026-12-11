package main

import (
	"os"
	"syscall"
)

func reraiseDefaultSignal(sig syscall.Signal) error {
	os.Exit(128 + int(sig))
	return nil
}

func attachTerminationSignals() []os.Signal {
	return []os.Signal{os.Interrupt, syscall.SIGTERM}
}
