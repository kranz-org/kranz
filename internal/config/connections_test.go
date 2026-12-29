package config

import (
	"strings"
	"testing"
)

func TestParseForwardSpec(t *testing.T) {
	tests := []struct {
		raw     string
		want    string
		wantErr bool
	}{
		{raw: "15432:5432", want: "127.0.0.1:15432:127.0.0.1:5432"},
		{raw: "15432:10.0.0.5:5432", want: "127.0.0.1:15432:10.0.0.5:5432"},
		{raw: "0.0.0.0:15432:db.internal:5432", want: "0.0.0.0:15432:db.internal:5432"},
		{raw: "", wantErr: true},
		{raw: "70000:5432", wantErr: true},
		{raw: "15432", wantErr: true},
		{raw: "not-an-ip:15432:127.0.0.1:5432", wantErr: true},
	}

	for _, tc := range tests {
		got, err := ParseForwardSpec(tc.raw)
		if tc.wantErr {
			if err == nil {
				t.Errorf("ParseForwardSpec(%q) expected error, got %+v", tc.raw, got)
			}
			continue
		}
		if err != nil {
			t.Fatalf("ParseForwardSpec(%q) unexpected error: %v", tc.raw, err)
		}
		if got.SSHArg() != tc.want {
			t.Errorf("ParseForwardSpec(%q) = %q, want %q", tc.raw, got.SSHArg(), tc.want)
		}
	}
}

func TestExpandComposeServicesModeAndDependsOn(t *testing.T) {
	yamlCfg := `
project: Shop
connections:
  dev-box:
    ssh:
      host: dev.example.internal
      user: dev
      port: 2222
compose:
  backend:
    description: Remote backend stack
    connection: dev-box
    dir: /workspace/shop
    command: docker-compose
    services: [api, web]
    tags: [infra, remote]
    stop_mode: down
    forward:
      - "15432:5432"
services:
  frontend:
    command: echo frontend
    depends_on: [backend]
    dependency_conditions:
      backend:
        condition: process_started
`
	cfg, err := LoadBytes("kranz.yaml", []byte(yamlCfg))
	if err != nil {
		t.Fatalf("LoadBytes failed: %v", err)
	}

	for _, name := range []string{"backend/api", "backend/web", "backend/forward", "frontend"} {
		if _, ok := cfg.Services[name]; !ok {
			t.Fatalf("expected service %q to be created, got keys: %v", name, cfg.ServiceNames())
		}
	}

	apiSvc := cfg.Services["backend/api"]
	if !apiSvc.IsDetached() {
		t.Fatalf("expected backend/api to use detached supervision")
	}
	if apiSvc.StopOnExitEnabled() {
		t.Fatalf("expected backend/api stop_on_exit to default to false")
	}
	if apiSvc.ComposeRuntime == nil || apiSvc.ComposeRuntime.ServiceName != "api" || apiSvc.ComposeRuntime.IsStackRow {
		t.Fatalf("unexpected ComposeRuntime on backend/api: %+v", apiSvc.ComposeRuntime)
	}
	if apiSvc.ComposeRuntime.StopMode != "down" {
		t.Fatalf("expected stop_mode=down, got %q", apiSvc.ComposeRuntime.StopMode)
	}
	if !strings.Contains(apiSvc.Lifecycle.Start.Command, "ssh") || !strings.Contains(apiSvc.Lifecycle.Start.Command, "2222") {
		t.Fatalf("expected SSH start command with port 2222, got: %s", apiSvc.Lifecycle.Start.Command)
	}
	if !strings.Contains(apiSvc.Lifecycle.Start.Command, "docker-compose up -d api") {
		t.Fatalf("expected docker-compose up -d api, got: %s", apiSvc.Lifecycle.Start.Command)
	}

	fwdSvc := cfg.Services["backend/forward"]
	if fwdSvc.IsDetached() {
		t.Fatalf("expected backend/forward to use process supervision")
	}
	if len(fwdSvc.Ports) != 1 || fwdSvc.Ports[0] != 15432 {
		t.Fatalf("expected forward local port 15432, got %v", fwdSvc.Ports)
	}
	if !strings.Contains(fwdSvc.Command, "-L 127.0.0.1:15432:127.0.0.1:5432") {
		t.Fatalf("unexpected SSH forward command: %s", fwdSvc.Command)
	}

	frontend := cfg.Services["frontend"]
	if len(frontend.DependsOn) != 3 {
		t.Fatalf("expected frontend depends_on to expand to 3 backend services, got %v", frontend.DependsOn)
	}
	for _, dep := range []string{"backend/api", "backend/web", "backend/forward"} {
		if cond := frontend.DependencyConditions[dep].Condition; cond != DependencyStarted {
			t.Errorf("expected expanded dependency_condition for %q = %q, got %q", dep, DependencyStarted, cond)
		}
	}
}

