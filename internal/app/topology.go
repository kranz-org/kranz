package app

import (
	"fmt"
	"net"
	"sort"
	"strings"

	"github.com/kranz-org/kranz/internal/config"
)

// ServiceTarget describes where a service executes without exposing raw
// engine URLs or credentials.
type ServiceTarget struct {
	Kind           string `json:"kind"`
	Label          string `json:"label"`
	Subtitle       string `json:"subtitle,omitempty"`
	Connection     string `json:"connection,omitempty"`
	DockerContext  string `json:"docker_context,omitempty"`
	WSLDistro      string `json:"wsl_distro,omitempty"`
	ComposeStack   string `json:"compose_stack,omitempty"`
	ComposeService string `json:"compose_service,omitempty"`
}

// Topology groups project services by their execution environment and records
// cross-environment dependencies.
type Topology struct {
	Environments []TopologyEnvironment `json:"environments"`
}

// TopologyEnvironment represents one execution environment (local machine,
// local Docker context, local WSL2 distro, remote SSH host, or SSH tunnels).
type TopologyEnvironment struct {
	Kind     string            `json:"kind"`
	Label    string            `json:"label"`
	Subtitle string            `json:"subtitle,omitempty"`
	Stacks   []TopologyStack   `json:"stacks,omitempty"`
	Services []TopologyService `json:"services,omitempty"`
}

// TopologyStack is an expanded Compose stack inside an environment.
type TopologyStack struct {
	Name    string            `json:"name"`
	Status  string            `json:"status,omitempty"`
	Running int               `json:"running"`
	Total   int               `json:"total"`
	Members []TopologyService `json:"members"`
}

// TopologyService is one service entry inside a topology environment or stack.
type TopologyService struct {
	Name          string         `json:"name"`
	ShortName     string         `json:"short_name,omitempty"`
	Status        string         `json:"status,omitempty"`
	Ports         []int          `json:"ports,omitempty"`
	Forwards      []string       `json:"forwards,omitempty"`
	CrossEnvLinks []TopologyLink `json:"cross_env_links,omitempty"`
	StackServices int            `json:"stack_services,omitempty"`
}

// TopologyLink records a dependency edge crossing from one environment to another.
type TopologyLink struct {
	Environment string   `json:"environment"`
	Target      string   `json:"target"`
	Members     []string `json:"members,omitempty"`
}

// DescribeServiceTarget returns the normalized execution target for one service.
func DescribeServiceTarget(svc config.Service) ServiceTarget {
	var connName string
	var sshCfg *config.SSHConnectionConfig
	var wslCfg *config.WSLConnectionConfig
	var dockerCfg *config.DockerConnectionConfig
	var stackName, composeSvc string

	var isContainer bool
	if spec := svc.ComposeRuntime; spec != nil {
		connName = spec.ConnectionName
		sshCfg = spec.SSH
		wslCfg = spec.WSL
		dockerCfg = spec.Docker
		stackName = spec.StackName
		composeSvc = spec.ServiceName
		isContainer = true
	} else if spec := svc.ContainerRuntime; spec != nil {
		connName = spec.ConnectionName
		sshCfg = spec.SSH
		wslCfg = spec.WSL
		dockerCfg = spec.Docker
		isContainer = true
	} else if spec := svc.RemoteRuntime; spec != nil {
		connName = spec.ConnectionName
		sshCfg = spec.SSH
		wslCfg = spec.WSL
		dockerCfg = spec.Docker
		isContainer = spec.Container != ""
	}

	if sshCfg != nil {
		name, host := connName, sshCfg.Host
		if sshCfg.Port > 0 {
			host = net.JoinHostPort(strings.Trim(host, "[]"), fmt.Sprint(sshCfg.Port))
		}
		if name == "" {
			name, host = host, ""
		}
		if sshCfg.WSL != "" {
			host = strings.TrimSpace(host + "  WSL " + sshCfg.WSL)
		}
		return ServiceTarget{
			Kind:           "ssh",
			Label:          "SSH (" + name + ")",
			Subtitle:       host,
			Connection:     connName,
			WSLDistro:      sshCfg.WSL,
			ComposeStack:   stackName,
			ComposeService: composeSvc,
		}
	}
	if wslCfg != nil {
		name := connName
		sub := wslCfg.Distro
		if name == "" {
			name, sub = wslCfg.Distro, ""
		}
		label := "LOCAL WSL"
		if name != "" {
			label = "WSL (" + name + ")"
		}
		if sub == "" || sub == name {
			if name == "" {
				sub = "default distro"
			} else {
				sub = "local WSL"
			}
		}
		return ServiceTarget{
			Kind:           "wsl",
			Label:          label,
			Subtitle:       sub,
			Connection:     connName,
			WSLDistro:      wslCfg.Distro,
			ComposeStack:   stackName,
			ComposeService: composeSvc,
		}
	}
	if isContainer {
		kind := "docker"
		prefix := "DOCKER"
		localLabel := "LOCAL DOCKER"
		if config.IsPodman(dockerCfg) {
			kind = "podman"
			prefix = "PODMAN"
			localLabel = "LOCAL PODMAN"
		}
		if dockerCfg != nil && dockerCfg.Context != "" {
			return ServiceTarget{
				Kind:           kind,
				Label:          prefix + " (" + dockerCfg.Context + ")",
				Subtitle:       "context",
				Connection:     connName,
				DockerContext:  dockerCfg.Context,
				ComposeStack:   stackName,
				ComposeService: composeSvc,
			}
		}
		if dockerCfg != nil && dockerCfg.Host != "" {
			name := connName
			if name == "" {
				name = "custom"
			}
			return ServiceTarget{
				Kind:           kind,
				Label:          prefix + " (" + name + ")",
				Subtitle:       "host",
				Connection:     connName,
				ComposeStack:   stackName,
				ComposeService: composeSvc,
			}
		}
		return ServiceTarget{
			Kind:           kind,
			Label:          localLabel,
			Subtitle:       "default engine",
			Connection:     connName,
			ComposeStack:   stackName,
			ComposeService: composeSvc,
		}
	}
	if svc.ForwardRuntime != nil || strings.HasPrefix(svc.Command, "ssh -N ") {
		conn := ""
		subtitle := "local port forwards"
		if fwd := svc.ForwardRuntime; fwd != nil {
			conn = fwd.ConnectionName
			if fwd.SSH != nil {
				host := fwd.SSH.Host
				if fwd.SSH.Port > 0 {
					host = net.JoinHostPort(strings.Trim(host, "[]"), fmt.Sprint(fwd.SSH.Port))
				}
				if conn != "" {
					subtitle = conn + " (" + host + ")"
				} else {
					subtitle = host
				}
			}
		}
		return ServiceTarget{
			Kind:       "ssh_tunnel",
			Label:      "SSH TUNNELS",
			Subtitle:   subtitle,
			Connection: conn,
		}
	}
	return ServiceTarget{
		Kind:     "local",
		Label:    "LOCAL",
		Subtitle: "this machine",
	}
}

