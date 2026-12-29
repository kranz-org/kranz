// Package dockerengine provides a zero-dependency HTTP client for the Docker
// Engine API across local Unix sockets, OrbStack/named contexts, Windows named
// pipes, local WSL2 (via wsl.exe dial-stdio), and remote SSH hosts (via ssh
// dial-stdio).
package dockerengine

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/kranz-org/kranz/internal/config"
)

// Target identifies which Docker Engine a Client talks to. Multiple Clients can
// coexist independently for different local contexts, WSL distros, and SSH hosts.
type Target struct {
	ConnectionName string
	SSH            *config.SSHConnectionConfig
	WSL            *config.WSLConnectionConfig
	Docker         *config.DockerConnectionConfig
}

// ContainerPort represents one port mapping reported by Docker Engine.
type ContainerPort struct {
	IP          string `json:"IP,omitempty"`
	PrivatePort int    `json:"PrivatePort"`
	PublicPort  int    `json:"PublicPort,omitempty"`
	Type        string `json:"Type,omitempty"`
}

// ContainerSummary is the subset of GET /containers/json fields Kranz uses.
type ContainerSummary struct {
	ID      string            `json:"Id"`
	Names   []string          `json:"Names"`
	Image   string            `json:"Image"`
	State   string            `json:"State"`
	Status  string            `json:"Status"`
	Labels  map[string]string `json:"Labels"`
	Ports   []ContainerPort   `json:"Ports"`
	Created int64             `json:"Created"`
}

// HealthStatus extracts the health suffix from Docker's human Status string
// (e.g. "Up 5 minutes (healthy)" -> "healthy", "(unhealthy)" -> "unhealthy").
func (c ContainerSummary) HealthStatus() string {
	lower := strings.ToLower(c.Status)
	switch {
	case strings.Contains(lower, "(unhealthy)"):
		return "unhealthy"
	case strings.Contains(lower, "(healthy)"):
		return "healthy"
	case strings.Contains(lower, "(health: starting)"):
		return "starting"
	default:
		return ""
	}
}

// PublishedPorts returns sorted unique host ports published by this container.
func (c ContainerSummary) PublishedPorts() []int {
	seen := make(map[int]bool, len(c.Ports))
	ports := make([]int, 0, len(c.Ports))
	for _, p := range c.Ports {
		if p.PublicPort > 0 && !seen[p.PublicPort] {
			seen[p.PublicPort] = true
			ports = append(ports, p.PublicPort)
		}
	}
	return ports
}

// Event is one lifecycle event streamed by GET /events.
type Event struct {
	Type   string `json:"Type"`
	Action string `json:"Action"`
	Actor  struct {
		ID         string            `json:"ID"`
		Attributes map[string]string `json:"Attributes"`
	} `json:"Actor"`
	Time int64 `json:"time"`
}

// Client speaks Docker Engine HTTP API to one Target.
type Client struct {
	target    Target
	transport *http.Transport
	http      *http.Client
	stream    *http.Client

	mu               sync.Mutex
	resolvedEndpoint string
	logGroups        []*sshLogGroup
}

// NewClient creates an independent Docker Engine client for target.
func NewClient(target Target) *Client {
	c := &Client{target: target}
	c.transport = &http.Transport{
		DialContext:           c.dial,
		MaxIdleConns:          4,
		IdleConnTimeout:       45 * time.Second,
		DisableCompression:    true,
		ForceAttemptHTTP2:     false,
		ResponseHeaderTimeout: 15 * time.Second,
	}
	c.http = &http.Client{
		Transport: c.transport,
		Timeout:   20 * time.Second,
	}
	streamTransport := &http.Transport{
		DialContext:        c.dial,
		DisableCompression: true,
		ForceAttemptHTTP2:  false,
	}
	c.stream = &http.Client{
		Transport: streamTransport,
	}
	return c
}

// Close releases any idle connections held by this client.
func (c *Client) Close() {
	if c == nil {
		return
	}
	c.transport.CloseIdleConnections()
	if tr, ok := c.stream.Transport.(*http.Transport); ok {
		tr.CloseIdleConnections()
	}
	c.mu.Lock()
	groups := append([]*sshLogGroup(nil), c.logGroups...)
	c.mu.Unlock()
	for _, g := range groups {
		if g != nil && g.http != nil {
			if tr, ok := g.http.Transport.(*http.Transport); ok {
				tr.CloseIdleConnections()
			}
		}
	}
}

func (c *Client) dial(ctx context.Context, _, _ string) (net.Conn, error) {
	if c.target.SSH != nil || c.target.WSL != nil {
		cmd := config.BuildEngineDialCommand(c.target.SSH, c.target.WSL, c.target.Docker, 0)
		return dialStdioCommand(ctx, cmd)
	}
	endpoint, err := c.resolveLocalEndpoint(ctx)
	if err != nil {
		return nil, err
	}
	return dialLocalEndpoint(ctx, endpoint)
}