func TestExpandComposeStackMode(t *testing.T) {
	yamlCfg := `
project: Shop
connections:
  local-docker:
    docker:
      context: orbstack
compose:
  infra:
    connection: local-docker
    dir: ./docker
    mode: stack
    services: [postgres, redis]
    stop_mode: stop
    tags: [infra]
services:
  app:
    command: echo app
    depends_on: [infra]
`
	cfg, err := LoadBytes("kranz.yaml", []byte(yamlCfg))
	if err != nil {
		t.Fatalf("LoadBytes failed: %v", err)
	}
	infra, ok := cfg.Services["infra"]
	if !ok {
		t.Fatalf("expected stack service 'infra'")
	}
	if infra.ComposeRuntime == nil || !infra.ComposeRuntime.IsStackRow {
		t.Fatalf("expected IsStackRow=true, got %+v", infra.ComposeRuntime)
	}
	if !strings.Contains(infra.Lifecycle.Start.Command, "docker --context orbstack compose up -d postgres redis") {
		t.Fatalf("expected cross-platform docker --context orbstack compose in start command: %s", infra.Lifecycle.Start.Command)
	}
}

func TestExpandStandaloneForwardAndDockerContainer(t *testing.T) {
	yamlCfg := `
project: Shop
connections:
  dev-box:
    ssh:
      host: dev-server
      wsl: Ubuntu
services:
  db-tunnel:
    connection: dev-box
    forward:
      - "15432:5432"
  cache:
    connection: dev-box
    docker:
      container: shop-redis
`
	cfg, err := LoadBytes("kranz.yaml", []byte(yamlCfg))
	if err != nil {
		t.Fatalf("LoadBytes failed: %v", err)
	}

	tunnel := cfg.Services["db-tunnel"]
	if tunnel.HealthCheck == nil || tunnel.HealthCheck.Readiness == nil || tunnel.HealthCheck.Readiness.Port != 15432 {
		t.Fatalf("expected auto TCP readiness on port 15432, got %+v", tunnel.HealthCheck)
	}
	if tunnel.Availability.Restart != "on_failure" {
		t.Fatalf("expected auto restart on_failure for tunnel, got %q", tunnel.Availability.Restart)
	}

	cache := cfg.Services["cache"]
	if target := cache.ContainerRuntime; target == nil || target.Container != "shop-redis" || target.ConnectionName != "dev-box" || target.SSH == nil || target.SSH.WSL != "Ubuntu" || cache.ComposeRuntime != nil {
		t.Fatal("standalone container lost its SSH target or became a Compose stack")
	}
	if !cache.IsDetached() || cache.Lifecycle.Start == nil || !strings.Contains(cache.Lifecycle.Start.Command, "wsl.exe -d Ubuntu") {
		t.Fatalf("expected WSL-wrapped docker start command, got %+v", cache.Lifecycle.Start)
	}
}

func TestExpandLocalWSLConnectionAndMultiFileCompose(t *testing.T) {
	yamlCfg := `
project: Shop
connections:
  wsl-dev:
    wsl:
      distro: Ubuntu
      user: dev
compose:
  backend:
    connection: wsl-dev
    dir: /workspace/shop
    files: [docker-compose.yml, docker-compose.override.yml]
    services: [api, db]
services:
  cache:
    connection: wsl-dev
    docker:
      container: shop-redis
`
	cfg, err := LoadBytes("kranz.yaml", []byte(yamlCfg))
	if err != nil {
		t.Fatalf("LoadBytes failed: %v", err)
	}

	api := cfg.Services["backend/api"]
	if api.ComposeRuntime == nil || api.ComposeRuntime.WSL == nil || api.ComposeRuntime.WSL.Distro != "Ubuntu" {
		t.Fatalf("expected WSL metadata on backend/api, got %+v", api.ComposeRuntime)
	}
	if !strings.Contains(api.Lifecycle.Start.Command, "wsl.exe -d Ubuntu -u dev -- sh -lc") {
		t.Fatalf("expected local wsl.exe wrapper, got: %s", api.Lifecycle.Start.Command)
	}
	if !strings.Contains(api.Lifecycle.Start.Command, "-f docker-compose.yml -f docker-compose.override.yml") {
		t.Fatalf("expected multi-file -f flags, got: %s", api.Lifecycle.Start.Command)
	}

	cache := cfg.Services["cache"]
	if cache.ContainerRuntime == nil || cache.ContainerRuntime.WSL == nil {
		t.Fatalf("expected ContainerRuntime.WSL on cache, got %+v", cache.ContainerRuntime)
	}
	if !strings.Contains(cache.Lifecycle.Start.Command, "wsl.exe -d Ubuntu -u dev -- sh -lc") {
		t.Fatalf("expected local wsl.exe docker start command, got: %s", cache.Lifecycle.Start.Command)
	}
}

