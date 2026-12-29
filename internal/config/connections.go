package config

import (
	"encoding/base64"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
)

// hostGOOS is swappable in tests to verify Windows vs Unix command generation.
var hostGOOS = runtime.GOOS

const (
	DefaultSSHConnectTimeout = 10 * time.Second
	DefaultComposeCommand    = "docker compose"
	DefaultComposeStartTime  = 5 * time.Minute
	DefaultComposeStopTime   = 2 * time.Minute
	DefaultComposeInterval   = 10 * time.Second
	DefaultComposeStoppedInt = 30 * time.Second
)

// Connection describes an external or remote target (Docker engine, local WSL2,
// SSH host, or a combination).
type Connection struct {
	SSH    *SSHConnectionConfig    `yaml:"ssh,omitempty"`
	WSL    *WSLConnectionConfig    `yaml:"wsl,omitempty"`
	Docker *DockerConnectionConfig `yaml:"docker,omitempty"`
}

// WSLConnectionConfig targets a local WSL2 distribution when Kranz runs on Windows.
type WSLConnectionConfig struct {
	Distro string `yaml:"distro,omitempty"`
	User   string `yaml:"user,omitempty"`
}

// SSHConnectionConfig configures SSH access to a remote host or WSL2 environment.
type SSHConnectionConfig struct {
	Host           string        `yaml:"host"`
	User           string        `yaml:"user,omitempty"`
	Port           int           `yaml:"port,omitempty"`
	ConnectTimeout time.Duration `yaml:"connect_timeout,omitempty"`
	WSL            string        `yaml:"wsl,omitempty"`
	Options        []string      `yaml:"options,omitempty"`
}

// DockerConnectionConfig selects a local or named Docker/Podman context, host, or engine.
type DockerConnectionConfig struct {
	Engine  string `yaml:"engine,omitempty"`
	Context string `yaml:"context,omitempty"`
	Host    string `yaml:"host,omitempty"`
}

// IsPodman reports whether dockerCfg explicitly targets the Podman CLI/engine.
func IsPodman(dockerCfg *DockerConnectionConfig) bool {
	return dockerCfg != nil && strings.EqualFold(strings.TrimSpace(dockerCfg.Engine), "podman")
}

// DockerBinary returns the container CLI binary ("podman" or "docker") for dockerCfg.
func DockerBinary(dockerCfg *DockerConnectionConfig) string {
	if IsPodman(dockerCfg) {
		return "podman"
	}
	return "docker"
}

// ComposeStack declares a Docker Compose stack (local or remote over SSH) as a
// first-class source of Kranz services.
type ComposeStack struct {
	Description     string        `yaml:"description,omitempty"`
	Connection      string        `yaml:"connection,omitempty"`
	Dir             string        `yaml:"dir"`
	Files           []string      `yaml:"files,omitempty"`
	Project         string        `yaml:"project,omitempty"`
	Command         string        `yaml:"command,omitempty"`
	Services        []string      `yaml:"services,omitempty"`
	Mode            string        `yaml:"mode,omitempty"`
	Tags            []string      `yaml:"tags,omitempty"`
	StopMode        string        `yaml:"stop_mode,omitempty"`
	StopOnExit      *bool         `yaml:"stop_on_exit,omitempty"`
	StatusInterval  time.Duration `yaml:"status_interval,omitempty"`
	StoppedInterval time.Duration `yaml:"stopped_interval,omitempty"`
	StartTimeout    time.Duration `yaml:"start_timeout,omitempty"`
	StopTimeout     time.Duration `yaml:"stop_timeout,omitempty"`
	Logs            *bool         `yaml:"logs,omitempty"`
	Forward         []string      `yaml:"forward,omitempty"`
	Disabled        bool          `yaml:"disabled,omitempty"`
}

// ServiceDockerConfig connects one Kranz service directly to a Docker/Podman container,
// a single service in a Compose project, or an exec command inside a running container.
type ServiceDockerConfig struct {
	Container  string   `yaml:"container,omitempty"`
	ComposeDir string   `yaml:"compose_dir,omitempty"`
	Files      []string `yaml:"files,omitempty"`
	Project    string   `yaml:"project,omitempty"`
	Service    string   `yaml:"service,omitempty"`
	Command    string   `yaml:"command,omitempty"`
	StopMode   string   `yaml:"stop_mode,omitempty"`
	User       string   `yaml:"user,omitempty"`
	Workdir    string   `yaml:"workdir,omitempty"`
}

// ContainerRuntimeSpec retains the target of a standalone Docker container
// after its declarative configuration has been expanded into lifecycle commands.
type ContainerRuntimeSpec struct {
	Container      string
	ConnectionName string
	SSH            *SSHConnectionConfig
	WSL            *WSLConnectionConfig
	Docker         *DockerConnectionConfig
}

// ForwardRuntimeSpec retains the SSH target and local->remote mappings of an
// expanded port-forwarding service so TUI, CLI, and MCP can display forwards
// explicitly instead of plain local port numbers.
type ForwardRuntimeSpec struct {
	ConnectionName string
	SSH            *SSHConnectionConfig
	Forwards       []ForwardSpec
}

// RemoteRuntimeSpec retains the target environment of a command service running
// over SSH, inside WSL2, or inside a container via docker/podman exec.
type RemoteRuntimeSpec struct {
	ConnectionName string
	SSH            *SSHConnectionConfig
	WSL            *WSLConnectionConfig
	Docker         *DockerConnectionConfig
	Container      string
}

// Display returns a compact human-readable representation of a port forward.
func (f ForwardSpec) Display() string {
	if f.BindAddress == "127.0.0.1" && f.RemoteHost == "127.0.0.1" {
		return fmt.Sprintf(":%d→:%d", f.LocalPort, f.RemotePort)
	}
	if f.BindAddress == "127.0.0.1" {
		return fmt.Sprintf(":%d→%s:%d", f.LocalPort, f.RemoteHost, f.RemotePort)
	}
	return fmt.Sprintf("%s:%d→%s:%d", f.BindAddress, f.LocalPort, f.RemoteHost, f.RemotePort)
}

// ComposeRuntimeSpec holds normalized runtime metadata attached to services
// backed by a Docker Compose project so Manager can batch status polling,
// start/stop operations, and multiplexed log streaming.
type ComposeRuntimeSpec struct {
	StackName       string
	ConnectionName  string
	SSH             *SSHConnectionConfig
	WSL             *WSLConnectionConfig
	Docker          *DockerConnectionConfig
	Dir             string
	Files           []string
	Project         string
	Command         string
	ServiceName     string
	StackServices   []string
	StopMode        string
	StatusInterval  time.Duration
	StoppedInterval time.Duration
	StartTimeout    time.Duration
	StopTimeout     time.Duration
	LogsEnabled     bool
	IsStackRow      bool
}

// ProjectKey uniquely identifies the underlying Compose project on its target
// connection so status polling can be shared across all services in that project.
func (s *ComposeRuntimeSpec) ProjectKey() string {
	if s == nil {
		return ""
	}
	return strings.Join([]string{
		s.ConnectionName,
		s.Dir,
		s.Project,
		s.Command,
		strings.Join(s.Files, ","),
	}, "\x00")
}

// StackKey uniquely identifies one configured Compose stack for batched start/stop
// and log streaming.
func (s *ComposeRuntimeSpec) StackKey() string {
	if s == nil {
		return ""
	}
	return s.StackName + "\x00" + s.ProjectKey()
}

// ForwardSpec is a parsed SSH local port forward definition (-L).
type ForwardSpec struct {
	BindAddress string
	LocalPort   int
	RemoteHost  string
	RemotePort  int
}

