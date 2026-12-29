<p align="center">
  <img src="docs/assets/logo.svg" width="190" alt="Kranz logo">
</p>

<h1 align="center">Kranz</h1>

<p align="center">
  <strong>Run your dev stack across local processes, containers, and SSH. Let your coding agent join it.</strong>
</p>

<p align="center">
  <a href="https://github.com/kranz-org/kranz/actions/workflows/ci.yml"><img src="https://github.com/kranz-org/kranz/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
  <a href="https://github.com/kranz-org/kranz/actions/workflows/docs.yml"><img src="https://github.com/kranz-org/kranz/actions/workflows/docs.yml/badge.svg" alt="Documentation"></a>
  <a href="https://github.com/kranz-org/kranz/releases"><img src="https://img.shields.io/github/v/release/kranz-org/kranz?display_name=tag&amp;sort=semver" alt="GitHub release"></a>
  <a href="LICENSE"><img src="https://img.shields.io/github/license/kranz-org/kranz" alt="MIT license"></a>
</p>

Kranz is a development stack orchestrator for the terminal. Start local
processes alongside Docker or Podman Compose stacks, standalone containers,
WSL2, and remote SSH services in dependency order, and inspect their topology,
health, ports, logs, and resource usage from a keyboard-first TUI or CLI.
Through MCP, a coding agent joins the same running stack you see in the TUI.

<p align="center">
  <img src="docs/assets/mcp-shared-runtime.gif" alt="The Kranz TUI shows the live stack beside an MCP client that restarts the API and waits for readiness.">
</p>

<p align="center">
  <a href="docs/examples/mcp-shared-runtime.md">Try the shared-runtime demo</a>
</p>

## TUI, CLI, and MCP

Kranz exposes each runtime through three views:

- **TUI** — the keyboard-first operator view for services, details, logs,
  resource usage, lifecycle plans, actions, health history, and notifications;
- **CLI** — the terminal and scripting view, including stable JSON results;
- **MCP** — the coding-agent view over the same application operations.

Each project runtime has a user-level supervisor. A service restarted by a
command or coding agent updates in the open TUI. Keep local processes,
Docker or Podman Compose stacks, WSL2 workloads, and SSH tunnels in one
workspace instead of juggling terminal tabs and ad-hoc scripts. See
[Environments & topology](docs/examples/environments.md) for runnable setups
and a topology walkthrough.

Large workspaces can compose independently runnable repository configs through
exact includes, globs, or bounded discovery. File-local defaults and relative
paths stay isolated; ordered `--override` layers, final `protected` values,
stable service IDs, provenance, and safe pending reloads remain identical in
the TUI, CLI, and MCP.

### Coding agents join your live runtimes

Kranz MCP gives a coding agent the same services, actions, readiness, ports,
CPU and memory samples, bounded logs, and numbered run history visible in the
TUI. It attaches to the existing runtimes instead of starting a second
development stack.

- **Shared runtimes** — TUI, CLI, and MCP converge on the supervisor of the
  project addressed by each call.
- **One view of the project** — the same selectors, action runs, and logs.
- **Clear ownership** — disconnecting an attached agent does not stop the stack.

Register the existing binary once, globally, as a stdio MCP server running
`kranz mcp`. It takes no project: the runtime is chosen per call, so one
registration covers every project, and connecting creates nothing.

