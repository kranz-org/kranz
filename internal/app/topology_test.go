package app

import (
	"testing"

	"github.com/kranz-org/kranz/internal/config"
)

func TestBuildTopologyFromConfigGroupsEnvironmentsAndLinks(t *testing.T) {
	yamlCfg := `
project: Shop
connections:
  local-docker:
    docker:
      context: orbstack
  wsl-dev:
    wsl:
      distro: Ubuntu
  dev-box:
    ssh:
      host: dev.example.internal
      port: 2222
compose:
  backend:
    connection: dev-box
    dir: /workspace/shop
    services: [api, db]
services:
  cache:
    connection: local-docker
    docker:
      container: shop-redis
  worker:
    connection: wsl-dev
    docker:
      container: shop-worker
  web:
    command: echo web
    ports: [3000]
    depends_on: [backend, cache]
`
	cfg, err := config.LoadBytes("kranz.yaml", []byte(yamlCfg))
	if err != nil {
		t.Fatalf("LoadBytes failed: %v", err)
	}

	topo := BuildTopologyFromConfig(cfg)
	if len(topo.Environments) != 4 {
		t.Fatalf("expected 4 environments (local, docker, wsl, ssh), got %d: %+v", len(topo.Environments), topo.Environments)
	}
	if topo.Environments[0].Kind != "local" {
		t.Fatalf("expected LOCAL first, got %+v", topo.Environments[0])
	}
	web := topo.Environments[0].Services[0]
	if web.Name != "web" || len(web.Ports) != 1 || web.Ports[0] != 3000 {
		t.Fatalf("unexpected local service entry: %+v", web)
	}
	if len(web.CrossEnvLinks) != 2 {
		t.Fatalf("expected 2 cross-environment links from web, got %+v", web.CrossEnvLinks)
	}
}

func TestDescribeServiceTargetPodmanAndRemoteRuntime(t *testing.T) {
	yamlCfg := `
project: Shop
connections:
  pm:
    docker:
      engine: podman
  lab:
    ssh:
      host: lab.example
  ubuntu:
    wsl:
      distro: Ubuntu
services:
  pm-cache:
    connection: pm
    docker:
      container: redis
  pm-exec:
    connection: pm
    docker:
      container: worker
    command: ./run.sh
  ssh-cmd:
    connection: lab
    command: npm run dev
  wsl-cmd:
    connection: ubuntu
    command: go run ./cmd/api
`
	cfg, err := config.LoadBytes("kranz.yaml", []byte(yamlCfg))
	if err != nil {
		t.Fatalf("LoadBytes failed: %v", err)
	}
	if got := DescribeServiceTarget(cfg.Services["pm-cache"]); got.Kind != "podman" || got.Label != "LOCAL PODMAN" {
		t.Fatalf("unexpected podman container target: %+v", got)
	}
	if got := DescribeServiceTarget(cfg.Services["pm-exec"]); got.Kind != "podman" || got.Label != "LOCAL PODMAN" {
		t.Fatalf("unexpected podman exec target: %+v", got)
	}
	if got := DescribeServiceTarget(cfg.Services["ssh-cmd"]); got.Kind != "ssh" || got.Label != "SSH (lab)" {
		t.Fatalf("unexpected ssh command target: %+v", got)
	}
	if got := DescribeServiceTarget(cfg.Services["wsl-cmd"]); got.Kind != "wsl" || got.Label != "WSL (ubuntu)" {
		t.Fatalf("unexpected wsl command target: %+v", got)
	}
}
