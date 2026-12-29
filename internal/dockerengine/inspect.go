package dockerengine

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ContainerDetails contains only the runtime fields needed by the monitor.
type ContainerDetails struct {
	ID           string
	Image        string
	RestartCount int
	Status       string
	StartedAt    time.Time
	Health       string
	Ports        []ContainerPort
}

func (c *Client) InspectContainer(ctx context.Context, id string) (ContainerDetails, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://docker/containers/"+url.PathEscape(id)+"/json", nil)
	if err != nil {
		return ContainerDetails{}, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return ContainerDetails{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 512))
		return ContainerDetails{}, fmt.Errorf("docker inspect HTTP %d", resp.StatusCode)
	}
	var data struct {
		ID           string
		Config       struct{ Image string }
		RestartCount int
		State        struct {
			Status    string
			StartedAt time.Time
			Health    struct{ Status string }
		}
		NetworkSettings struct {
			Ports map[string][]struct{ HostIP, HostPort string }
		}
	}
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return ContainerDetails{}, fmt.Errorf("decode inspect: %w", err)
	}
	if data.State.Status == "" {
		return ContainerDetails{}, fmt.Errorf("docker inspect missing container state")
	}
	d := ContainerDetails{ID: data.ID, Image: data.Config.Image, RestartCount: data.RestartCount, Status: data.State.Status, StartedAt: data.State.StartedAt, Health: data.State.Health.Status}
	for key, bindings := range data.NetworkSettings.Ports {
		port, protocol, ok := strings.Cut(key, "/")
		number, err := strconv.Atoi(port)
		if err != nil || !ok {
			continue
		}
		p := ContainerPort{PrivatePort: number, Type: protocol}
		if len(bindings) == 0 {
			d.Ports = append(d.Ports, p)
		}
		for _, binding := range bindings {
			p.IP = binding.HostIP
			p.PublicPort, err = strconv.Atoi(binding.HostPort)
			if err == nil {
				d.Ports = append(d.Ports, p)
			}
		}
	}
	sort.Slice(d.Ports, func(i, j int) bool {
		a, b := d.Ports[i], d.Ports[j]
		if a.PrivatePort != b.PrivatePort {
			return a.PrivatePort < b.PrivatePort
		}
		if a.Type != b.Type {
			return a.Type < b.Type
		}
		if a.PublicPort != b.PublicPort {
			return a.PublicPort < b.PublicPort
		}
		return a.IP < b.IP
	})
	return d, nil
}