func (c *Client) resolveLocalEndpoint(ctx context.Context) (string, error) {
	c.mu.Lock()
	if c.resolvedEndpoint != "" {
		ep := c.resolvedEndpoint
		c.mu.Unlock()
		return ep, nil
	}
	c.mu.Unlock()

	var endpoint string
	cacheable := true
	if c.target.Docker != nil {
		if host := strings.TrimSpace(c.target.Docker.Host); host != "" {
			endpoint = host
		} else if config.IsPodman(c.target.Docker) {
			ctxName := strings.TrimSpace(c.target.Docker.Context)
			if inspected, err := inspectPodmanSocketEndpoint(ctx, ctxName); err == nil && inspected != "" {
				endpoint = inspected
			} else {
				endpoint = podmanSocketEndpoint()
				cacheable = false
			}
		} else if ctxName := strings.TrimSpace(c.target.Docker.Context); ctxName != "" {
			if inspected, err := inspectDockerContextHost(ctx, ctxName); err == nil && inspected != "" {
				endpoint = inspected
			} else {
				cacheable = false
				switch strings.ToLower(ctxName) {
				case "orbstack":
					endpoint = orbstackSocketEndpoint()
				case "colima":
					endpoint = colimaSocketEndpoint()
				case "rancher-desktop":
					endpoint = rancherDesktopSocketEndpoint()
				case "podman":
					if inspected, err := inspectPodmanSocketEndpoint(ctx, ""); err == nil && inspected != "" {
						endpoint = inspected
					} else {
						endpoint = podmanSocketEndpoint()
					}
				}
			}
		}
	}
	if endpoint == "" {
		endpoint = defaultLocalEndpoint()
	}

	if cacheable {
		c.mu.Lock()
		c.resolvedEndpoint = endpoint
		c.mu.Unlock()
	}
	return endpoint, nil
}

func inspectDockerContextHost(ctx context.Context, contextName string) (string, error) {
	inspectCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(inspectCtx, "docker", "context", "inspect", "--format", "{{.Endpoints.docker.Host}}", "--", contextName).Output()
	if err != nil {
		return "", err
	}
	return strings.Trim(strings.TrimSpace(string(out)), `'"`), nil
}

