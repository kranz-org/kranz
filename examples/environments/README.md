# Environments: Docker, Podman, WSL2, and SSH

This directory contains two examples for multi-environment workflows:

| Config | What it shows |
| --- | --- |
| `kranz.yaml` | Starter project: local process, local Podman container and `exec` worker, plus optional Docker Compose (`compose.yaml`) and remote SSH stack |
| `hybrid-ssh-wsl.yaml` | Topology showcase: local process, Docker Compose, remote SSH → WSL2 Compose with port forwards, remote Podman over SSH, plain SSH command, `docker exec`, and a standalone SSH tunnel |

## Quick start

Inspect the full multi-environment topology offline from the repository root:

```bash
./bin/kranz-dev -f examples/environments/hybrid-ssh-wsl.yaml topology
./bin/kranz-dev -f examples/environments/hybrid-ssh-wsl.yaml
```

To run the local starter with Podman:

```bash
podman machine init   # once, if no default Podman machine exists
podman machine start

./bin/kranz-dev -f examples/environments/kranz.yaml
```

1. Select `podman-api`, press `Enter` to expand its actions, select `setup`, and press `s` to create `demo-podman-api`.
2. Start services with `s` (or `a` → `s`).
3. Press `Ctrl+P`, then `2` to inspect **Environments**.