// SSHArg returns the OpenSSH -L argument string.
func (f ForwardSpec) SSHArg() string {
	return fmt.Sprintf("%s:%d:%s:%d", f.BindAddress, f.LocalPort, f.RemoteHost, f.RemotePort)
}

// ParseForwardSpec parses "local:remote", "local:remoteHost:remotePort", or
// "bindAddr:local:remoteHost:remotePort".
func ParseForwardSpec(raw string) (ForwardSpec, error) {
	spec := strings.TrimSpace(raw)
	if spec == "" {
		return ForwardSpec{}, fmt.Errorf("forward specification cannot be empty")
	}
	parts := strings.Split(spec, ":")
	switch len(parts) {
	case 2:
		localPort, err := parsePortNumber(parts[0])
		if err != nil {
			return ForwardSpec{}, fmt.Errorf("forward %q: invalid local port: %w", raw, err)
		}
		remotePort, err := parsePortNumber(parts[1])
		if err != nil {
			return ForwardSpec{}, fmt.Errorf("forward %q: invalid remote port: %w", raw, err)
		}
		return ForwardSpec{
			BindAddress: "127.0.0.1",
			LocalPort:   localPort,
			RemoteHost:  "127.0.0.1",
			RemotePort:  remotePort,
		}, nil
	case 3:
		localPort, err := parsePortNumber(parts[0])
		if err != nil {
			return ForwardSpec{}, fmt.Errorf("forward %q: invalid local port: %w", raw, err)
		}
		remoteHost := strings.TrimSpace(parts[1])
		if remoteHost == "" {
			return ForwardSpec{}, fmt.Errorf("forward %q: remote host cannot be empty", raw)
		}
		remotePort, err := parsePortNumber(parts[2])
		if err != nil {
			return ForwardSpec{}, fmt.Errorf("forward %q: invalid remote port: %w", raw, err)
		}
		return ForwardSpec{
			BindAddress: "127.0.0.1",
			LocalPort:   localPort,
			RemoteHost:  remoteHost,
			RemotePort:  remotePort,
		}, nil
	case 4:
		bindAddr := strings.TrimSpace(parts[0])
		if bindAddr == "" {
			bindAddr = "127.0.0.1"
		}
		if bindAddr != "localhost" && net.ParseIP(bindAddr) == nil {
			return ForwardSpec{}, fmt.Errorf("forward %q: invalid bind address %q", raw, bindAddr)
		}
		localPort, err := parsePortNumber(parts[1])
		if err != nil {
			return ForwardSpec{}, fmt.Errorf("forward %q: invalid local port: %w", raw, err)
		}
		remoteHost := strings.TrimSpace(parts[2])
		if remoteHost == "" {
			return ForwardSpec{}, fmt.Errorf("forward %q: remote host cannot be empty", raw)
		}
		remotePort, err := parsePortNumber(parts[3])
		if err != nil {
			return ForwardSpec{}, fmt.Errorf("forward %q: invalid remote port: %w", raw, err)
		}
		return ForwardSpec{
			BindAddress: bindAddr,
			LocalPort:   localPort,
			RemoteHost:  remoteHost,
			RemotePort:  remotePort,
		}, nil
	default:
		return ForwardSpec{}, fmt.Errorf("forward %q: expected local:remote, local:host:remote, or bind:local:host:remote", raw)
	}
}

func parsePortNumber(raw string) (int, error) {
	port, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || port < 1 || port > 65535 {
		return 0, fmt.Errorf("port %q must be between 1 and 65535", raw)
	}
	return port, nil
}

// ComposeNames returns compose stack names in declaration order.
func (c *Config) ComposeNames() []string {
	if len(c.Compose) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(c.Compose))
	names := make([]string, 0, len(c.Compose))
	for _, name := range c.ComposeOrder {
		if _, ok := c.Compose[name]; ok && !seen[name] {
			seen[name] = true
			names = append(names, name)
		}
	}
	var extra []string
	for name := range c.Compose {
		if !seen[name] {
			extra = append(extra, name)
		}
	}
	sort.Strings(extra)
	return append(names, extra...)
}

// ShellQuote quotes one shell token safely with POSIX single quotes.
func ShellQuote(value string) string {
	if value == "" {
		return "''"
	}
	if isSafeShellToken(value) {
		return value
	}
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}

func isSafeShellToken(value string) bool {
	for _, r := range value {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') ||
			r == '_' || r == '-' || r == '.' || r == '/' || r == ':' || r == '=' || r == '@' || r == ',' {
			continue
		}
		return false
	}
	return true
}

// localShellQuote quotes an argument for the local host shell (POSIX sh on Unix,
// PowerShell single-quote escaping on Windows where DefaultServiceShell picks pwsh/powershell).
func localShellQuote(value string) string {
	if hostGOOS != "windows" {
		return ShellQuote(value)
	}
	if value == "" {
		return "''"
	}
	if isSafeShellToken(value) {
		return value
	}
	return "'" + strings.ReplaceAll(value, "'", "''") + "'"
}

func encodePowerShellCommand(script string) string {
	units := utf16.Encode([]rune(script))
	buf := make([]byte, len(units)*2)
	for i, u := range units {
		buf[2*i] = byte(u)
		buf[2*i+1] = byte(u >> 8)
	}
	return base64.StdEncoding.EncodeToString(buf)
}

func sshControlPath(suffix string) string {
	const maxUnixSockPath = 100
	base := "kranz-ssh-%C" + suffix
	// %C expands to a 40-char SHA1 hash (38 extra bytes over "%C").
	expandedLen := len(base) + 38
	for _, dir := range []string{strings.TrimSpace(os.Getenv("XDG_RUNTIME_DIR")), strings.TrimRight(os.TempDir(), "/")} {
		if dir == "" || dir == "/tmp" {
			continue
		}
		if len(dir)+1+expandedLen <= maxUnixSockPath {
			return filepath.Join(dir, base)
		}
	}
	return filepath.Join("/tmp", fmt.Sprintf("kranz-ssh-%d-%%C%s", os.Getuid(), suffix))
}

func sshTarget(sshCfg *SSHConnectionConfig) string {
	if sshCfg.User != "" && !strings.Contains(sshCfg.Host, "@") {
		return sshCfg.User + "@" + sshCfg.Host
	}
	return sshCfg.Host
}

func sshTimeoutSeconds(sshCfg *SSHConnectionConfig) int {
	timeout := sshCfg.ConnectTimeout
	if timeout <= 0 {
		timeout = DefaultSSHConnectTimeout
	}
	secs := int(timeout.Seconds())
	if secs < 1 {
		secs = 1
	}
	return secs
}

// BuildSSHCommand builds an ssh shell command that runs remoteCmd on the SSH target.
// When multiplex is true, OpenSSH ControlMaster is enabled so repeated status/lifecycle
// commands reuse a single TCP/SSH session.
func BuildSSHCommand(sshCfg *SSHConnectionConfig, remoteCmd string, multiplex bool) string {
	return buildSSHCommand(sshCfg, remoteCmd, multiplex, "")
}

