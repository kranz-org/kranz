//go:build windows

package dockerengine

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"

	"github.com/Microsoft/go-winio"
)

func defaultLocalEndpoint() string {
	if host := strings.TrimSpace(os.Getenv("DOCKER_HOST")); host != "" {
		return host
	}
	if host := strings.TrimSpace(os.Getenv("CONTAINER_HOST")); host != "" {
		return host
	}
	return `npipe:////./pipe/docker_engine`
}

func orbstackSocketEndpoint() string       { return "" }
func colimaSocketEndpoint() string         { return "" }
func rancherDesktopSocketEndpoint() string { return "" }
func podmanSocketEndpoint() string {
	if host := strings.TrimSpace(os.Getenv("CONTAINER_HOST")); host != "" {
		return host
	}
	return ""
}

func dialLocalEndpoint(ctx context.Context, endpoint string) (net.Conn, error) {
	switch {
	case strings.HasPrefix(endpoint, "npipe://"):
		pipePath := strings.TrimPrefix(endpoint, "npipe://")
		pipePath = strings.ReplaceAll(pipePath, "/", `\`)
		return winio.DialPipeContext(ctx, pipePath)
	case strings.HasPrefix(endpoint, `\\.\pipe\`):
		return winio.DialPipeContext(ctx, endpoint)
	case strings.HasPrefix(endpoint, "tcp://"):
		u, err := url.Parse(endpoint)
		if err != nil || u.Host == "" {
			return nil, fmt.Errorf("invalid tcp docker endpoint")
		}
		var d net.Dialer
		return d.DialContext(ctx, "tcp", u.Host)
	default:
		return nil, fmt.Errorf("unsupported docker endpoint %q on Windows", endpoint)
	}
}
