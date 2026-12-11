//go:build windows

package main

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"sync"
	"time"

	"github.com/kranz-org/kranz/internal/winipc"
	"golang.org/x/sys/windows"
)

const backgroundReadyPipe = "KRANZ_READY_PIPE"

func prepareBackgroundReadiness(cmd *exec.Cmd) (io.ReadCloser, func(), error) {
	endpoint, err := winipc.RandomEndpoint("ready")
	if err != nil {
		return nil, nil, err
	}
	listener, err := winipc.Listen(endpoint)
	if err != nil {
		return nil, nil, err
	}
	if cmd.Env == nil {
		cmd.Env = os.Environ()
	}
	cmd.Env = append(cmd.Env, backgroundReadyPipe+"="+endpoint)
	return &backgroundPipeReader{listener: listener}, func() {}, nil
}

func openBackgroundReadinessWriter() (io.WriteCloser, error) {
	endpoint := os.Getenv(backgroundReadyPipe)
	if endpoint == "" {
		return nil, errors.New("background readiness pipe is missing")
	}
	_ = os.Unsetenv(backgroundReadyPipe)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return winipc.DialContext(ctx, endpoint)
}

func terminateBackgroundChild(process *os.Process) error { return process.Kill() }

type backgroundPipeReader struct {
	listener net.Listener
	mu       sync.Mutex
	conn     net.Conn
	closed   bool
}

func (r *backgroundPipeReader) Read(buffer []byte) (int, error) {
	r.mu.Lock()
	conn, closed := r.conn, r.closed
	r.mu.Unlock()
	if closed {
		return 0, net.ErrClosed
	}
	if conn == nil {
		var err error
		conn, err = r.listener.Accept()
		if err != nil {
			return 0, err
		}
		_ = r.listener.Close()
		r.mu.Lock()
		if r.closed {
			r.mu.Unlock()
			_ = conn.Close()
			return 0, net.ErrClosed
		}
		r.conn = conn
		r.mu.Unlock()
	}
	return conn.Read(buffer)
}

func (r *backgroundPipeReader) Close() error {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return nil
	}
	r.closed = true
	conn := r.conn
	r.mu.Unlock()
	err := r.listener.Close()
	if conn != nil {
		err = errors.Join(err, conn.Close())
	}
	return err
}

func watchBackgroundReadiness(process *os.Process, ready io.ReadCloser) func() {
	reader := ready.(*backgroundPipeReader)
	done := make(chan struct{})
	go func() {
		err := process.WithHandle(func(handle uintptr) {
			for {
				select {
				case <-done:
					return
				default:
				}
				result, err := windows.WaitForSingleObject(windows.Handle(handle), 50)
				if err != nil || result != uint32(windows.WAIT_TIMEOUT) {
					_ = reader.listener.Close()
					return
				}
			}
		})
		if err != nil {
			_ = reader.listener.Close()
		}
	}()
	return func() { close(done) }
}
