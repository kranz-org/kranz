# Shutdown progress lab

The lab uses a POSIX shell and opens no ports. Its two services deliberately
take a few seconds to stop. The API depends on the store, so Kranz stops the
API first.

From the repository root, build the local binary and start the API with its
dependency.

```sh
make dev
./bin/kranz-dev -C examples/shutdown-progress up -d api
./bin/kranz-dev -C examples/shutdown-progress attach
```

1. Press **q** and read the shutdown plan. Press **Enter** to begin and watch
   the remaining-service count.
2. While the API is stopping, press **Esc** to move progress into the
   dashboard footer, then press **a** to cancel shutdown. The API finishes its
   current stop and the store keeps running.
3. Select `api` and press **s**. Once it is running, press **q** and **Enter**
   again. Press **q** during progress to quit the TUI and let the supervisor
   finish stopping both services in the background.

To finish cleanup if you leave the lab running, run the following command from
the repository root.

```sh
./bin/kranz-dev -C examples/shutdown-progress down
```