func TestWindowsCommandGeneration(t *testing.T) {
	origGOOS := hostGOOS
	hostGOOS = "windows"
	t.Cleanup(func() { hostGOOS = origGOOS })

	sshCmd := BuildSSHCommand(&SSHConnectionConfig{Host: "dev-server", Port: 2222}, "docker ps", true)
	if strings.Contains(sshCmd, "ControlMaster") || strings.Contains(sshCmd, "ControlPath") {
		t.Fatalf("Windows SSH command must not include Unix ControlMaster/ControlPath: %s", sshCmd)
	}

	composeCmd := BuildComposeCommandWithWSL(nil, nil, &DockerConnectionConfig{Context: "desktop-linux"}, `C:\workspace\shop`, nil, "", "", []string{"up", "-d"}, true)
	if !strings.Contains(composeCmd, "Set-Location -LiteralPath ") || !strings.Contains(composeCmd, "docker --context desktop-linux compose up -d") {
		t.Fatalf("unexpected Windows local compose command: %s", composeCmd)
	}

	statusCmd := buildContainerStatusCommand(nil, nil, &DockerConnectionConfig{Context: "desktop-linux"}, "shop-redis")
	if !strings.Contains(statusCmd, "powershell -NoProfile -EncodedCommand ") || strings.Contains(statusCmd, "out=$(") {
		t.Fatalf("expected PowerShell encoded container status check on Windows, got: %s", statusCmd)
	}
}

func TestConnectionRejectsBothSSHAndTopLevelWSL(t *testing.T) {
	yamlCfg := `
project: Shop
connections:
  bad:
    ssh:
      host: dev-server
    wsl:
      distro: Ubuntu
services:
  app:
    command: echo hi
`
	if _, err := LoadBytes("kranz.yaml", []byte(yamlCfg)); err == nil {
		t.Fatal("expected error when connection sets both ssh and top-level wsl")
	}
}

func TestRedactedCopyRedactsDockerHostCredentials(t *testing.T) {
	cfg := &Config{
		Project: "Shop",
		Connections: map[string]Connection{
			"remote": {Docker: &DockerConnectionConfig{Host: "tcp://admin:supersecret@docker.example:2376"}},
		},
		Services: map[string]Service{
			"app": {Command: "echo hi"},
		},
		ServiceOrder: []string{"app"},
	}
	redacted, err := RedactedCopy(cfg)
	if err != nil {
		t.Fatalf("RedactedCopy failed: %v", err)
	}
	if got := redacted.Connections["remote"].Docker.Host; got != "[redacted]" {
		t.Fatalf("expected credential docker host to be redacted, got %q", got)
	}
}

func TestDockerLogSSHMastersDoNotShareLifecycleChannels(t *testing.T) {
	orig := hostGOOS
	hostGOOS = "linux"
	t.Cleanup(func() { hostGOOS = orig })
	ssh := &SSHConnectionConfig{Host: "lab.example", WSL: "Linux"}
	docker := &DockerConnectionConfig{Context: "local"}
	args := []string{"system", "dial-stdio"}
	control := BuildDockerCommand(ssh, docker, args, true)
	a := BuildDockerLogCommand(ssh, nil, docker, args, 1)
	b := BuildDockerLogCommand(ssh, nil, docker, args, 2)
	if a == b || a == control || !strings.Contains(a, "wsl.exe -d Linux") || !strings.Contains(a, "docker --context local system dial-stdio") {
		t.Error("log channels need separate SSH masters and the same Docker target")
	}
}

func TestPodmanConnectionsAndCompose(t *testing.T) {
	yaml := `
project: shop
connections:
  pm:
    docker:
      engine: podman
      context: podman-machine-default
  remote-pm:
    ssh:
      host: lab.example
    docker:
      engine: podman
compose:
  backend:
    connection: pm
    dir: /workspace/shop
    services: [api]
services:
  cache:
    connection: remote-pm
    docker:
      container: redis
`
	cfg, err := LoadBytes("kranz.yaml", []byte(yaml))
	if err != nil {
		t.Fatalf("LoadBytes failed: %v", err)
	}
	api := cfg.Services["backend/api"]
	if !strings.Contains(api.Lifecycle.Start.Command, "podman --connection podman-machine-default compose up -d api") {
		t.Fatalf("unexpected podman compose command: %s", api.Lifecycle.Start.Command)
	}
	cache := cfg.Services["cache"]
	if !strings.Contains(cache.Lifecycle.Start.Command, "podman start redis") {
		t.Fatalf("unexpected remote podman start command: %s", cache.Lifecycle.Start.Command)
	}
	dial := BuildEngineDialCommand(&SSHConnectionConfig{Host: "lab.example"}, nil, &DockerConnectionConfig{Engine: "podman"}, 0)
	if strings.Contains(dial, "dial-stdio") || !strings.Contains(dial, "podman info") {
		t.Fatalf("expected podman remote socket stdio bridge, got: %s", dial)
	}
	tcpDial := BuildEngineDialCommand(&SSHConnectionConfig{Host: "lab.example"}, nil, &DockerConnectionConfig{Engine: "podman", Host: "tcp://127.0.0.1:8080"}, 0)
	if !strings.Contains(tcpDial, "TCP:127.0.0.1:8080") {
		t.Fatalf("expected podman TCP bridge, got: %s", tcpDial)
	}
}