See [Coding agents and your live runtimes](https://kranz-org.github.io/kranz/guide/mcp)
for ownership behavior and examples, and the [MCP reference](https://kranz-org.github.io/kranz/reference/mcp)
for the exact resource, tool, cursor, confirmation, and error contracts.

For Claude Code, the [Kranz plugin](./plugins/kranz) bundles the MCP connection
with the agent skill. After installing the binary, add this repository as a
plugin marketplace and install the plugin:

```bash
claude plugin marketplace add kranz-org/kranz
claude plugin install kranz@kranz
```

The standalone [agent skill](./skills/kranz-services) remains available for
Codex, OpenCode, and other clients that support Agent Skills. Keep the plugin's
copy of the skill synchronized with this source when updating it.

## Quick start

Kranz runs on macOS, Linux, and Windows. All three have native x86-64 and
ARM64 builds. The [installation guide](./docs/guide/installation.md#supported-platforms)
lists the archives and packages for each system.

On macOS or Linux, install with Homebrew:

```bash
brew install kranz-org/tap/kranz
```

Or with Go 1.26 or newer:

```bash
go install github.com/kranz-org/kranz/cmd/kranz@latest
```

Create a `Procfile`. On Windows, use the commands in the
[quickstart](./docs/guide/getting-started.md). On macOS or Linux:

```text
web: python3 -u -m http.server 8000 --bind 127.0.0.1
worker: while true; do date; sleep 2; done
```

Run `kranz`, press `a` to select everything, then `s` to start. Kranz discovers
the web listener automatically and shows both services' state and logs.

Already using a supported `process-compose.yaml`? Run `kranz` beside it. Use
native `kranz.yaml` when you need the complete lifecycle model.

### Command line

The TUI is optional. Kranz includes a complete CLI for starting a project in
the background, inspecting it from another terminal, acting on services, and
returning stable JSON to scripts:

```bash
kranz init --from Procfile
kranz config check
kranz up -d
kranz status
kranz top
kranz logs api --tail 20
kranz runs api
kranz logs api --run -1
kranz restart api
kranz down
```

Use `kranz --help` to discover commands, `kranz COMMAND --help` for command
options, and `--output json` for the versioned machine-readable envelope. See
[Working from the command line](https://kranz-org.github.io/kranz/guide/cli-workflow)
for a complete session and the [CLI reference](https://kranz-org.github.io/kranz/reference/cli)
for every command, option, output contract, and exit code.

## What it handles

- First-class `connections` and `compose` support for Docker, Podman, local
  WSL2, remote SSH (including SSH → WSL2), `docker exec` / `podman exec`, and
  managed SSH port forwards
- Direct Docker/Podman Engine API integration for live container status,
  health, restart counts, published/exposed ports, and multiplexed logs
- Project topology (`g`, `kranz topology`, MCP `topology`) mapping every
  environment, Compose stack, port forward, and cross-environment dependency
- Dependency-aware startup and reverse-order shutdown (with batched Compose
  start/stop)
- [Shutdown progress](docs/examples/shutdown-progress.md) with cancellation
  between service stops and the option to finish in the background
- TUI dependency graph (`Shift+G`) and operation steps with in-place start,
  stop, and restart controls
- HTTP, TCP, and command readiness/liveness checks
- Process recovery with backoff and restart limits
- Managed and observe-only detached resources with start/stop/status/logs
- Service actions and project action groups with timeout and confirmation
- Typed action parameters shared by TUI, CLI, MCP, and prerequisites
- Prerequisites that must succeed before a service starts
- Runtime port discovery and ownership-aware conflict handling
- [CPU and memory monitoring](docs/examples/resource-monitor.md) across local
  processes, Docker, and Podman with per-host **Environments** (`Ctrl+P` → `2`),
  service history, and per-process metrics through the TUI, CLI, and MCP. Press
  `Shift+P` in the TUI for the focused service's resource details. The
  dashboard stays live behind Resources.
- Searchable shortcut help and searchable, pinnable, timestamped logs
  in a keyboard and mouse TUI. Selection controls share the footer with
  right-aligned action status. Clearing a selection keeps the scroll position.
- [Your own log tools](docs/guide/logs-and-ports.md#your-own-log-tools): shell
  pipelines for in-panel formatting, or a terminal viewer for selected runs
- In-place switching between live local runtimes with per-runtime TUI state
- Bounded per-service and per-action run history with provenance, exact output
  retention state, navigation, deletion, and export
- Procfile, native YAML, and conservative Process Compose loading
- Detected configuration changes with explicit reload and last-known-good fallback
- Exact CLI filters, bounded live watch, stable JSON, and Docker-style row
  templates for automation
- Draft-based configuration authoring with editable services, actions,
  appearance, and a final diff before writing

## Documentation

- [Installation](https://kranz-org.github.io/kranz/guide/installation)
- [Getting started](https://kranz-org.github.io/kranz/guide/getting-started)
- [TUI · Terminal interface](https://kranz-org.github.io/kranz/guide/tui)
- [CLI · Command line](https://kranz-org.github.io/kranz/guide/cli-workflow)
- [MCP · Coding agents](https://kranz-org.github.io/kranz/guide/mcp)
- [Configuration and lifecycle](https://kranz-org.github.io/kranz/guide/configuration)
- [Environments: Docker, Podman, WSL2, and SSH](https://kranz-org.github.io/kranz/guide/environments)
- [Configuration reference](https://kranz-org.github.io/kranz/reference/configuration)
- [Annotated kranz.yaml](https://kranz-org.github.io/kranz/reference/kranz-yaml)
- [CLI reference](https://kranz-org.github.io/kranz/reference/cli)
- [MCP server reference](https://kranz-org.github.io/kranz/reference/mcp)
- [Keyboard shortcuts](https://kranz-org.github.io/kranz/reference/controls)
- [Troubleshooting](https://kranz-org.github.io/kranz/guide/troubleshooting)
- [Runnable examples](examples/)

The documentation source lives in [`docs/`](docs/) and is deployed to
[`kranz-org.github.io/kranz/`](https://kranz-org.github.io/kranz/) from `main`.

## Development

```bash
make verify
make lint
npm install
npm run docs:dev
```

Release instructions are in [docs/RELEASING.md](docs/RELEASING.md).

## License

[MIT](LICENSE)
