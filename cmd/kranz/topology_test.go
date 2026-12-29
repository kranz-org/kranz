package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTopologyCommandTextAndJSON(t *testing.T) {
	dir := t.TempDir()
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
services:
  web:
    command: echo web
    ports: [3000]
    depends_on: [backend]
`
	if err := os.WriteFile(filepath.Join(dir, "kranz.yaml"), []byte(yamlCfg), 0o600); err != nil {
		t.Fatalf("write kranz.yaml: %v", err)
	}

	text := runInspection(t, dir, "topology")
	for _, want := range []string{"LOCAL", "web", ":3000", "SSH (dev-box)", "backend", "api", "db", "-> SSH (dev-box) / backend"} {
		if !strings.Contains(text, want) {
			t.Fatalf("kranz topology text missing %q:\n%s", want, text)
		}
	}

	rawJSON := runInspection(t, dir, "topology", "--output", "json")
	var envelope struct {
		Data struct {
			Environments []struct {
				Kind  string `json:"kind"`
				Label string `json:"label"`
			} `json:"environments"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(rawJSON), &envelope); err != nil {
		t.Fatalf("decode topology json: %v\n%s", err, rawJSON)
	}
	if len(envelope.Data.Environments) != 2 {
		t.Fatalf("expected 2 environments in JSON, got %+v", envelope.Data.Environments)
	}

	servicesJSON := runInspection(t, dir, "services", "--output", "json")
	if !strings.Contains(servicesJSON, `"kind":"ssh"`) || !strings.Contains(servicesJSON, `"compose_stack":"backend"`) {
		t.Fatalf("kranz services --output json missing target metadata:\n%s", servicesJSON)
	}
}