func buildSSHCommand(sshCfg *SSHConnectionConfig, remoteCmd string, multiplex bool, suffix string) string {
	args := []string{
		"ssh",
		"-o", "BatchMode=yes",
		"-o", fmt.Sprintf("ConnectTimeout=%d", sshTimeoutSeconds(sshCfg)),
	}
	if multiplex && hostGOOS != "windows" {
		args = append(args,
			"-o", "ControlMaster=auto",
			"-o", "ControlPersist=60s",
			"-o", "ControlPath="+sshControlPath(suffix),
		)
	} else if hostGOOS != "windows" {
		args = append(args, "-o", "ControlMaster=no")
	}
	for _, opt := range sshCfg.Options {
		if trimmed := strings.TrimSpace(opt); trimmed != "" {
			args = append(args, "-o", trimmed)
		}
	}
	if suffix != "" {
		args = append(args, "-o", "ServerAliveInterval=15", "-o", "ServerAliveCountMax=3")
	}
	if sshCfg.Port > 0 {
		args = append(args, "-p", strconv.Itoa(sshCfg.Port))
	}
	args = append(args, "--", sshTarget(sshCfg))

	effectiveRemote := remoteCmd
	if sshCfg.WSL != "" {
		effectiveRemote = fmt.Sprintf("wsl.exe -d %s -- sh -lc %s", ShellQuote(sshCfg.WSL), ShellQuote(remoteCmd))
	}
	args = append(args, effectiveRemote)

	quoted := make([]string, len(args))
	for i, arg := range args {
		quoted[i] = localShellQuote(arg)
	}
	return strings.Join(quoted, " ")
}

// BuildSSHForwardCommand builds a long-lived ssh -N -L command for port forwarding.
func BuildSSHForwardCommand(sshCfg *SSHConnectionConfig, forwards []ForwardSpec) string {
	args := []string{
		"ssh",
		"-N",
		"-o", "BatchMode=yes",
		"-o", "ExitOnForwardFailure=yes",
		"-o", "ServerAliveInterval=15",
		"-o", "ServerAliveCountMax=3",
	}
	if hostGOOS != "windows" {
		args = append(args, "-o", "ControlMaster=no")
	}
	args = append(args, "-o", fmt.Sprintf("ConnectTimeout=%d", sshTimeoutSeconds(sshCfg)))
	for _, opt := range sshCfg.Options {
		if trimmed := strings.TrimSpace(opt); trimmed != "" {
			args = append(args, "-o", trimmed)
		}
	}
	if sshCfg.Port > 0 {
		args = append(args, "-p", strconv.Itoa(sshCfg.Port))
	}
	for _, fwd := range forwards {
		args = append(args, "-L", fwd.SSHArg())
	}
	args = append(args, "--", sshTarget(sshCfg))

	quoted := make([]string, len(args))
	for i, arg := range args {
		quoted[i] = localShellQuote(arg)
	}
	return strings.Join(quoted, " ")
}

// BuildWSLCommand wraps a POSIX command to run inside a local WSL2 distribution
// via wsl.exe when Kranz itself runs on Windows.
func BuildWSLCommand(wslCfg *WSLConnectionConfig, remoteCmd string) string {
	args := []string{"wsl.exe"}
	if wslCfg != nil {
		if d := strings.TrimSpace(wslCfg.Distro); d != "" {
			args = append(args, "-d", d)
		}
		if u := strings.TrimSpace(wslCfg.User); u != "" {
			args = append(args, "-u", u)
		}
	}
	args = append(args, "--", "sh", "-lc", remoteCmd)
	quoted := make([]string, len(args))
	for i, arg := range args {
		quoted[i] = localShellQuote(arg)
	}
	return strings.Join(quoted, " ")
}

// BuildComposeCommandFor builds a Compose command using normalized runtime metadata.
func BuildComposeCommandFor(spec *ComposeRuntimeSpec, subArgs []string, multiplex bool) string {
	if spec == nil {
		return ""
	}
	return BuildComposeCommandWithWSL(spec.SSH, spec.WSL, spec.Docker, spec.Dir, spec.Files, spec.Project, spec.Command, subArgs, multiplex)
}

// BuildComposeCommand builds a local or SSH-wrapped Docker Compose command string.
func BuildComposeCommand(sshCfg *SSHConnectionConfig, dockerCfg *DockerConnectionConfig, dir string, files []string, project, composeCmd string, subArgs []string, multiplex bool) string {
	return BuildComposeCommandWithWSL(sshCfg, nil, dockerCfg, dir, files, project, composeCmd, subArgs, multiplex)
}

// BuildComposeCommandWithWSL builds a local, local-WSL2, or SSH-wrapped Docker Compose command string.
func BuildComposeCommandWithWSL(sshCfg *SSHConnectionConfig, wslCfg *WSLConnectionConfig, dockerCfg *DockerConnectionConfig, dir string, files []string, project, composeCmd string, subArgs []string, multiplex bool) string {
	if strings.TrimSpace(composeCmd) == "" {
		composeCmd = DefaultComposeCommand
	}
	isLocalWindows := sshCfg == nil && wslCfg == nil && hostGOOS == "windows"
	parts := make([]string, 0, 10+len(files)*2+len(subArgs))

	// Prefer native `docker --context <ctx> -H <host> compose` or
	// `podman --connection <ctx> --url <host> compose` flags because they
	// work identically on macOS, Linux, Windows, WSL, and SSH without POSIX env syntax.
	trimmedCompose := strings.TrimSpace(composeCmd)
	isDefaultCompose := trimmedCompose == DefaultComposeCommand
	isPodmanCompose := trimmedCompose == "podman compose" || (isDefaultCompose && IsPodman(dockerCfg))
	if isPodmanCompose {
		parts = append(parts, "podman")
		if dockerCfg != nil {
			if dockerCfg.Context != "" {
				parts = append(parts, "--connection", ShellQuote(dockerCfg.Context))
			}
			if dockerCfg.Host != "" {
				parts = append(parts, "--url", ShellQuote(dockerCfg.Host))
			}
		}
		parts = append(parts, "compose")
	} else if isDefaultCompose {
		parts = append(parts, "docker")
		if dockerCfg != nil {
			if dockerCfg.Context != "" {
				parts = append(parts, "--context", ShellQuote(dockerCfg.Context))
			}
			if dockerCfg.Host != "" {
				parts = append(parts, "-H", ShellQuote(dockerCfg.Host))
			}
		}
		parts = append(parts, "compose")
	} else {
		if dockerCfg != nil && !isLocalWindows {
			if IsPodman(dockerCfg) {
				if dockerCfg.Context != "" {
					parts = append(parts, "CONTAINER_CONNECTION="+ShellQuote(dockerCfg.Context))
				}
				if dockerCfg.Host != "" {
					parts = append(parts, "CONTAINER_HOST="+ShellQuote(dockerCfg.Host))
				}
			} else {
				if dockerCfg.Context != "" {
					parts = append(parts, "DOCKER_CONTEXT="+ShellQuote(dockerCfg.Context))
				}
				if dockerCfg.Host != "" {
					parts = append(parts, "DOCKER_HOST="+ShellQuote(dockerCfg.Host))
				}
			}
		}
		parts = append(parts, composeCmd)
	}
	if project != "" {
		parts = append(parts, "-p", ShellQuote(project))
	}
	for _, file := range files {
		if strings.TrimSpace(file) != "" {
			parts = append(parts, "-f", ShellQuote(file))
		}
	}
	for _, arg := range subArgs {
		parts = append(parts, ShellQuote(arg))
	}
	cmd := strings.Join(parts, " ")
	if dir != "" {
		if isLocalWindows {
			cmd = fmt.Sprintf("Set-Location -LiteralPath %s; if ($?) { %s }", localShellQuote(dir), cmd)
		} else {
			cmd = fmt.Sprintf("cd %s && %s", ShellQuote(dir), cmd)
		}
	}
	if sshCfg != nil {
		return BuildSSHCommand(sshCfg, cmd, multiplex)
	}
	if wslCfg != nil {
		return BuildWSLCommand(wslCfg, cmd)
	}
	return cmd
}

