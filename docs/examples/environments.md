# Environments & topology

Explore multi-environment workflows combining local processes, Docker, Podman,
WSL2, remote SSH hosts, `docker exec` / `podman exec`, and SSH port forwards.

<div class="demo-frame">

![Project topology modal showing local, Docker, Podman, WSL2, SSH, and SSH tunnel environments](../assets/project-topology.gif)

</div>

## Available configs

Both configs live under `examples/environments/` and use synthetic targets so
you can inspect topology and configuration safely without external credentials:

| Config | What it shows |
| --- | --- |
| `kranz.yaml` | Starter project: local process, local Podman container and `exec` worker, plus optional Docker Compose (`compose.yaml`) and remote SSH stack |
| `hybrid-ssh-wsl.yaml` | Topology showcase: local process, Docker Compose, remote SSH → WSL2 Compose with port forwards, remote Podman over SSH, plain SSH command, `docker exec`, and a standalone SSH tunnel |

## Inspect topology offline (no Docker or SSH required)

From the repository root, inspect the environment map from the CLI or in the
TUI:

```bash
make dev
./bin/kranz-dev -f examples/environments/hybrid-ssh-wsl.yaml topology
./bin/kranz-dev -f examples/environments/hybrid-ssh-wsl.yaml topology --output json
./bin/kranz-dev -f examples/environments/hybrid-ssh-wsl.yaml
```

In the TUI:

1. Press `Enter` on a Compose stack row (`local-infra`, `remote-wsl-stack`) to
   expand or collapse its member containers.
2. Press `g` to open **Project topology** and inspect every environment,
   port forward, and cross-environment dependency arrow (`→`).
3. Press `Shift+G` to open the dependency viewer for the focused service.

## Run the local starter with Podman

If you have Podman installed locally:

```bash
podman machine init   # once, if no default Podman machine exists
podman machine start

./bin/kranz-dev -f examples/environments/kranz.yaml
```

1. Select `podman-api`, press `Enter` to expand its actions, select `setup`,
   and press `s` to create the demo container.
2. Start services with `s` (or `a` → `s`).
3. Press `Ctrl+P`, then `2` to inspect **Environments**.
4. Press `q` and confirm shutdown when done.

See the [Environments guide](../guide/environments),
[TUI controls](../reference/controls), and [CLI reference](../reference/cli).
