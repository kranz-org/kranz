package dockerengine

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"sync"
	"time"

	"github.com/kranz-org/kranz/internal/shell"
)

// stdioConn adapts a `docker system dial-stdio` subprocess (local, WSL, or SSH)
// to net.Conn so Go's standard net/http.Transport speaks Docker Engine HTTP API
// directly over the tunnel with zero extra dependencies.
type stdioConn struct {
	cmd    *exec.Cmd
	stdin  *os.File
	stdout *os.File
	done   chan struct{}
	once   sync.Once
}

func dialStdioCommand(ctx context.Context, command string) (net.Conn, error) {
	sh := shell.DefaultServiceShell()
	// Use Background so the connection outlives dial context; Close() kills it.
	cmd := shell.Command(sh, command)
	configureStdioProcessGroup(cmd)

	// Own the pipes via os.Pipe instead of Cmd.StdoutPipe so Close() can
	// close stdout and reap cmd.Wait() without racing with a blocked Read().
	stdinR, stdinW, err := os.Pipe()
	if err != nil {
		return nil, fmt.Errorf("dial-stdio stdin pipe: %w", err)
	}
	stdoutR, stdoutW, err := os.Pipe()
	if err != nil {
		_ = stdinR.Close()
		_ = stdinW.Close()
		return nil, fmt.Errorf("dial-stdio stdout pipe: %w", err)
	}
	cmd.Stdin = stdinR
	cmd.Stdout = stdoutW

	if err := cmd.Start(); err != nil {
		_ = stdinR.Close()
		_ = stdinW.Close()
		_ = stdoutR.Close()
		_ = stdoutW.Close()
		return nil, fmt.Errorf("start dial-stdio: %w", err)
	}
	_ = stdinR.Close()
	_ = stdoutW.Close()

	done := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(done)
	}()

	conn := &stdioConn{cmd: cmd, stdin: stdinW, stdout: stdoutR, done: done}
	if ctx != nil && ctx.Err() != nil {
		_ = conn.Close()
		return nil, ctx.Err()
	}
	return conn, nil
}

func (c *stdioConn) Read(p []byte) (int, error)  { return c.stdout.Read(p) }
func (c *stdioConn) Write(p []byte) (int, error) { return c.stdin.Write(p) }

func (c *stdioConn) Close() error {
	c.once.Do(func() {
		_ = c.stdin.Close()
		_ = c.stdout.Close()
		killStdioProcessGroup(c.cmd)
		if c.done != nil {
			<-c.done
		}
	})
	return nil
}

type dummyAddr string

func (a dummyAddr) Network() string { return "stdio" }
func (a dummyAddr) String() string  { return string(a) }

func (c *stdioConn) LocalAddr() net.Addr              { return dummyAddr("local") }
func (c *stdioConn) RemoteAddr() net.Addr             { return dummyAddr("docker-dial-stdio") }
func (c *stdioConn) SetDeadline(time.Time) error      { return nil }
func (c *stdioConn) SetReadDeadline(time.Time) error  { return nil }
func (c *stdioConn) SetWriteDeadline(time.Time) error { return nil }