func TestRemoteCommandServicesAndContainerExec(t *testing.T) {
	yaml := `
project: shop
connections:
  lab:
    ssh:
      host: lab.example
  ubuntu:
    wsl:
      distro: Ubuntu
  pm:
    docker:
      engine: podman
services:
  remote-worker:
    connection: lab
    dir: /workspace/shop
    command: npm run worker
    forward:
      - 8080:8080
  wsl-dev:
    connection: ubuntu
    dir: /workspace/shop
    command: go run ./cmd/server
  container-job:
    connection: lab
    docker:
      container: web
      user: app
      workdir: /app
    command: bundle exec sidekiq
  podman-job:
    connection: pm
    docker:
      container: worker
    command: ./run.sh
`
	cfg, err := LoadBytes("kranz.yaml", []byte(yaml))
	if err != nil {
		t.Fatalf("LoadBytes failed: %v", err)
	}
	rw := cfg.Services["remote-worker"]
	if rw.RemoteRuntime == nil || rw.RemoteRuntime.SSH == nil {
		t.Fatal("expected RemoteRuntime SSH metadata")
	}
	if !strings.Contains(rw.Command, "cd /workspace/shop && npm run worker") || !strings.Contains(rw.Lifecycle.Start.Command, "cd /workspace/shop && npm run worker") {
		t.Fatalf("unexpected remote SSH command: %q (start=%q, dir=%q)", rw.Command, rw.Lifecycle.Start.Command, rw.Dir)
	}
	if _, ok := cfg.Services["remote-worker/forward"]; !ok {
		t.Fatal("expected companion forward service for remote-worker")
	}
	wd := cfg.Services["wsl-dev"]
	if wd.RemoteRuntime == nil || wd.RemoteRuntime.WSL == nil || !strings.Contains(wd.Command, "wsl.exe -d Ubuntu") {
		t.Fatalf("unexpected WSL command service: %q", wd.Command)
	}
	cj := cfg.Services["container-job"]
	if cj.RemoteRuntime == nil || cj.RemoteRuntime.Container != "web" || !strings.Contains(cj.Command, "docker exec -u app -w /app web sh -lc") {
		t.Fatalf("unexpected container exec command: %q", cj.Command)
	}
	pj := cfg.Services["podman-job"]
	if pj.RemoteRuntime == nil || pj.RemoteRuntime.Container != "worker" || !strings.Contains(pj.Command, "podman exec worker sh -lc") {
		t.Fatalf("unexpected podman exec command: %q", pj.Command)
	}
}

func TestRedactedCopyRedactsExpandedCommandCredentials(t *testing.T) {
	yamlCfg := `
project: Shop
connections:
  remote:
    docker:
      host: tcp://admin:topsecret@docker.example:2376
compose:
  app:
    connection: remote
    dir: /workspace/shop
    services: [api]
`
	cfg, err := LoadBytes("kranz.yaml", []byte(yamlCfg))
	if err != nil {
		t.Fatalf("LoadBytes failed: %v", err)
	}
	redacted, err := RedactedCopy(cfg)
	if err != nil {
		t.Fatalf("RedactedCopy failed: %v", err)
	}
	if redacted.Connections["remote"].Docker.Host != "[redacted]" {
		t.Fatalf("expected connection host redacted, got %q", redacted.Connections["remote"].Docker.Host)
	}
	startCmd := redacted.Services["app/api"].Lifecycle.Start.Command
	if strings.Contains(startCmd, "topsecret") {
		t.Fatalf("expanded command leaked password: %q", startCmd)
	}
}

func TestConnectionRejectsLeadingDashSSHHostAndInvalidStopMode(t *testing.T) {
	if _, err := LoadBytes("kranz.yaml", []byte(`
project: Shop
connections:
  bad:
    ssh:
      host: -oProxyCommand=evil
`)); err == nil {
		t.Fatal("expected ssh.host starting with '-' to be rejected")
	}

	if _, err := LoadBytes("kranz.yaml", []byte(`
project: Shop
services:
  api:
    docker:
      compose_dir: /workspace/shop
      service: api
      stop_mode: destroy
`)); err == nil {
		t.Fatal("expected invalid docker.stop_mode to be rejected")
	}
}
