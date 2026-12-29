//go:build !windows

package dockerengine

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

func defaultLocalEndpoint() string {
	if host := strings.TrimSpace(os.Getenv("DOCKER_HOST")); host != "" {
		return host
	}
	if host := strings.TrimSpace(os.Getenv("CONTAINER_HOST")); host != "" && isLocalEndpointURL(host) {
		return host
	}
	if socketExists("/var/run/docker.sock") {
		return "unix:///var/run/docker.sock"
	}
	for _, candidate := range []string{
		orbstackSocketEndpoint(),
		colimaSocketEndpoint(),
		rancherDesktopSocketEndpoint(),
		rootlessDockerSocketEndpoint(),
		podmanSocketEndpoint(),
	} {
		if candidate != "" {
			return candidate
		}
	}
	return "unix:///var/run/docker.sock"
}

func isLocalEndpointURL(endpoint string) bool {
	return strings.HasPrefix(endpoint, "unix://") || strings.HasPrefix(endpoint, "tcp://") || strings.HasPrefix(endpoint, "/")
}

func socketExists(path string) bool {
	if path == "" {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func orbstackSocketEndpoint() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	path := filepath.Join(home, ".orbstack", "run", "docker.sock")
	if socketExists(path) {
		return "unix://" + path
	}
	return ""
}

func colimaSocketEndpoint() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	for _, rel := range []string{
		filepath.Join(".colima", "default", "docker.sock"),
		filepath.Join(".config", "colima", "default", "docker.sock"),
	} {
		path := filepath.Join(home, rel)
		if socketExists(path) {
			return "unix://" + path
		}
	}
	return ""
}

func rancherDesktopSocketEndpoint() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	path := filepath.Join(home, ".rd", "docker.sock")
	if socketExists(path) {
		return "unix://" + path
	}
	return ""
}

func rootlessDockerSocketEndpoint() string {
	if dir := strings.TrimSpace(os.Getenv("XDG_RUNTIME_DIR")); dir != "" {
		path := filepath.Join(dir, "docker.sock")
		if socketExists(path) {
			return "unix://" + path
		}
	}
	return ""
}

func podmanSocketEndpoint() string {
	if host := strings.TrimSpace(os.Getenv("CONTAINER_HOST")); host != "" && isLocalEndpointURL(host) {
		return host
	}
	if dir := strings.TrimSpace(os.Getenv("XDG_RUNTIME_DIR")); dir != "" {
		path := filepath.Join(dir, "podman", "podman.sock")
		if socketExists(path) {
			return "unix://" + path
		}
	}
	if socketExists("/run/podman/podman.sock") {
		return "unix:///run/podman/podman.sock"
	}
	if tmp := strings.TrimSpace(os.TempDir()); tmp != "" {
		if matches, err := filepath.Glob(filepath.Join(tmp, "podman", "*-api.sock")); err == nil {
			for _, m := range matches {
				if socketExists(m) {
					return "unix://" + m
				}
			}
		}
	}
	return ""
}

func dialLocalEndpoint(ctx context.Context, endpoint string) (net.Conn, error) {
	var d net.Dialer
	switch {
	case strings.HasPrefix(endpoint, "unix://"):
		path := strings.TrimPrefix(endpoint, "unix://")
		return d.DialContext(ctx, "unix", path)
	case strings.HasPrefix(endpoint, "tcp://"):
		u, err := url.Parse(endpoint)
		if err != nil || u.Host == "" {
			return nil, fmt.Errorf("invalid tcp docker endpoint")
		}
		return d.DialContext(ctx, "tcp", u.Host)
	case strings.HasPrefix(endpoint, "/"):
		return d.DialContext(ctx, "unix", endpoint)
	default:
		return nil, fmt.Errorf("unsupported docker endpoint %q on this platform", endpoint)
	}
}