// BuildDockerLogCommand keeps long-lived log channels off the SSH master
// used for status and lifecycle operations.
func BuildDockerLogCommand(ssh *SSHConnectionConfig, wsl *WSLConnectionConfig, docker *DockerConnectionConfig, args []string, group int) string {
	if ssh == nil || hostGOOS == "windows" {
		return BuildDockerCommandWithWSL(ssh, wsl, docker, args, true)
	}
	cmd := BuildDockerCommandWithWSL(nil, nil, docker, args, true)
	return buildSSHCommand(ssh, cmd, true, "-logs-"+strconv.Itoa(group))
}

// BuildEngineDialCommand builds the stdio bridge command used to talk HTTP
// over SSH or WSL to a remote Docker or Podman Engine API socket.
// When logGroup > 0 on Unix SSH, it routes over a dedicated log ControlMaster.
func BuildEngineDialCommand(ssh *SSHConnectionConfig, wsl *WSLConnectionConfig, docker *DockerConnectionConfig, logGroup int) string {
	if !IsPodman(docker) {
		if logGroup > 0 {
			return BuildDockerLogCommand(ssh, wsl, docker, []string{"system", "dial-stdio"}, logGroup)
		}
		return BuildDockerCommandWithWSL(ssh, wsl, docker, []string{"system", "dial-stdio"}, true)
	}
	// Podman has no `system dial-stdio`, so bridge stdio directly to its remote endpoint.
	var bridge string
	rawHost := ""
	if docker != nil {
		rawHost = strings.TrimSpace(docker.Host)
	}
	if strings.HasPrefix(rawHost, "tcp://") {
		addr := strings.TrimPrefix(rawHost, "tcp://")
		host, port, err := net.SplitHostPort(addr)
		if err == nil {
			socatTarget := "TCP:" + host + ":" + port
			if strings.Contains(host, ":") {
				socatTarget = "TCP6:[" + host + "]:" + port
			}
			bridge = fmt.Sprintf(`if command -v socat >/dev/null 2>&1; then exec socat - %s; elif command -v nc >/dev/null 2>&1; then exec nc %s %s; else echo "podman tcp bridge requires socat or nc" >&2; exit 1; fi`,
				ShellQuote(socatTarget), ShellQuote(host), ShellQuote(port))
		}
	}
	if bridge == "" {
		var sockExpr string
		if rawHost != "" {
			sockExpr = ShellQuote(strings.TrimPrefix(rawHost, "unix://"))
		} else {
			infoCmd := "podman"
			if docker != nil && strings.TrimSpace(docker.Context) != "" {
				infoCmd += " --connection " + ShellQuote(docker.Context)
			}
			sockExpr = fmt.Sprintf(`$(%s info --format '{{.Host.RemoteSocket.Path}}' 2>/dev/null)`, infoCmd)
		}
		bridge = fmt.Sprintf(`sock=%s; sock=${sock#unix://}; if [ -z "$sock" ] || [ "$sock" = "<no value>" ]; then sock="${XDG_RUNTIME_DIR:-/run/user/$(id -u)}/podman/podman.sock"; fi; if command -v socat >/dev/null 2>&1; then exec socat - UNIX-CONNECT:"$sock"; elif command -v nc >/dev/null 2>&1; then exec nc -U "$sock"; elif command -v python3 >/dev/null 2>&1; then exec python3 -c 'import os,select,socket,sys; s=socket.socket(socket.AF_UNIX); s.connect(sys.argv[1]); i=sys.stdin.fileno(); o=sys.stdout.fileno(); sf=s.fileno(); fds=[i,sf]
while sf in fds:
 r,_,_=select.select(fds,[],[])
 if i in r:
  d=os.read(i,65536)
  if not d: s.shutdown(socket.SHUT_WR); fds.remove(i)
  else: s.sendall(d)
 if sf in r:
  d=s.recv(65536)
  if not d: break
  mv=memoryview(d)
  while mv: mv=mv[os.write(o,mv):]' "$sock"; else echo "podman stdio bridge requires socat, nc, or python3" >&2; exit 1; fi`, sockExpr)
	}
	if ssh != nil {
		if logGroup > 0 && hostGOOS != "windows" {
			return buildSSHCommand(ssh, bridge, true, "-logs-"+strconv.Itoa(logGroup))
		}
		return BuildSSHCommand(ssh, bridge, true)
	}
	if wsl != nil {
		return BuildWSLCommand(wsl, bridge)
	}
	return bridge
}

// BuildDockerCommand builds a local or SSH-wrapped docker CLI command string.
func BuildDockerCommand(sshCfg *SSHConnectionConfig, dockerCfg *DockerConnectionConfig, subArgs []string, multiplex bool) string {
	return BuildDockerCommandWithWSL(sshCfg, nil, dockerCfg, subArgs, multiplex)
}

// BuildDockerCommandWithWSL builds a local, local-WSL2, or SSH-wrapped docker/podman CLI command string.
func BuildDockerCommandWithWSL(sshCfg *SSHConnectionConfig, wslCfg *WSLConnectionConfig, dockerCfg *DockerConnectionConfig, subArgs []string, multiplex bool) string {
	parts := make([]string, 0, 6+len(subArgs))
	parts = append(parts, DockerBinary(dockerCfg))
	if dockerCfg != nil {
		if IsPodman(dockerCfg) {
			if dockerCfg.Context != "" {
				parts = append(parts, "--connection", ShellQuote(dockerCfg.Context))
			}
			if dockerCfg.Host != "" {
				parts = append(parts, "--url", ShellQuote(dockerCfg.Host))
			}
		} else {
			if dockerCfg.Context != "" {
				parts = append(parts, "--context", ShellQuote(dockerCfg.Context))
			}
			if dockerCfg.Host != "" {
				parts = append(parts, "-H", ShellQuote(dockerCfg.Host))
			}
		}
	}
	for _, arg := range subArgs {
		parts = append(parts, ShellQuote(arg))
	}
	cmd := strings.Join(parts, " ")
	if sshCfg != nil {
		return BuildSSHCommand(sshCfg, cmd, multiplex)
	}
	if wslCfg != nil {
		return BuildWSLCommand(wslCfg, cmd)
	}
	return cmd
}

// BuildDockerExecCommand builds a local, WSL2, or SSH-wrapped `docker exec` / `podman exec` command.
// Service env vars are intentionally not inlined as `-e` flags so secrets never appear in argv/ps.
func BuildDockerExecCommand(sshCfg *SSHConnectionConfig, wslCfg *WSLConnectionConfig, dockerCfg *DockerConnectionConfig, container, user, workdir, command string) string {
	args := []string{"exec"}
	if u := strings.TrimSpace(user); u != "" {
		args = append(args, "-u", u)
	}
	if w := strings.TrimSpace(workdir); w != "" {
		args = append(args, "-w", w)
	}
	args = append(args, container, "sh", "-lc", command)
	return BuildDockerCommandWithWSL(sshCfg, wslCfg, dockerCfg, args, false)
}