func targetEnvOrder(kind string) int {
	switch kind {
	case "local":
		return 0
	case "docker", "podman", "wsl":
		return 1
	case "ssh":
		return 2
	case "ssh_tunnel":
		return 3
	default:
		return 4
	}
}

// BuildTopologyFromConfig constructs a project topology purely from static
// configuration (used by offline CLI inspection before a runtime exists).
func BuildTopologyFromConfig(cfg *config.Config) Topology {
	if cfg == nil {
		return Topology{Environments: []TopologyEnvironment{}}
	}
	snapshots := make([]*ServiceSnapshot, 0, len(cfg.Services))
	for _, name := range cfg.ServiceNames() {
		svc := cfg.Services[name]
		snapshots = append(snapshots, &ServiceSnapshot{
			Name:   name,
			Config: svc,
		})
	}
	return buildTopology(snapshots, false)
}

// BuildTopologyFromSnapshots constructs a live project topology from runtime
// service snapshots (used by MCP and live CLI commands).
func BuildTopologyFromSnapshots(snapshots []*ServiceSnapshot) Topology {
	return buildTopology(snapshots, true)
}

type topologyEnvKey struct {
	kind     string
	label    string
	subtitle string
}

type topologyEnvBuilder struct {
	env      TopologyEnvironment
	order    int
	stacks   []string
	stackMap map[string][]*ServiceSnapshot
	singles  []*ServiceSnapshot
}

type topologyServiceRef struct {
	envLabel string
	envKey   topologyEnvKey
	target   string
	stack    string
}