func inspectPodmanSocketEndpoint(ctx context.Context, machineName string) (string, error) {
	inspectCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	args := []string{"machine", "inspect", "--format", "{{.ConnectionInfo.PodmanSocket.Path}}"}
	if machineName != "" {
		args = append(args, "--", machineName)
	}
	if out, err := exec.CommandContext(inspectCtx, "podman", args...).Output(); err == nil {
		if path := strings.TrimSpace(string(out)); path != "" && path != "<no value>" {
			if strings.HasPrefix(path, "unix://") || strings.HasPrefix(path, "npipe://") || strings.HasPrefix(path, `\\.\pipe\`) {
				return path, nil
			}
			return "unix://" + path, nil
		}
	}
	if out, err := exec.CommandContext(inspectCtx, "podman", "info", "--format", "{{.Host.RemoteSocket.Path}}").Output(); err == nil {
		if path := strings.TrimSpace(string(out)); path != "" && path != "<no value>" {
			if strings.HasPrefix(path, "unix://") || strings.HasPrefix(path, "npipe://") || strings.HasPrefix(path, `\\.\pipe\`) {
				return path, nil
			}
			return "unix://" + path, nil
		}
	}
	return "", fmt.Errorf("podman socket not found")
}

// Ping verifies that the target Docker Engine responds on GET /_ping.
func (c *Client) Ping(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://docker/_ping", nil)
	if err != nil {
		return err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 512))
		_ = resp.Body.Close()
	}()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("docker ping failed: HTTP %d", resp.StatusCode)
	}
	return nil
}

// ListContainers calls GET /containers/json?all=true with optional Docker filters.
func (c *Client) ListContainers(ctx context.Context, filters map[string][]string) ([]ContainerSummary, error) {
	q := url.Values{}
	q.Set("all", "true")
	if len(filters) > 0 {
		raw, err := json.Marshal(filters)
		if err != nil {
			return nil, err
		}
		q.Set("filters", string(raw))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://docker/containers/json?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("docker list containers HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var list []ContainerSummary
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		return nil, fmt.Errorf("decode containers: %w", err)
	}
	return list, nil
}

// Events streams live Docker Engine events until ctx is canceled or the stream closes.
func (c *Client) Events(ctx context.Context, filters map[string][]string, onEvent func(Event)) error {
	q := url.Values{}
	if len(filters) > 0 {
		raw, err := json.Marshal(filters)
		if err != nil {
			return err
		}
		q.Set("filters", string(raw))
	}
	u := "http://docker/events"
	if encoded := q.Encode(); encoded != "" {
		u += "?" + encoded
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	resp, err := c.stream.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("docker events HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	dec := json.NewDecoder(resp.Body)
	for {
		var ev Event
		if err := dec.Decode(&ev); err != nil {
			if err == io.EOF || ctx.Err() != nil {
				return nil
			}
			return err
		}
		if onEvent != nil {
			onEvent(ev)
		}
	}
}

// LogOptions controls the first read and subsequent resumptions. With Since
// set, read all intervening records even if there are more than Tail.
type LogOptions struct {
	Tail       int
	Since      time.Time
	Timestamps bool
}

// FollowLogs streams container stdout/stderr via GET /containers/{id}/logs.
func (c *Client) FollowLogs(ctx context.Context, containerID string, tail int, onLine func(stream string, line string)) error {
	if tail < 0 {
		tail = -1
	}
	return c.FollowLogsWithOptions(ctx, containerID, LogOptions{Tail: tail}, onLine)
}

func (c *Client) FollowLogsWithOptions(ctx context.Context, containerID string, opts LogOptions, onLine func(stream string, line string)) error {
	q := url.Values{"follow": {"1"}, "stdout": {"1"}, "stderr": {"1"}}
	if opts.Timestamps {
		q.Set("timestamps", "1")
	}
	if !opts.Since.IsZero() {
		q.Set("since", fmt.Sprintf("%d.%09d", opts.Since.Unix(), opts.Since.Nanosecond()))
	} else if opts.Tail >= 0 {
		q.Set("tail", fmt.Sprint(opts.Tail))
	}
	u := fmt.Sprintf("http://docker/containers/%s/logs?%s", url.PathEscape(containerID), q.Encode())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	var resp *http.Response
	if c.target.SSH != nil {
		group, release := c.reserveLogGroup()
		defer release()
		resp, err = group.open(req)
	} else {
		resp, err = c.stream.Do(req)
	}
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("docker logs HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return demuxDockerLogStream(resp.Body, onLine)
}

// demuxDockerLogStream reads Docker's 8-byte multiplexed log frames
// ([stream, 0, 0, 0, size(uint32 BE)]) and also degrades cleanly if a
// container was started with TTY=true (unframed plain text).
func demuxDockerLogStream(r io.Reader, onLine func(stream string, line string)) error {
	br := bufio.NewReader(r)
	peek, err := br.Peek(8)
	if err != nil && len(peek) < 8 {
		if len(peek) > 0 && (peek[0] == 1 || peek[0] == 2) {
			return io.ErrUnexpectedEOF
		}
		// Short or EOF stream: read as plain lines.
		return readPlainLogLines(br, onLine)
	}
	isFramed := (peek[0] == 1 || peek[0] == 2) && peek[1] == 0 && peek[2] == 0 && peek[3] == 0
	if !isFramed {
		return readPlainLogLines(br, onLine)
	}

	const maxDockerLogFrameSize = 4 * 1024 * 1024
	var header [8]byte
	pending := map[string]string{}
	flushPending := func() {
		if onLine == nil {
			return
		}
		for _, stream := range []string{"stdout", "stderr"} {
			if rest := pending[stream]; rest != "" {
				onLine(stream, strings.TrimRight(rest, "\r"))
				delete(pending, stream)
			}
		}
	}
	for {
		if _, err := io.ReadFull(br, header[:]); err != nil {
			if err == io.EOF {
				flushPending()
				return nil
			}
			return err
		}
		stream := "stdout"
		if header[0] == 2 {
			stream = "stderr"
		}
		size := binary.BigEndian.Uint32(header[4:8])
		if size == 0 {
			continue
		}
		if size > maxDockerLogFrameSize {
			return fmt.Errorf("docker log frame size %d exceeds limit %d", size, maxDockerLogFrameSize)
		}
		payload := make([]byte, size)
		if _, err := io.ReadFull(br, payload); err != nil {
			// Never commit a timestamp from a partial frame. A subsequent
			// request can replay the full record from the previous cursor.
			return err
		}
		emitFramedChunk(stream, string(payload), pending, onLine)
	}
}

func readPlainLogLines(br *bufio.Reader, onLine func(stream string, line string)) error {
	scanner := bufio.NewScanner(br)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		if onLine != nil {
			onLine("stdout", scanner.Text())
		}
	}
	return scanner.Err()
}

func emitFramedChunk(stream, chunk string, pending map[string]string, onLine func(stream string, line string)) {
	data := pending[stream] + chunk
	for {
		idx := strings.IndexByte(data, '\n')
		if idx < 0 {
			break
		}
		if onLine != nil {
			onLine(stream, strings.TrimRight(data[:idx], "\r"))
		}
		data = data[idx+1:]
	}
	if data == "" {
		delete(pending, stream)
	} else {
		pending[stream] = data
	}
}
