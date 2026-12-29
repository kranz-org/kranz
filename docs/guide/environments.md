# Environments: Docker, Podman, WSL2, and SSH

Modern development stacks rarely live in a single shell. An API might run
locally, Postgres and Redis in Docker or Podman Compose, a worker inside a
container, and a shared staging service over SSH or WSL2.

Kranz coordinates all of these from one `kranz.yaml`, with one
project-scoped supervisor and no global daemon, so your TUI, CLI, and coding
agent (MCP) share one view of the whole stack.

<div class="demo-frame">

![Project topology modal showing local, Docker, Podman, WSL2, SSH, and SSH tunnel environments](../assets/project-topology.gif)

</div>

## Reusable `connections`

Define named targets under `connections` and reference them from `compose` or
`services`:

```yaml
connections:
  podman:
    docker:
      engine: podman

  orbstack:
    docker:
      context: orbstack

  wsl-dev:
    wsl:
      distro: Ubuntu

  remote-box:
    ssh:
      host: workstation.example
      user: dev
      wsl: Ubuntu
    docker: {}
```

Supported connection combinations:

| Target | Configuration |
| --- | --- |
| Local Docker / context | `docker: {}` or `docker: { context: orbstack }` |
| Local Podman | `docker: { engine: podman }` |
| Local WSL2 (on Windows) | `wsl: { distro: Ubuntu }` |
| Remote SSH host | `ssh: { host: vps.example, port: 2222 }` |
| Remote Docker or Podman over SSH | `ssh: { ... }` + `docker: { engine: docker\|podman }` |
| Remote WSL2 over SSH | `ssh: { host: workstation.example, wsl: Ubuntu }` + optional `docker: {}` |

## Compose stacks

Attach a Docker or Podman Compose project under `compose:`:

```yaml
compose:
  infra:
    connection: orbstack
    dir: ./docker
    files: [compose.yaml]
    services: [postgres, redis]
    stop_mode: stop   # or "down"
```

- Kranz groups stack members under a collapsible row in the TUI and starts or
  stops them in batches while preserving cross-service dependencies.
- Container state, health, restart count, published/exposed ports, and logs
  are read directly via the Docker/Podman Engine API (falling back to CLI when
  needed).

## Standalone containers, `exec`, and SSH tunnels

On any service under `services:`:

- **Standalone container**: set `connection` + `docker.container` (without
  `command`) to start, stop, inspect, and stream logs for an existing
  container.
- **Command inside a container**: set `connection` + `docker.container` +
  `command` (with optional `user` and `workdir`) to run `docker exec` or
  `podman exec`.
- **Remote SSH or WSL2 command**: set `connection` + `command` to run a
  process over SSH or inside WSL2.
- **SSH port forwards**: add `forward: ["15432:5432", "18080:127.0.0.1:8080"]`
  to any SSH-backed service (creating a companion forward service) or define a
  standalone tunnel service with only `connection` and `forward`.

## Inspecting topology and environments

- **Project topology (`g`)**: press `g` in the TUI, run `kranz topology`, or
  call MCP `topology` (`kranz://topology`) to see every environment, Compose
  stack, port forward, and cross-environment dependency arrow (`→`).
- **Environments resource view (`Ctrl+P` → `2`)**: compare host capacity and
  whole-machine/VM load (**System**) against **This project** across local
  processes, Docker, and Podman.
- **Ports (`kranz ports`)**: show published and exposed container mappings
  alongside local listeners without probing local sockets for remote
  containers.

Next: try the [Environments & topology examples](../examples/environments) or
check the [Configuration reference](../reference/configuration).
