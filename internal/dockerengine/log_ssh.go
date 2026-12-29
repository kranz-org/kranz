package dockerengine

import (
	"context"
	"net"
	"net/http"
	"time"

	"github.com/kranz-org/kranz/internal/config"
)

// Keep a bounded number of long-lived channels per SSH master. A busy stack
// must not consume the channels used by events, probes or Compose commands.
const logsPerSSHMaster = 6

type sshLogGroup struct {
	active  int // guarded by Client.mu
	opening chan struct{}
	http    *http.Client
}

func (c *Client) reserveLogGroup() (*sshLogGroup, func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var group *sshLogGroup
	for _, g := range c.logGroups {
		if g.active < logsPerSSHMaster {
			group = g
			break
		}
	}
	if group == nil {
		command := config.BuildEngineDialCommand(c.target.SSH, c.target.WSL, c.target.Docker, len(c.logGroups)+1)
		group = &sshLogGroup{opening: make(chan struct{}, 1), http: &http.Client{Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return dialStdioCommand(ctx, command)
			},
			DisableKeepAlives:     true,
			DisableCompression:    true,
			ResponseHeaderTimeout: 15 * time.Second,
		}}}
		c.logGroups = append(c.logGroups, group)
	}
	group.active++
	return group, func() {
		c.mu.Lock()
		group.active--
		c.mu.Unlock()
	}
}

// Serialize only the handshake so simultaneous cold starts reuse the first
// ControlMaster instead of racing to create independent SSH connections.
func (g *sshLogGroup) open(req *http.Request) (*http.Response, error) {
	select {
	case <-req.Context().Done():
		return nil, req.Context().Err()
	case g.opening <- struct{}{}:
		defer func() { <-g.opening }()
		return g.http.Do(req)
	}
}
