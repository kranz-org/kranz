# Resource monitor lab

Run this from the repository root with Python 3 on macOS or Linux. The example
makes no network connections and uses an explicitly named runtime so you can
cleanly remove it afterward.

```sh
make dev
KRANZ="$(pwd)/bin/kranz-dev"
cd examples/resource-monitor
"$KRANZ" -p resource-monitor-lab up -d cpu-tree memory
"$KRANZ" -p resource-monitor-lab top
```

The two CPU workers appear under `cpu-tree`. The `memory` service touches 64 MiB
for six seconds, then releases it for four seconds. The example also includes
`external-status`, a detached status check with unavailable process metrics.
Its row helps explain why the runtime total is partial. `kranz top` prints one
snapshot. Use `kranz top --live` to update the terminal table every second
until `Ctrl+C`. CPU uses the change in process CPU time between samples. RSS
shows resident memory at the latest sample. Use `--window` for averages and
peaks over recent samples.

```sh
"$KRANZ" -p resource-monitor-lab top cpu-tree --window 30s
"$KRANZ" -p resource-monitor-lab top --window 30s --sort rss-peak
"$KRANZ" -p resource-monitor-lab top --window 30s --output json
"$KRANZ" top --all --group runtime --window 30s
```

Stop the CPU service and query its 30-second window again. Recent CPU
observations remain in the window while the stopped interval contributes zero.

```sh
"$KRANZ" -p resource-monitor-lab stop cpu-tree
"$KRANZ" -p resource-monitor-lab top cpu-tree --window 30s
```

## Inspect the TUI

Restart the CPU workload and attach to the lab runtime.

```sh
"$KRANZ" -p resource-monitor-lab start cpu-tree
"$KRANZ" -p resource-monitor-lab attach
```

Press **Ctrl+P** to open Resources. Press **Space** to freeze the ranking while
choosing a service. **Enter** opens live details for the highlighted service,
including its processes and recent CPU and memory history. Select the
**[system] Supervisor** row to inspect the runtime supervisor itself.

In details, **w** cycles the chart window through 1, 2, 5, and 10 minutes,
then 1 hour. **r** changes the refresh interval. **l** moves up one level.
**Esc** returns from details to the service list or closes Resources from
a list. From the supervisor list, **Enter** opens the selected runtime’s
services and **Tab** shows services across supervisors.

On a live list, press **s** to focus the table header, choose a column with
**←/→**, and press **a** for ascending or **d** for descending order. **↓**
returns to the rows. You can also click the column heading. Press **f** to
toggle the active-only filter.

## Query from MCP

To read the same data over MCP, register the binary as a stdio server using
`-p resource-monitor-lab mcp` as its arguments. Call `resource_usage` with the
following arguments.

```json
{"window":"30s","sort":"rss-peak","limit":5}
```

## Cleanup

Shut down the named lab runtime after trying the views.

```sh
"$KRANZ" -p resource-monitor-lab down
```

Watch the recording in the [resource monitor walkthrough](../../docs/examples/resource-monitor.md).