func buildContainerStatusCommand(sshCfg *SSHConnectionConfig, wslCfg *WSLConnectionConfig, dockerCfg *DockerConnectionConfig, container string) string {
	inspectCmd := BuildDockerCommandWithWSL(sshCfg, wslCfg, dockerCfg, []string{"inspect", "-f", "{{.State.Running}}", container}, true)
	if sshCfg == nil && wslCfg == nil && hostGOOS == "windows" {
		script := fmt.Sprintf("$o = & %s 2>$null; if ($LASTEXITCODE -ne 0) { exit 4 }; if ($o.Trim() -eq 'true') { exit 0 } else { exit 3 }", inspectCmd)
		return "powershell -NoProfile -EncodedCommand " + encodePowerShellCommand(script)
	}
	return fmt.Sprintf("out=$(%s 2>/dev/null) || exit 4; [ \"$out\" = \"true\" ] && exit 0 || exit 3", inspectCmd)
}

func validateConnections(cfg *Config) error {
	for name, conn := range cfg.Connections {
		if strings.TrimSpace(name) == "" {
			return fmt.Errorf("connection name cannot be empty")
		}
		if conn.SSH == nil && conn.WSL == nil && conn.Docker == nil {
			return fmt.Errorf("connection %q must configure 'ssh', 'wsl', 'docker', or a combination", name)
		}
		if conn.SSH != nil && conn.WSL != nil {
			return fmt.Errorf("connection %q cannot configure both 'ssh' and top-level 'wsl' (use ssh.wsl for SSH -> WSL2)", name)
		}
		if conn.SSH != nil {
			host := strings.TrimSpace(conn.SSH.Host)
			if host == "" {
				return fmt.Errorf("connection %q ssh.host is required", name)
			}
			if strings.HasPrefix(host, "-") {
				return fmt.Errorf("connection %q ssh.host %q must not start with '-'", name, conn.SSH.Host)
			}
			if conn.SSH.Port < 0 || conn.SSH.Port > 65535 {
				return fmt.Errorf("connection %q ssh.port %d is outside 0..65535", name, conn.SSH.Port)
			}
			if conn.SSH.ConnectTimeout < 0 {
				return fmt.Errorf("connection %q ssh.connect_timeout cannot be negative", name)
			}
		}
		if conn.Docker != nil {
			engine := strings.ToLower(strings.TrimSpace(conn.Docker.Engine))
			if engine != "" && engine != "docker" && engine != "podman" {
				return fmt.Errorf("connection %q docker.engine must be 'docker' or 'podman', got %q", name, conn.Docker.Engine)
			}
		}
	}
	return nil
}

func resolveConnection(cfg *Config, owner, name string) (Connection, error) {
	if name == "" {
		return Connection{}, nil
	}
	conn, ok := cfg.Connections[name]
	if !ok {
		return Connection{}, fmt.Errorf("%s: connection %q was not found", owner, name)
	}
	return conn, nil
}

// expandConnectionsAndCompose validates connections and desugars compose stacks,
// docker services, and SSH port forwards into standard Kranz services with
// ComposeRuntime metadata where applicable.
func expandConnectionsAndCompose(cfg *Config) error {
	if len(cfg.Connections) == 0 && len(cfg.Compose) == 0 {
		hasServiceExt := false
		for _, svc := range cfg.Services {
			if svc.Connection != "" || svc.Docker != nil || len(svc.Forward) > 0 {
				hasServiceExt = true
				break
			}
		}
		if !hasServiceExt {
			return nil
		}
	}
	if err := validateConnections(cfg); err != nil {
		return err
	}
	if cfg.Services == nil {
		cfg.Services = make(map[string]Service)
	}

	stackExpansions := make(map[string][]string)

	// 1. Expand compose: stacks in declaration order, prepending before regular services
	// if they weren't already present.
	var expandedComposeOrder []string
	for _, stackName := range cfg.ComposeNames() {
		stack := cfg.Compose[stackName]
		createdNames, err := expandComposeStack(cfg, stackName, stack)
		if err != nil {
			return err
		}
		expandedComposeOrder = append(expandedComposeOrder, createdNames...)
		if len(createdNames) > 0 && (len(createdNames) > 1 || createdNames[0] != stackName) {
			stackExpansions[stackName] = createdNames
		}
	}
	if len(expandedComposeOrder) > 0 {
		existing := make(map[string]bool, len(expandedComposeOrder))
		for _, name := range expandedComposeOrder {
			existing[name] = true
		}
		newOrder := make([]string, 0, len(expandedComposeOrder)+len(cfg.ServiceOrder))
		newOrder = append(newOrder, expandedComposeOrder...)
		for _, name := range cfg.ServiceOrder {
			if !existing[name] {
				newOrder = append(newOrder, name)
			}
		}
		cfg.ServiceOrder = newOrder
	}
	// Clear compose map after expansion so subsequent calls are idempotent.
	cfg.Compose = nil
	cfg.ComposeOrder = nil

	// 2. Expand service-level connection / docker / forward declarations.
	serviceNames := append([]string(nil), cfg.ServiceNames()...)
	for _, name := range serviceNames {
		svc := cfg.Services[name]
		if svc.Connection == "" && svc.Docker == nil && len(svc.Forward) == 0 {
			continue
		}
		if err := expandServiceConnectionFeatures(cfg, name, svc); err != nil {
			return err
		}
	}

	// 3. Rewrite depends_on and dependency_conditions referencing expanded compose stacks.
	if len(stackExpansions) > 0 {
		for name, svc := range cfg.Services {
			if len(svc.DependsOn) > 0 {
				var rewritten []string
				for _, dep := range svc.DependsOn {
					if targets, ok := stackExpansions[dep]; ok {
						for _, t := range targets {
							rewritten = appendUniqueString(rewritten, t)
						}
					} else {
						rewritten = appendUniqueString(rewritten, dep)
					}
				}
				svc.DependsOn = rewritten
			}
			if len(svc.DependencyConditions) > 0 {
				rewrittenConds := make(map[string]DependencyConfig, len(svc.DependencyConditions))
				for dep, cond := range svc.DependencyConditions {
					if targets, ok := stackExpansions[dep]; ok {
						for _, t := range targets {
							rewrittenConds[t] = cond
						}
					} else {
						rewrittenConds[dep] = cond
					}
				}
				svc.DependencyConditions = rewrittenConds
			}
			cfg.Services[name] = svc
		}
	}

	return nil
}

