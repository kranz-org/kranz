# MCP shared-runtime example

Start a local stack, keep the TUI open, and restart its API through MCP. Watch
the API and its dependents restart in the TUI while the MCP client waits for
them to become ready. The recording also shows a migration and how to retrieve
its result by run number.

<div class="demo-frame">

![A deterministic MCP client restarts an API and its dependents beside the same live TUI, waits for readiness, runs a migration, and safely re-reads its result](../assets/mcp-shared-runtime.gif)

</div>

## Run it

The example uses [Kranz installed in your `PATH`](../guide/installation),
Python 3, and `/bin/sh`. From the repository root, enter its directory:

```bash
cd examples/mcp-shared-runtime
```

In the first terminal, start the stack and attach the TUI:

```bash
kranz up --start -d
kranz attach
```

In a second terminal in the same directory, check readiness and restart the API
through MCP:

```bash
kranz status
python3 mcp_client.py status
python3 mcp_client.py restart
```

Watch the first terminal as the API and its dependents restart. The MCP client
prints the restart targets and the API's new process ID once it is ready. It
uses the same MCP server that a [coding agent can connect to](../guide/mcp).

To run the migration shown in the recording and shut down the stack:

```bash
python3 mcp_client.py migrate
kranz down
```

The views report one runtime identity. The action result and logs use the same
`OWNER/ACTION#run`; the client's second result read does not execute the action
again. Closing either client leaves the independently owned runtime and its
services running.

The client starts one unbound `kranz mcp` process. Point a call at another live
runtime by passing its name from `runtimes`:

```bash
KRANZ_PROJECT_DIR=/workspace \
KRANZ_RUNTIME=another-runtime \
python3 mcp_client.py actions
```

## Ports and cleanup

The example listens only on `127.0.0.1:18931` and `127.0.0.1:18932`. Run
`kranz down` from the example directory when finished. If startup
reports a port conflict, inspect the owner instead of changing the example's
ports silently:

```bash
kranz ports inspect 18931
kranz ports inspect 18932
```

## Regenerate the recording

The recording is built from the same live client and project, with no fixture
JSON or personal environment data:

```bash
make build BIN_DIR=bin/docs-demo
vhs docs/assets/tapes/mcp-shared-runtime.tape
ffmpeg -y -ss 8 -i docs/assets/mcp-shared-runtime.gif -frames:v 1 docs/assets/mcp-shared-runtime-still.png
```

The smoke evidence is recorded in
[`docs/assets/demo/mcp-smoke.md`](https://github.com/kranz-org/kranz/blob/main/docs/assets/demo/mcp-smoke.md),
and the runnable source lives in
[`examples/mcp-shared-runtime`](https://github.com/kranz-org/kranz/tree/main/examples/mcp-shared-runtime).
