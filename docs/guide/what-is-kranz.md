# What is Kranz?

Kranz is a terminal workspace for the development stack you run while building
a project, whether services live as local processes, Docker or Podman
containers, local WSL2 workloads, or remote SSH targets.

Without Kranz, a typical morning might look like this:

```text
terminal 1: docker compose up -d postgres redis
terminal 2: npm run api
terminal 3: npm run web
terminal 4: npm run worker
terminal 5: npm run migrate
```

You remember which command must run first, inspect five terminals when
something fails, and manually stop the right processes at the end. Kranz gives
that workflow one model and one interface.

## What you get

Kranz can:

- start one service or a complete dependency chain;
- wait until a dependency is ready, not merely until its process exists;
- collect service logs and one-shot command output;
- discover ports opened by a process and its children;
- run actions such as lint, test, build, migrate, or inspect;
- restart failed local processes according to an explicit policy;
- manage Docker and Podman Compose stacks, standalone containers, `exec`
  workers, WSL2 commands, remote SSH services, and SSH port forwards via
  reusable `connections`;
- inspect every environment and cross-environment dependency in one project
  topology (`g`, `kranz topology`, MCP `topology`) and compare per-host CPU and
  RAM (`Ctrl+P` → `2`);
- reconnect to detached infrastructure on the next session through Engine API
  inspection or a status probe.

The interface stays in your terminal and is designed around the keyboard. The
three numbered panels are always the same:

| Panel | Purpose |
| --- | --- |
| `1` Services / Actions | Choose what to operate on |
| `2` Details | Inspect command, dependencies, health, ports, and lifecycle |
| `3` Logs | Read the selected service or action output |

## What Kranz is not

Kranz does not replace Docker, systemd, Kubernetes, or your production
deployment platform. It calls the tools your project already uses and provides
coordination and visibility for local development.

It also does not install or require an always-on global daemon. Each runtime is
an independent, project-scoped process started on demand by `kranz` or `kranz
up`; it is not a machine-wide control plane. A TUI can detach and leave that
runtime active, while `kranz down` ends it explicitly. Ordinary
process-supervised services stop with their owning runtime. Detached resources
can deliberately survive it with `stop_on_exit: false`.

## The smallest useful setup

If these are the commands you already run:

```bash
python3 -m http.server 8000
npm run worker
```

put them in a `Procfile`:

```text
web: python3 -u -m http.server 8000 --bind 127.0.0.1
worker: npm run worker
```

Run `kranz` beside that file. That is enough to get one service list, separate
logs, process-group shutdown, and runtime port discovery.

When the project needs dependencies, probes, actions, or detached resources,
move to native `kranz.yaml`. You do not need to adopt every feature at once.

Next: follow the [five-minute quickstart](./getting-started).
