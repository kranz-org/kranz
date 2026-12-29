# Resource monitor lab

Watch two CPU workers burst and a separate service cycle through a 64 MiB
allocation. The workloads use Python 3 on macOS or Linux and open no network
ports.

<div class="demo-frame">

![Resources showing live CPU and resident memory, then charts and individual processes for a service](../assets/resource-monitor.gif)

</div>

## Start the workloads

From the repository root, build Kranz and start the two services in a named
runtime.

```bash
make dev
./bin/kranz-dev -C examples/resource-monitor -p resource-monitor-lab up -d cpu-tree memory
./bin/kranz-dev -C examples/resource-monitor -p resource-monitor-lab attach
```

1. Press `Ctrl+P` to open Resources. Watch the CPU column for `cpu-tree`
   and the RSS column for `memory`. RSS is the resident memory at the latest
   sample. The memory service holds the allocation for six seconds, then
   releases it for four seconds.
2. Press `Space` to freeze the rows. Focus `cpu-tree` and press `Enter`
   to open its live charts and process list. The list shows the short process
   names and marks the service process as the root. Press `w` to change the
   window shown on the time axis.
3. Press `Esc` to return to the service list. Select `[system] Supervisor`
   and press `Enter` to inspect the runtime supervisor's own process.
4. Return to the service list and press `2` for Environments. Compare system load
   with this project's share of CPU and RAM. Press `1` to return to Services.
5. Press `l` for Supervisors. At this level, press `2` to see services across
   runtimes and `1` to return to Supervisors.

Resources opens with active services. Press `f` to show all services.
From the dashboard, focus `cpu-tree` and press `Shift+P` to open its resource
details directly. Press `Esc` to return to the dashboard. Live process IDs
appear as soon as they are known, even while metric cells are empty.

Press `e` to include `external-status`, a detached status check.
It has no supervised process to measure, so its metrics are unavailable.

## Compare snapshots and history

From another shell at the repository root, query the same runtime.

```bash
./bin/kranz-dev -p resource-monitor-lab top --live
./bin/kranz-dev -p resource-monitor-lab top cpu-tree --window 30s --output json
./bin/kranz-dev -p resource-monitor-lab top --window 30s --sort rss-peak
```

Press `Ctrl+C` to stop the live table before running the snapshot queries.
The 30-second window reports averages and peaks over observed samples. Let the
workloads run for at least 30 seconds to see a full window.

To query with MCP, register `bin/kranz-dev` as a stdio server with
`-p resource-monitor-lab mcp` as its arguments. Call `resource_usage` with
`{"service":"cpu-tree","detail":true,"window":"30s"}`.

## Cleanup

Press `q` from the dashboard and confirm shutdown, or run this from the
repository root if you detached.

```bash
./bin/kranz-dev -p resource-monitor-lab down
```

See [TUI controls](../reference/controls#cpu-and-memory),
[CLI options](../reference/cli#cpu-and-memory), and the [MCP reference](../reference/mcp).