func expandComposeStack(cfg *Config, stackName string, stack ComposeStack) ([]string, error) {
	owner := fmt.Sprintf("compose %q", stackName)
	if strings.TrimSpace(stackName) == "" {
		return nil, fmt.Errorf("compose stack name cannot be empty")
	}
	if strings.TrimSpace(stack.Dir) == "" {
		return nil, fmt.Errorf("%s: field 'dir' is required", owner)
	}
	conn, err := resolveConnection(cfg, owner, stack.Connection)
	if err != nil {
		return nil, err
	}
	mode := strings.TrimSpace(stack.Mode)
	if mode == "" {
		if len(stack.Services) > 0 {
			mode = "services"
		} else {
			mode = "stack"
		}
	}
	if mode != "services" && mode != "stack" {
		return nil, fmt.Errorf("%s: mode must be 'services' or 'stack', got %q", owner, stack.Mode)
	}
	if mode == "services" && len(stack.Services) == 0 {
		return nil, fmt.Errorf("%s: mode 'services' requires at least one service in 'services'", owner)
	}
	stopMode := strings.TrimSpace(stack.StopMode)
	if stopMode == "" {
		stopMode = "stop"
	}
	if stopMode != "stop" && stopMode != "down" {
		return nil, fmt.Errorf("%s: stop_mode must be 'stop' or 'down', got %q", owner, stack.StopMode)
	}

	composeCmd := strings.TrimSpace(stack.Command)
	if composeCmd == "" {
		composeCmd = DefaultComposeCommand
	}
	startTimeout := stack.StartTimeout
	if startTimeout <= 0 {
		startTimeout = DefaultComposeStartTime
	}
	stopTimeout := stack.StopTimeout
	if stopTimeout <= 0 {
		stopTimeout = DefaultComposeStopTime
	}
	statusInterval := stack.StatusInterval
	if statusInterval <= 0 {
		statusInterval = DefaultComposeInterval
	}
	stoppedInterval := stack.StoppedInterval
	if stoppedInterval <= 0 {
		stoppedInterval = DefaultComposeStoppedInt
	}
	stopOnExit := false
	if stack.StopOnExit != nil {
		stopOnExit = *stack.StopOnExit
	}
	logsEnabled := true
	if stack.Logs != nil {
		logsEnabled = *stack.Logs
	}
	detectPorts := false

	psAction := Action{
		Description: fmt.Sprintf("Show container status for compose stack %s", stackName),
		Command:     BuildComposeCommandWithWSL(conn.SSH, conn.WSL, conn.Docker, stack.Dir, stack.Files, stack.Project, composeCmd, []string{"ps", "-a"}, true),
		Timeout:     30 * time.Second,
	}

	var created []string

	if mode == "stack" {
		if _, exists := cfg.Services[stackName]; exists {
			return nil, fmt.Errorf("%s: collides with service %q", owner, stackName)
		}
		startArgs := append([]string{"up", "-d"}, stack.Services...)
		var stopArgs []string
		if stopMode == "down" {
			stopArgs = []string{"down"}
		} else {
			stopArgs = append([]string{"stop"}, stack.Services...)
		}
		desc := stack.Description
		if desc == "" {
			desc = fmt.Sprintf("Compose stack (%s)", stack.Dir)
		}
		stopOnExitCopy := stopOnExit
		detectPortsCopy := detectPorts
		svc := Service{
			Description: desc,
			Tags:        append([]string(nil), stack.Tags...),
			Supervision: SupervisionDetached,
			StopOnExit:  &stopOnExitCopy,
			DetectPorts: &detectPortsCopy,
			Disabled:    stack.Disabled,
			Lifecycle: LifecycleConfig{
				Start: &Action{
					Command: BuildComposeCommandWithWSL(conn.SSH, conn.WSL, conn.Docker, stack.Dir, stack.Files, stack.Project, composeCmd, startArgs, true),
					Timeout: startTimeout,
				},
				Stop: &Action{
					Command: BuildComposeCommandWithWSL(conn.SSH, conn.WSL, conn.Docker, stack.Dir, stack.Files, stack.Project, composeCmd, stopArgs, true),
					Timeout: stopTimeout,
				},
			},
			Actions: map[string]Action{
				"status": psAction,
			},
			ActionOrder: []string{"status"},
			ComposeRuntime: &ComposeRuntimeSpec{
				StackName:       stackName,
				ConnectionName:  stack.Connection,
				SSH:             cloneSSHConfig(conn.SSH),
				WSL:             cloneWSLConfig(conn.WSL),
				Docker:          cloneDockerConfig(conn.Docker),
				Dir:             stack.Dir,
				Files:           append([]string(nil), stack.Files...),
				Project:         stack.Project,
				Command:         composeCmd,
				StackServices:   append([]string(nil), stack.Services...),
				StopMode:        stopMode,
				StatusInterval:  statusInterval,
				StoppedInterval: stoppedInterval,
				StartTimeout:    startTimeout,
				StopTimeout:     stopTimeout,
				LogsEnabled:     logsEnabled,
				IsStackRow:      true,
			},
		}
		cfg.Services[stackName] = svc
		created = append(created, stackName)
	} else {
		seenSvc := make(map[string]bool, len(stack.Services))
		for _, composeSvc := range stack.Services {
			composeSvc = strings.TrimSpace(composeSvc)
			if composeSvc == "" {
				return nil, fmt.Errorf("%s: compose service name cannot be empty", owner)
			}
			if seenSvc[composeSvc] {
				continue
			}
			seenSvc[composeSvc] = true
			kranzName := stackName + "/" + composeSvc
			if _, exists := cfg.Services[kranzName]; exists {
				return nil, fmt.Errorf("%s: generated service %q collides with an existing service", owner, kranzName)
			}
			tags := appendUniqueString(nil, stackName)
			for _, t := range stack.Tags {
				tags = appendUniqueString(tags, t)
			}
			stopOnExitCopy := stopOnExit
			detectPortsCopy := detectPorts
			desc := fmt.Sprintf("Compose service %s (%s)", composeSvc, stackName)
			if stack.Description != "" {
				desc = fmt.Sprintf("%s · %s", composeSvc, stack.Description)
			}
			svc := Service{
				Description: desc,
				Tags:        tags,
				Supervision: SupervisionDetached,
				StopOnExit:  &stopOnExitCopy,
				DetectPorts: &detectPortsCopy,
				Disabled:    stack.Disabled,
				Lifecycle: LifecycleConfig{
					Start: &Action{
						Command: BuildComposeCommandWithWSL(conn.SSH, conn.WSL, conn.Docker, stack.Dir, stack.Files, stack.Project, composeCmd, []string{"up", "-d", composeSvc}, true),
						Timeout: startTimeout,
					},
					Stop: &Action{
						Command: BuildComposeCommandWithWSL(conn.SSH, conn.WSL, conn.Docker, stack.Dir, stack.Files, stack.Project, composeCmd, []string{"stop", composeSvc}, true),
						Timeout: stopTimeout,
					},
				},
				Actions: map[string]Action{
					"status": {
						Description: fmt.Sprintf("Show container status for %s", composeSvc),
						Command:     BuildComposeCommandWithWSL(conn.SSH, conn.WSL, conn.Docker, stack.Dir, stack.Files, stack.Project, composeCmd, []string{"ps", "-a", composeSvc}, true),
						Timeout:     30 * time.Second,
					},
				},
				ActionOrder: []string{"status"},
				ComposeRuntime: &ComposeRuntimeSpec{
					StackName:       stackName,
					ConnectionName:  stack.Connection,
					SSH:             cloneSSHConfig(conn.SSH),
					WSL:             cloneWSLConfig(conn.WSL),
					Docker:          cloneDockerConfig(conn.Docker),
					Dir:             stack.Dir,
					Files:           append([]string(nil), stack.Files...),
					Project:         stack.Project,
					Command:         composeCmd,
					ServiceName:     composeSvc,
					StackServices:   append([]string(nil), stack.Services...),
					StopMode:        stopMode,
					StatusInterval:  statusInterval,
					StoppedInterval: stoppedInterval,
					StartTimeout:    startTimeout,
					StopTimeout:     stopTimeout,
					LogsEnabled:     logsEnabled,
					IsStackRow:      false,
				},
			}
			cfg.Services[kranzName] = svc
			created = append(created, kranzName)
		}
	}

	if len(stack.Forward) > 0 {
		if conn.SSH == nil {
			return nil, fmt.Errorf("%s: 'forward' requires a connection with 'ssh'", owner)
		}
		fwdName := stackName + "/forward"
		if _, exists := cfg.Services[fwdName]; exists {
			return nil, fmt.Errorf("%s: generated forward service %q collides with an existing service", owner, fwdName)
		}
		tags := appendUniqueString(nil, stackName)
		for _, t := range stack.Tags {
			tags = appendUniqueString(tags, t)
		}
		fwdSvc, err := buildForwardService(fmt.Sprintf("%s forward", owner), stack.Connection, conn.SSH, stack.Forward, Service{
			Description: fmt.Sprintf("SSH port forward for %s (%s)", stackName, strings.Join(stack.Forward, ", ")),
			Tags:        tags,
			Disabled:    stack.Disabled,
		})
		if err != nil {
			return nil, err
		}
		cfg.Services[fwdName] = fwdSvc
		created = append(created, fwdName)
	}

	return created, nil
}

