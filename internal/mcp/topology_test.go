package mcp

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/kranz-org/kranz/internal/app"
	"github.com/kranz-org/kranz/internal/config"
)

func TestTopologyToolAndResource(t *testing.T) {
	yamlCfg := `
project: Shop
connections:
  dev-box:
    ssh:
      host: dev.example.internal
      port: 2222
compose:
  backend:
    connection: dev-box
    dir: /workspace/shop
    services: [api, db]
    logs: false
services:
  web:
    command: echo web
    ports: [3000]
    depends_on: [backend]
`
	cfg, err := config.LoadBytes("kranz.yaml", []byte(yamlCfg))
	if err != nil {
		t.Fatalf("LoadBytes failed: %v", err)
	}
	local := app.NewLocal(cfg, nil, app.Options{SessionID: "session-topo"})
	t.Cleanup(func() { _ = local.Shutdown() })
	server := NewServerForRuntime(local, SessionIdentity{ID: "session-topo", Name: "shop", Project: "Shop", ProtocolVersion: 2}, bytes.NewReader(nil), &bytes.Buffer{}, &bytes.Buffer{})

	toolResp := testTool(t, server, "topology", `{}`)
	raw, _ := json.Marshal(toolResp)
	if !strings.Contains(string(raw), `"SSH (dev-box)"`) || !strings.Contains(string(raw), `"backend"`) {
		t.Fatalf("topology tool missing expected environments: %s", raw)
	}

	resResp := testResource(t, server, "kranz://topology")
	resRaw, _ := json.Marshal(resResp)
	if !strings.Contains(string(resRaw), `"SSH (dev-box)"`) {
		t.Fatalf("kranz://topology resource missing expected environment: %s", resRaw)
	}

	statusResp := testTool(t, server, "status", `{}`)
	statusRaw, _ := json.Marshal(statusResp)
	if !strings.Contains(string(statusRaw), `"compose_stack":"backend"`) {
		t.Fatalf("status tool missing target metadata: %s", statusRaw)
	}
}
