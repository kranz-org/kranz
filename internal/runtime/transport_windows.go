//go:build windows

package runtime

import (
	"context"
	"fmt"
	"net"
	"os"
	"time"

	"github.com/kranz-org/kranz/internal/winipc"
)

// NewSocketDir creates temporary runtime storage and a private pipe name.
func NewSocketDir() (dir, endpoint string, cleanup func(), err error) {
	endpoint, err = winipc.RandomEndpoint("test")
	if err != nil {
		return "", "", nil, err
	}
	dir, err = os.MkdirTemp("", "kranz-runtime-*")
	if err != nil {
		return "", "", nil, fmt.Errorf("create runtime directory: %w", err)
	}
	cleanup = func() { _ = os.RemoveAll(dir) }
	if err := ensureOwnedDirectory(dir); err != nil {
		cleanup()
		return "", "", nil, fmt.Errorf("restrict runtime directory: %w", err)
	}
	return dir, endpoint, cleanup, nil
}

func listenEndpoint(endpoint string) (net.Listener, error) {
	return winipc.Listen(endpoint)
}

func dialEndpoint(ctx context.Context, endpoint string) (net.Conn, error) {
	return winipc.DialContext(ctx, endpoint)
}

func dialEndpointTimeout(endpoint string, timeout time.Duration) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return dialEndpoint(ctx, endpoint)
}

func cleanupEndpoint(string) {}

func sessionEndpoint(_ string, id string) (string, error) { return winipc.Endpoint(id) }
