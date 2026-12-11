---
layout: home

hero:
  name: Kranz
  text: Your local services, under control
  tagline: Operate one live local stack through a keyboard-first TUI, a complete CLI, or MCP tools for coding agents.
  image:
    light: /logo-light.svg
    dark: /logo.svg
    alt: Kranz service network logo
  actions:
    - theme: brand
      text: Get started
      link: /guide/getting-started
    - theme: alt
      text: Installation
      link: /guide/installation
    - theme: alt
      text: Configuration
      link: /guide/configuration
    - theme: alt
      text: View on GitHub
      link: https://github.com/kranz-org/kranz

features:
  - title: Lifecycle, not terminal tabs
    details: Dependency-aware start and reverse-order stop for local processes and detached external resources.
  - title: State you can trust
    details: Separate readiness, liveness, lifecycle status, runtime port discovery, and explicit unknown state.
  - title: Operations beside services
    details: Run migrations, builds, checks, and project actions with captured output, timeout, and confirmation.
  - title: One action, typed inputs
    details: Replace copied commands with checkbox, choice, text, and number parameters shared by TUI, CLI, MCP, and prerequisites.
  - title: One MCP server, shared live runtimes
    details: Register once, address any project per call, and let agents operate the same supervisor visible in TUI and CLI.
  - title: Runs keep their evidence
    details: Address service and action executions by stable number, then inspect bounded logs, status, duration, cause, and provenance.
  - title: Bring your existing config
    details: Start with a Procfile, a supported Process Compose file, or native Kranz YAML when you need the full model.
  - title: Independent by design
    details: Keep project runtimes alive across client disconnects and switch between them in one TUI, without a global daemon or second control plane.
---

<div class="demo-frame demo-frame--hero">

![Kranz editing a parameterized action and switching to a runtime with a different theme accent](./assets/kranz-demo.gif)

</div>

## Kranz in one minute

Your project probably has a web app, an API, a worker, a database, and a few
commands you run by hand. Kranz turns those pieces into one local workspace:

1. open Kranz in the project directory;
2. select the service you need;
3. press `s`;
4. watch dependencies start in order and logs arrive in one place;
5. press `s` again to stop, with confirmation.

Kranz starts one independent supervisor for each active project. The TUI, CLI,
and MCP connect as clients; detaching a client leaves the runtime alone, while
an explicit shutdown stops what the runtime owns. Kranz is not a container
runtime, deployment platform, global daemon, or machine-wide control plane.

::: tip New here?
Kranz runs on macOS, Linux, and Windows, with x86-64 and ARM64 builds for
each. [Choose a build for your system](./guide/installation#supported-platforms),
then follow the [five-minute quickstart](./guide/getting-started).
:::

## Pick the path that matches your project

| You already have | Start here |
| --- | --- |
| A whole product and want to see everything at once | [MoonFlight showcase](./examples/moonflight) |
| A few shell commands | [Procfile quickstart](./examples/procfile) |
| Services with dependencies and health checks | [Native YAML example](./examples/native) |
| A `process-compose.yaml` | [Process Compose example](./examples/process-compose) |
| Several repositories or configuration formats | [Configuration composition catalog](./examples/composition) |
| Docker Compose or remote infrastructure | [Detached lifecycle example](./examples/lifecycle) |
| A larger API/worker graph | [Full-stack example](./examples/full-stack) |
| Migrations or setup that must run first | [Prerequisites example](./examples/prerequisites) |
| Repeated commands that differ only by flags or values | [Action parameters example](./examples/action-parameters) |
| Processes that choose ports at runtime | [Runtime-port laboratory](./examples/runtime-ports) |
| Services with unexpected CPU or memory usage | [Resource monitor example](./examples/resource-monitor) |
| Services that take time to stop | [Shutdown progress example](./examples/shutdown-progress) |
| A coding agent that should join your live stack | [MCP shared-runtime example](./examples/mcp-shared-runtime) |

## What Kranz keeps together

- **Services** are long-running things such as an API, Vite server, or worker.
- **Dependencies** describe what must start first and when it is actually ready.
- **Actions** are one-shot jobs such as lint, test, build, migrate, or inspect.
- **Health checks** distinguish “the process exists” from “the service is ready.”
- **Detached lifecycle** lets Kranz operate external resources without owning
  their PID, while an optional status probe reconnects state across sessions.

See the [core concepts](./guide/core-concepts) for a picture of how these pieces
fit together, or jump directly to the [runnable examples](./examples).