func buildTopology(snapshots []*ServiceSnapshot, live bool) Topology {
	if len(snapshots) == 0 {
		return Topology{Environments: []TopologyEnvironment{}}
	}
	byKey := make(map[topologyEnvKey]*topologyEnvBuilder)
	byName := make(map[string]topologyServiceRef, len(snapshots))
	var builders []*topologyEnvBuilder

	for _, snap := range snapshots {
		if snap == nil {
			continue
		}
		target := DescribeServiceTarget(snap.Config)
		key := topologyEnvKey{kind: target.Kind, label: target.Label, subtitle: target.Subtitle}
		b, exists := byKey[key]
		if !exists {
			b = &topologyEnvBuilder{
				env: TopologyEnvironment{
					Kind:     target.Kind,
					Label:    target.Label,
					Subtitle: target.Subtitle,
				},
				order:    targetEnvOrder(target.Kind),
				stackMap: make(map[string][]*ServiceSnapshot),
			}
			byKey[key] = b
			builders = append(builders, b)
		}
		if spec := snap.Config.ComposeRuntime; spec != nil && !spec.IsStackRow && spec.StackName != snap.Name {
			stack := spec.StackName
			byName[snap.Name] = topologyServiceRef{envLabel: target.Label, envKey: key, target: stack, stack: stack}
			if _, seen := b.stackMap[stack]; !seen {
				b.stacks = append(b.stacks, stack)
			}
			b.stackMap[stack] = append(b.stackMap[stack], snap)
		} else {
			byName[snap.Name] = topologyServiceRef{envLabel: target.Label, envKey: key, target: snap.Name}
			b.singles = append(b.singles, snap)
		}
	}

	sort.SliceStable(builders, func(i, j int) bool {
		if builders[i].order != builders[j].order {
			return builders[i].order < builders[j].order
		}
		return builders[i].env.Label < builders[j].env.Label
	})

	result := Topology{Environments: make([]TopologyEnvironment, 0, len(builders))}
	for _, b := range builders {
		selfKey := topologyEnvKey{kind: b.env.Kind, label: b.env.Label, subtitle: b.env.Subtitle}
		for _, stackName := range b.stacks {
			members := b.stackMap[stackName]
			running := 0
			unhealthy := false
			var topoMembers []TopologyService
			for _, m := range members {
				short := m.Name
				if m.Config.ComposeRuntime != nil && m.Config.ComposeRuntime.ServiceName != "" {
					short = m.Config.ComposeRuntime.ServiceName
				}
				status := ""
				if live {
					status = m.State.Status.String()
					if m.State.Status == config.StatusRunning || m.State.Status == config.StatusUnhealthy {
						running++
					}
					if m.State.Status == config.StatusUnhealthy {
						unhealthy = true
					}
				}
				topoMembers = append(topoMembers, TopologyService{
					Name:          m.Name,
					ShortName:     short,
					Status:        status,
					Ports:         mergedTopologyPorts(m),
					CrossEnvLinks: resolveCrossEnvLinks(m.Config.DependsOn, selfKey, byName, byKey),
				})
			}
			stackStatus := ""
			if live {
				switch {
				case unhealthy:
					stackStatus = "unhealthy"
				case running == 0:
					stackStatus = "stopped"
				case running == len(members):
					stackStatus = "running"
				default:
					stackStatus = "partial"
				}
			}
			b.env.Stacks = append(b.env.Stacks, TopologyStack{
				Name:    stackName,
				Status:  stackStatus,
				Running: running,
				Total:   len(members),
				Members: topoMembers,
			})
		}

		for _, snap := range b.singles {
			status := ""
			if live {
				status = snap.State.Status.String()
			}
			stackServices := 0
			if spec := snap.Config.ComposeRuntime; spec != nil && spec.IsStackRow {
				stackServices = len(spec.StackServices)
			}
			var forwards []string
			if fwd := snap.Config.ForwardRuntime; fwd != nil {
				for _, f := range fwd.Forwards {
					forwards = append(forwards, f.Display())
				}
			}
			b.env.Services = append(b.env.Services, TopologyService{
				Name:          snap.Name,
				Status:        status,
				Ports:         mergedTopologyPorts(snap),
				Forwards:      forwards,
				CrossEnvLinks: resolveCrossEnvLinks(snap.Config.DependsOn, selfKey, byName, byKey),
				StackServices: stackServices,
			})
		}
		result.Environments = append(result.Environments, b.env)
	}
	return result
}

func mergedTopologyPorts(snap *ServiceSnapshot) []int {
	if snap == nil {
		return nil
	}
	seen := make(map[int]bool, len(snap.Config.Ports)+len(snap.DetectedPorts))
	ports := make([]int, 0, len(snap.Config.Ports)+len(snap.DetectedPorts))
	for _, p := range snap.Config.Ports {
		if p > 0 && !seen[p] {
			seen[p] = true
			ports = append(ports, p)
		}
	}
	for _, p := range snap.DetectedPorts {
		if p > 0 && !seen[p] {
			seen[p] = true
			ports = append(ports, p)
		}
	}
	sort.Ints(ports)
	return ports
}

func resolveCrossEnvLinks(deps []string, selfKey topologyEnvKey, byName map[string]topologyServiceRef, byKey map[topologyEnvKey]*topologyEnvBuilder) []TopologyLink {
	if len(deps) == 0 {
		return nil
	}
	type linkKey struct {
		env    string
		target string
	}
	var order []linkKey
	members := make(map[linkKey][]string)
	refs := make(map[linkKey]topologyServiceRef)
	for _, dep := range deps {
		ref, ok := byName[dep]
		if !ok || ref.envKey == selfKey {
			continue
		}
		k := linkKey{env: ref.envLabel, target: ref.target}
		if _, exists := members[k]; !exists {
			order = append(order, k)
			refs[k] = ref
		}
		members[k] = append(members[k], dep)
	}
	if len(order) == 0 {
		return nil
	}
	out := make([]TopologyLink, 0, len(order))
	for _, k := range order {
		ref := refs[k]
		link := TopologyLink{Environment: k.env, Target: k.target}
		if ref.stack != "" {
			if b := byKey[ref.envKey]; b != nil && len(members[k]) < len(b.stackMap[ref.stack]) {
				link.Members = members[k]
			}
		}
		out = append(out, link)
	}
	return out
}