func expandServiceConnectionFeatures(cfg *Config, name string, svc Service) error {
	owner := fmt.Sprintf("service %q", name)
	conn, err := resolveConnection(cfg, owner, svc.Connection)
	if err != nil {
		return err
	}

	// Case 1: Pure SSH port-forwarding service.
	if svc.Docker == nil && len(svc.Forward) > 0 && svc.Command == "" && svc.Lifecycle.Start == nil {
		if conn.SSH == nil {
			return fmt.Errorf("%s: 'forward' requires a connection with 'ssh'", owner)
		}
		fwdSvc, err := buildForwardService(owner, svc.Connection, conn.SSH, svc.Forward, svc)
		if err != nil {
			return err
		}
		fwdSvc.Connection = ""
		fwdSvc.Forward = nil
		cfg.Services[name] = fwdSvc
		return nil
	}

	// Case 2: Docker/Podman container lifecycle, single Compose service, or container exec.
	if svc.Docker != nil {
		dockerSpec := svc.Docker
		hasContainer := strings.TrimSpace(dockerSpec.Container) != ""
		hasCompose := strings.TrimSpace(dockerSpec.ComposeDir) != "" || strings.TrimSpace(dockerSpec.Service) != ""
		if hasContainer && hasCompose {
			return fmt.Errorf("%s: docker.container cannot be combined with docker.compose_dir/service", owner)
		}
		if !hasContainer && !hasCompose {
			return fmt.Errorf("%s: docker requires either 'container' or 'compose_dir' + 'service'", owner)
		}

		// Case 2a: Container exec (`docker.container` + `command`).
		if svc.Command != "" {
			if !hasContainer {
				return fmt.Errorf("%s: 'command' with 'docker' requires 'docker.container' (exec mode)", owner)
			}
			if svc.Lifecycle.Start != nil && svc.Lifecycle.Start.Command != svc.Command {
				return fmt.Errorf("%s: 'docker' cannot be combined with a separate 'lifecycle.start'", owner)
			}
			container := strings.TrimSpace(dockerSpec.Container)
			workdir := strings.TrimSpace(dockerSpec.Workdir)
			if workdir == "" {
				if svc.Dir != "" {
					workdir = svc.Dir
				} else if svc.Lifecycle.Start != nil && svc.Lifecycle.Start.Dir != "" {
					workdir = svc.Lifecycle.Start.Dir
				}
			}
			svc.Dir = ""
			execCmd := BuildDockerExecCommand(conn.SSH, conn.WSL, conn.Docker, container, dockerSpec.User, workdir, svc.Command)
			svc.Command = execCmd
			if svc.Lifecycle.Start != nil {
				svc.Lifecycle.Start.Command = execCmd
				svc.Lifecycle.Start.Dir = ""
			}
			if svc.DetectPorts == nil {
				detectPorts := false
				svc.DetectPorts = &detectPorts
			}
			svc.RemoteRuntime = &RemoteRuntimeSpec{
				ConnectionName: svc.Connection,
				SSH:            cloneSSHConfig(conn.SSH),
				WSL:            cloneWSLConfig(conn.WSL),
				Docker:         cloneDockerConfig(conn.Docker),
				Container:      container,
			}
			if err := attachCompanionForward(cfg, name, owner, svc, conn); err != nil {
				return err
			}
			svc.Connection = ""
			svc.Docker = nil
			svc.Forward = nil
			cfg.Services[name] = svc
			return nil
		}

		if svc.Lifecycle.Start != nil {
			return fmt.Errorf("%s: 'docker' cannot be combined with 'command' or 'lifecycle.start'", owner)
		}

		stopOnExit := false
		if svc.StopOnExit != nil {
			stopOnExit = *svc.StopOnExit
		}
		detectPorts := false
		svc.Supervision = SupervisionDetached
		svc.StopOnExit = &stopOnExit
		svc.DetectPorts = &detectPorts

		if hasContainer {
			svc.ContainerRuntime = &ContainerRuntimeSpec{
				Container:      strings.TrimSpace(dockerSpec.Container),
				ConnectionName: svc.Connection,
				SSH:            cloneSSHConfig(conn.SSH),
				WSL:            cloneWSLConfig(conn.WSL),
				Docker:         cloneDockerConfig(conn.Docker),
			}
			container := svc.ContainerRuntime.Container
			svc.Lifecycle.Start = &Action{
				Command: BuildDockerCommandWithWSL(conn.SSH, conn.WSL, conn.Docker, []string{"start", container}, true),
				Timeout: 2 * time.Minute,
			}
			svc.Lifecycle.Stop = &Action{
				Command: BuildDockerCommandWithWSL(conn.SSH, conn.WSL, conn.Docker, []string{"stop", container}, true),
				Timeout: 2 * time.Minute,
			}
			svc.Lifecycle.Status = &LifecycleStatusConfig{
				CheckConfig: CheckConfig{
					Type:             CheckCommand,
					Command:          buildContainerStatusCommand(conn.SSH, conn.WSL, conn.Docker, container),
					Interval:         DefaultComposeInterval,
					Timeout:          15 * time.Second,
					FailureThreshold: 2,
				},
				StoppedInterval:  DefaultComposeStoppedInt,
				RunningExitCodes: []int{0},
				StoppedExitCodes: []int{3},
			}
			svc.Lifecycle.Logs = &Action{
				Command: BuildDockerCommandWithWSL(conn.SSH, conn.WSL, conn.Docker, []string{"logs", "-f", "--tail", "100", container}, true),
			}
		} else {
			if strings.TrimSpace(dockerSpec.ComposeDir) == "" || strings.TrimSpace(dockerSpec.Service) == "" {
				return fmt.Errorf("%s: docker compose mode requires both 'compose_dir' and 'service'", owner)
			}
			composeCmd := strings.TrimSpace(dockerSpec.Command)
			if composeCmd == "" {
				composeCmd = DefaultComposeCommand
			}
			stopMode := strings.TrimSpace(dockerSpec.StopMode)
			if stopMode == "" {
				stopMode = "stop"
			}
			if stopMode != "stop" && stopMode != "down" {
				return fmt.Errorf("%s: docker.stop_mode must be 'stop' or 'down', got %q", owner, dockerSpec.StopMode)
			}
			stopArgs := []string{"stop", dockerSpec.Service}
			if stopMode == "down" {
				stopArgs = []string{"rm", "-f", "-s", dockerSpec.Service}
			}
			svc.Lifecycle.Start = &Action{
				Command: BuildComposeCommandWithWSL(conn.SSH, conn.WSL, conn.Docker, dockerSpec.ComposeDir, dockerSpec.Files, dockerSpec.Project, composeCmd, []string{"up", "-d", dockerSpec.Service}, true),
				Timeout: DefaultComposeStartTime,
			}
			svc.Lifecycle.Stop = &Action{
				Command: BuildComposeCommandWithWSL(conn.SSH, conn.WSL, conn.Docker, dockerSpec.ComposeDir, dockerSpec.Files, dockerSpec.Project, composeCmd, stopArgs, true),
				Timeout: DefaultComposeStopTime,
			}
			svc.ComposeRuntime = &ComposeRuntimeSpec{
				StackName:       name,
				ConnectionName:  svc.Connection,
				SSH:             cloneSSHConfig(conn.SSH),
				WSL:             cloneWSLConfig(conn.WSL),
				Docker:          cloneDockerConfig(conn.Docker),
				Dir:             dockerSpec.ComposeDir,
				Files:           append([]string(nil), dockerSpec.Files...),
				Project:         dockerSpec.Project,
				Command:         composeCmd,
				ServiceName:     dockerSpec.Service,
				StackServices:   []string{dockerSpec.Service},
				StopMode:        stopMode,
				StatusInterval:  DefaultComposeInterval,
				StoppedInterval: DefaultComposeStoppedInt,
				StartTimeout:    DefaultComposeStartTime,
				StopTimeout:     DefaultComposeStopTime,
				LogsEnabled:     true,
				IsStackRow:      false,
			}
		}

		// Optional companion forward service for a Docker/Podman service over SSH.
		if err := attachCompanionForward(cfg, name, owner, svc, conn); err != nil {
			return err
		}

		svc.Connection = ""
		svc.Docker = nil
		svc.Forward = nil
		cfg.Services[name] = svc
		return nil
	}

	// Case 3: Command service running over SSH or inside local WSL2.
	if svc.Connection != "" && (svc.Command != "" || svc.Lifecycle.Start != nil) {
		if conn.SSH == nil && conn.WSL == nil {
			return fmt.Errorf("%s: 'connection' %q has no 'ssh' or 'wsl' target (add 'docker.container' to run inside a container)", owner, svc.Connection)
		}
		wrapRemote := func(rawCmd, dir string) string {
			cmd := rawCmd
			if strings.TrimSpace(dir) != "" {
				cmd = fmt.Sprintf("cd %s && %s", ShellQuote(dir), cmd)
			}
			if conn.SSH != nil {
				return BuildSSHCommand(conn.SSH, cmd, false)
			}
			return BuildWSLCommand(conn.WSL, cmd)
		}
		remoteDir := svc.Dir
		if remoteDir == "" && svc.Lifecycle.Start != nil {
			remoteDir = svc.Lifecycle.Start.Dir
		}
		if svc.Command != "" {
			svc.Command = wrapRemote(svc.Command, remoteDir)
		}
		if svc.Lifecycle.Start != nil && svc.Lifecycle.Start.Command != "" {
			svc.Lifecycle.Start.Command = wrapRemote(svc.Lifecycle.Start.Command, remoteDir)
			svc.Lifecycle.Start.Dir = ""
		}
		if svc.Lifecycle.Stop != nil && svc.Lifecycle.Stop.Command != "" {
			stopDir := svc.Lifecycle.Stop.Dir
			if stopDir == "" {
				stopDir = remoteDir
			}
			svc.Lifecycle.Stop.Command = wrapRemote(svc.Lifecycle.Stop.Command, stopDir)
			svc.Lifecycle.Stop.Dir = ""
		}
		if svc.Lifecycle.Status != nil && svc.Lifecycle.Status.Command != "" {
			svc.Lifecycle.Status.Command = wrapRemote(svc.Lifecycle.Status.Command, remoteDir)
		}
		if svc.Lifecycle.Logs != nil && svc.Lifecycle.Logs.Command != "" {
			logsDir := svc.Lifecycle.Logs.Dir
			if logsDir == "" {
				logsDir = remoteDir
			}
			svc.Lifecycle.Logs.Command = wrapRemote(svc.Lifecycle.Logs.Command, logsDir)
			svc.Lifecycle.Logs.Dir = ""
		}
		svc.Dir = ""
		if svc.DetectPorts == nil {
			detectPorts := false
			svc.DetectPorts = &detectPorts
		}
		svc.RemoteRuntime = &RemoteRuntimeSpec{
			ConnectionName: svc.Connection,
			SSH:            cloneSSHConfig(conn.SSH),
			WSL:            cloneWSLConfig(conn.WSL),
		}
		if err := attachCompanionForward(cfg, name, owner, svc, conn); err != nil {
			return err
		}
		svc.Connection = ""
		svc.Forward = nil
		cfg.Services[name] = svc
		return nil
	}

	if len(svc.Forward) > 0 {
		return fmt.Errorf("%s: 'forward' requires 'connection' with 'ssh'", owner)
	}
	if svc.Connection != "" {
		return fmt.Errorf("%s: 'connection' requires 'command', 'docker', or 'forward'", owner)
	}
	return nil
}

