# Shutdown progress

Watch a runtime stop two services in reverse dependency order. The `api`
service depends on `store`. Both wait a few seconds after receiving `TERM` so
you have time to follow the stops. The example uses a POSIX shell and opens no
ports.

<div class="demo-frame">

![TUI shutdown showing the remaining service count and controls for hiding progress, canceling, or quitting](../assets/shutdown-progress.gif)

</div>

## Start and follow shutdown

From the repository root, start `api` and its dependency, then attach.

```bash
make dev
./bin/kranz-dev -C examples/shutdown-progress up -d api
./bin/kranz-dev -C examples/shutdown-progress attach
```

1. Wait for both services to be running. Press `q` to review the shutdown plan
   and `Enter` to start. Watch the remaining count as `api` stops before
   `store`.
2. While `api` is stopping, press `Esc` to move progress and the available
   actions into the dashboard footer.
3. Press `a` before `api` finishes stopping to cancel the rest of shutdown.
   The runtime finishes the stop already under way and returns to the
   dashboard with `api` stopped and `store` still running.

## Leave the runtime to finish

Focus `api`, press `s`, and wait for it to be running again. Press `q`,
then `Enter`, then `q` from the progress view. The TUI exits and the
supervisor completes both stops in the background.

If you leave the example running, stop it from the repository root.

```bash
./bin/kranz-dev -C examples/shutdown-progress down
```

See the [TUI guide](../guide/tui#follow-shutdown-progress) and
[shutdown controls](../reference/controls#shutdown-progress).
