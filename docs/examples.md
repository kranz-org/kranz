# Runnable examples

These examples are small projects you can operate, not isolated configuration
fragments. They live under `examples/` and use only a shell and Python 3. They
do not contact external hosts, require credentials, or modify anything outside
their own directory.

Start from the repository root after building or installing Kranz.

<div class="example-grid">
  <a class="example-card" href="./examples/moonflight"><strong>MoonFlight showcase</strong>The whole model in one project: infrastructure, migration, APIs, gateway, workers.</a>
  <a class="example-card" href="./examples/environments"><strong>Environments &amp; topology</strong>Local processes, Docker, Podman, WSL2, remote SSH, and port forwards in one project map.</a>
  <a class="example-card" href="./examples/procfile"><strong>Procfile quickstart</strong>Three commands, no YAML. Learn the interface and environment loading.</a>
  <a class="example-card" href="./examples/native"><strong>Native YAML</strong>Dependencies, a one-shot setup, readiness, and runtime ports.</a>
  <a class="example-card" href="./examples/lifecycle"><strong>Detached lifecycle</strong>Start, stop, observe, and reconnect external resources safely.</a>
  <a class="example-card" href="./examples/prerequisites"><strong>Prerequisites</strong>Migrations and setup that must finish before a service starts.</a>
  <a class="example-card" href="./examples/action-parameters"><strong>Action parameters</strong>Build one safe argv from choices, numbers, text, checkboxes, and static prerequisite values.</a>
  <a class="example-card" href="./examples/process-compose"><strong>Process Compose</strong>Open an existing compatible configuration directly.</a>
  <a class="example-card" href="./examples/composition"><strong>Configuration composition</strong>Combine autonomous native, Procfile, and Process Compose sources and inspect the result.</a>
  <a class="example-card" href="./examples/dependency-viewer"><strong>TUI dependency viewer</strong>Inspect both directions, watch real health checks, and preview batch operations.</a>
  <a class="example-card" href="./examples/full-stack"><strong>Full dependency graph</strong>Two APIs, a gateway, a worker, health gates, and recovery.</a>
  <a class="example-card" href="./examples/runtime-ports"><strong>Runtime ports</strong>See how Kranz discovers listeners from processes and children.</a>
  <a class="example-card" href="./examples/resource-monitor"><strong>Resource monitor</strong>Compare CPU bursts and memory usage across service process trees.</a>
  <a class="example-card" href="./examples/shutdown-progress"><strong>Shutdown progress</strong>Watch services stop in order, cancel between stops, or let the runtime finish in the background.</a>
  <a class="example-card" href="./examples/mcp-shared-runtime"><strong>MCP shared runtime</strong>Prove that CLI and MCP operate one live session and one action-run identity.</a>
</div>

## Which example should I choose?

| If you want to learn… | Use |
| --- | --- |
| How everything fits together in one project | [MoonFlight](./examples/moonflight) |
| Local processes + Docker, Podman, WSL2, SSH, and project topology | [Environments & topology](./examples/environments) |
| The keyboard and basic service lifecycle | [Procfile](./examples/procfile) |
| Custom log processors, viewers and run-aware search | [Log tools playground](./examples/log-tools) |
| How a real `kranz.yaml` is structured | [Native YAML](./examples/native) |
| Docker/SSH-style resources that survive Kranz | [Detached lifecycle](./examples/lifecycle) |
| Work that must succeed before a service starts | [Prerequisites](./examples/prerequisites) |
| One action replacing copied command variants | [Action parameters](./examples/action-parameters) |
| Whether your existing Process Compose file works | [Process Compose](./examples/process-compose) |
| How several repositories become one explainable project | [Configuration composition](./examples/composition) |
| Live graph status and batch previews in the TUI | [Dependency viewer](./examples/dependency-viewer) |
| Dependency fan-out, fan-in, health, and recovery | [Full stack](./examples/full-stack) |
| Declared, detected, stale, and dynamic ports | [Runtime ports](./examples/runtime-ports) |
| Live CPU and memory, historical peaks, and per-process details | [Resource monitor](./examples/resource-monitor) |
| What happens when you stop a runtime from the TUI | [Shutdown progress](./examples/shutdown-progress) |
| A coding agent joining the runtime you already use | [MCP shared runtime](./examples/mcp-shared-runtime) |

::: tip Safe by construction
The lifecycle and dependency viewer playgrounds use ignored marker files.
Examples that need ports open only documented localhost listeners. Each page includes its
cleanup instructions.
:::