func attachCompanionForward(cfg *Config, name, owner string, svc Service, conn Connection) error {
	if len(svc.Forward) == 0 {
		return nil
	}
	if conn.SSH == nil {
		return fmt.Errorf("%s: 'forward' requires a connection with 'ssh'", owner)
	}
	fwdName := name + "/forward"
	if _, exists := cfg.Services[fwdName]; exists {
		return fmt.Errorf("%s: generated forward service %q collides with an existing service", owner, fwdName)
	}
	fwdSvc, err := buildForwardService(owner+" forward", svc.Connection, conn.SSH, svc.Forward, Service{
		Description: fmt.Sprintf("SSH port forward for %s", name),
		Tags:        append([]string(nil), svc.Tags...),
		DependsOn:   []string{name},
		Disabled:    svc.Disabled,
	})
	if err != nil {
		return err
	}
	cfg.Services[fwdName] = fwdSvc
	cfg.ServiceOrder = append(cfg.ServiceOrder, fwdName)
	return nil
}

func buildForwardService(owner, connectionName string, sshCfg *SSHConnectionConfig, rawForwards []string, base Service) (Service, error) {
	forwards := make([]ForwardSpec, 0, len(rawForwards))
	localPorts := make([]int, 0, len(rawForwards))
	for _, raw := range rawForwards {
		parsed, err := ParseForwardSpec(raw)
		if err != nil {
			return Service{}, fmt.Errorf("%s: %w", owner, err)
		}
		forwards = append(forwards, parsed)
		localPorts = append(localPorts, parsed.LocalPort)
	}

	cmd := BuildSSHForwardCommand(sshCfg, forwards)
	detectPorts := false
	svc := base
	svc.Supervision = SupervisionProcess
	svc.Command = cmd
	svc.Lifecycle.Start = &Action{Command: cmd}
	svc.DetectPorts = &detectPorts
	svc.ForwardRuntime = &ForwardRuntimeSpec{
		ConnectionName: connectionName,
		SSH:            cloneSSHConfig(sshCfg),
		Forwards:       append([]ForwardSpec(nil), forwards...),
	}
	if len(svc.Ports) == 0 {
		svc.Ports = localPorts
	}
	if svc.Availability.Restart == "" {
		svc.Availability.Restart = "on_failure"
		if svc.Availability.Backoff == 0 {
			svc.Availability.Backoff = 3 * time.Second
		}
	}
	if svc.HealthCheck == nil && len(localPorts) > 0 {
		svc.HealthCheck = &HealthCheckConfig{
			Readiness: &CheckConfig{
				Type:             CheckTCP,
				Port:             localPorts[0],
				Interval:         2 * time.Second,
				Timeout:          2 * time.Second,
				FailureThreshold: 15,
			},
		}
	}
	return svc, nil
}

func cloneSSHConfig(src *SSHConnectionConfig) *SSHConnectionConfig {
	if src == nil {
		return nil
	}
	cp := *src
	cp.Options = append([]string(nil), src.Options...)
	return &cp
}

func cloneDockerConfig(src *DockerConnectionConfig) *DockerConnectionConfig {
	if src == nil {
		return nil
	}
	cp := *src
	return &cp
}

func cloneWSLConfig(src *WSLConnectionConfig) *WSLConnectionConfig {
	if src == nil {
		return nil
	}
	cp := *src
	return &cp
}
