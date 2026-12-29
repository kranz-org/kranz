---
layout: home

productHero:
  title: One dev stack.
  titleContinuation: For you and your agent.
  summary: Your terminal and coding agent work with the same running development stack, whether services run locally, in containers, or over SSH. Both can read its logs, check readiness, and restart services.
  demoAlt: Kranz TUI beside an MCP client restarting the API and waiting for readiness.
  release: '0.22.1'

features:
  - title: Start services in order
    details: Use a Procfile, a supported Process Compose file, or Kranz YAML. Start dependencies first and wait for readiness where configured.
  - title: See what is running
    details: Inspect health, ports, logs, resource usage, and past runs from the TUI, CLI, or MCP. The stack keeps running when you detach.
  - title: Run project tasks
    details: Keep migrations, builds, and checks beside your services. Set inputs and timeouts, then come back to the saved output.
---

## When your stack spans more than one terminal

You’ve changed the API and need to see whether the web app and worker still
work with it. In Kranz, your agent can read the API’s logs, restart it, and wait
for it to become ready. Your open TUI shows the same restart and the port the
API is listening on. You can then test the change against the stack that’s
already running.

## Kranz in one minute

Start a service and its dependencies in the TUI.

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
| Local processes plus Docker, Podman, WSL2, or SSH | [Environments & topology lab](./examples/environments) |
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

- **Services** are long-running things such as an API, Vite server, worker, or container.
- **Connections** let services run in Docker, Podman, WSL2, or over SSH alongside local processes.
- **Dependencies** describe what must start first and when it is actually ready.
- **Actions** are one-shot jobs such as lint, test, build, migrate, or inspect.
- **Health checks** distinguish “the process exists” from “the service is ready.”
- **Detached lifecycle** lets Kranz operate external resources without owning
  their PID, while an optional status probe reconnects state across sessions.

See the [core concepts](./guide/core-concepts) for a picture of how these pieces
fit together, or jump directly to the [runnable examples](./examples).
