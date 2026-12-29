# Changelog

All notable changes to Kranz are documented here. The project follows [Semantic Versioning](https://semver.org/), and release notes are published from the version sections below.

## [Unreleased]

## [0.23.0] - 2026-12-29

### Added

- First-class `connections` and `compose` configuration for orchestrating
  services across local processes, Docker and Podman Compose stacks,
  standalone containers, `docker exec` / `podman exec` commands, local WSL2,
  remote SSH hosts (including SSH → WSL2), and managed SSH port-forwarding
  tunnels (`forward`).
- Direct Docker and Podman Engine API integration (over local sockets,
  named pipes, WSL2, or SSH stdio tunnels) for live container status, health,
  image, restart count, published/exposed port mappings, and multiplexed log
  streaming with timestamp cursors and CLI fallback.
- Collapsible Compose stacks in the TUI service list with batched start/stop
  that respects dependency order.
- Project topology view across environments: press `g` in the TUI, run
  `kranz topology [--output text|json]`, or query MCP tool `topology` and
  resource `kranz://topology` to see every environment, Compose stack, port
  forward, and cross-environment dependency link.
- Docker and Podman CPU, working-set memory, and PID metrics in Resources
  (`Ctrl+P`), `kranz top`, and MCP `resource_usage`, plus a dedicated
  **Environments** tab (`Ctrl+P` → `2`) comparing whole-machine/VM load
  (`System`) with project share (`This project`) using color-coded CPU/RAM
  cards and table columns.
- Runnable multi-environment examples under `examples/environments/`
  (`kranz.yaml`, `hybrid-ssh-wsl.yaml`).

### Changed

- In the TUI, `g` now opens the project topology. Use `Shift+G` to inspect
  dependencies and operation steps for the selected or focused services.
- `kranz ports` and MCP `ports` report published and exposed Docker/Podman
  port mappings without probing unrelated local sockets for remote containers.

### Fixed

- Pressing `Ctrl+L` to reload configuration now shows immediate progress and
  surfaces reload errors clearly in notifications instead of silently flashing.
- `kranz config show` and MCP `kranz://config` redact credential URLs in both
  `connections.*.docker.host` and expanded lifecycle/service commands.

## [0.22.1] - 2026-12-13

### Fixed

- Saving appearance settings preserves the current per-service log view
  and processor preferences.
- Project configuration files created by Kranz respect the current umask.
- `kranz init` validates generated configuration before replacing an
  existing file.
- Local IPC requests honor write deadlines and cancellation while waiting
  to write, so a stalled connection cannot block those requests indefinitely.

## [0.22.0] - 2026-12-11

### Added

- Native Windows support with ZIP archives for x64 and ARM64. The Windows
  build supports the TUI, CLI, and MCP server, as well as local background
  runtimes, listener discovery, and process and resource inspection.
- PowerShell tab completion via `kranz completion powershell`.
- `Shift+D` selects the focused service and its direct and transitive
  dependents.
- In Resources, `Shift+W` selects the previous chart window and `Shift+R`
  selects the previous refresh interval.

### Changed

- Add dependencies with `Shift+Q` (previously `Shift+E`). `Shift+E` now adds
  dependents. Both use the focused service and any marked services as starting
  points, preserving existing marks.

## [0.21.1] - 2026-12-09

### Fixed

- Process IDs and names in the TUI Details panel keep updating while
  Resources or another dialog is open.

## [0.21.0] - 2026-12-09

### Added

- The TUI help dialog groups shortcuts by section and lets you search by
  shortcut or command.
- Press `Shift+P` from the dashboard to open resource details for the focused
  service. Press `Esc` to return directly to the dashboard.
- The service Details panel shows live process IDs and short process names and
  identifies the root process.

### Fixed

- Resource details keep live process IDs visible while CPU and memory
  measurements are unavailable.
- Reloading configuration updates a running service's actions immediately
  when the service keeps its identity and name, even when a launch command
  change is pending a restart.

## [0.20.1] - 2026-12-02

### Changed

- Resources opens with active services. Press `f` to show every service and
  press it again to restore the filter. The Supervisors table uses a compact
  layout and shows the sort shortcut.
- Resource charts use rounded value ticks and a time axis above the event
  track. Per-process details show short system process names and mark the root
  process.
- The exit confirmation highlights service names. Shutdown progress highlights
  the remaining count and explains what happens when you cancel.

### Fixed

- The Resources event track keeps the runtime start marker visible while the
  start time is in the selected interval, even as history samples change.

## [0.20.0] - 2026-12-01

### Added

- Open Resources with `Ctrl+P` to compare CPU and resident memory across
  services and runtimes. Drill into a service or supervisor for process
  metrics and history. The CLI command `kranz top` and the MCP tool
  `resource_usage` read the same samples.
- Show progress after confirming shutdown in the TUI. Hide the progress view,
  cancel between service stops, or quit while the runtime finishes stopping.
- Runnable examples and animated walkthroughs for resource monitoring and
  staged shutdown.

### Fixed

- Forced light and dark modes stay readable after applying or saving
  appearance settings, even when the terminal background uses the other mode.
- Shutdown runs the configured stop command for a detached service set to
  stop on exit when its interrupted start may have created a resource.

## [0.19.1] - 2026-11-23

### Added

- Start, stop, and restart services directly from the dependency graph or
  operation steps. The viewer stays open and shows progress and the result.
- Press `Shift+E` to add the direct and transitive dependencies of all checked
  services as individual selections.

### Changed

- In the dependency viewer, `←` and `→` cycle operations, while `Tab` switches
  between Graph and Steps. Each view keeps its own scroll position. The action
  row stays in place as availability changes, and the active operation uses the
  theme's selection background.
- Restart in the dependency viewer skips inactive selections. Use Start to
  launch a stopped service.
- The shortcut for exporting a run to a file is `Ctrl+E`.

## [0.19.0] - 2026-11-23

### Added

- Press `g` to inspect a service's dependencies above it and its dependents below.
  Toggle each direction independently and see current process and health states.
- Preview start, stop, and restart for checked services. Plans show dependency
  links, readiness waves, and sequential steps with colors derived from the
  active theme accent.
- A runnable dependency viewer example and an animated walkthrough in the TUI
  guide.

### Changed

- `Shift+R` starts or restarts only the selected targets. `Ctrl+R` confirms
  restart of all active services, and `Ctrl+A` confirms stop of all services.
- `Shift+A` selects the focused service and its dependencies, or clears that
  exact selection on repeat.
- Selected-only starts run checked dependencies before their consumers and
  skip readiness gates.

## [0.18.1] - 2026-11-10

### Fixed

- Service starts, restarts, and actions reread external environment files without
  requiring a configuration reload. Inline environment values keep their priority.
- Reordering service actions during configuration reload no longer restarts
  their running service.
- Dialogs no longer stretch across wide terminals when service names,
  descriptions or paths are long. Text wraps within the available width on
  narrow terminals.
- Theme controls stack on narrow terminals, keeping shortcuts and configuration
  paths visible in a 64×24 terminal.

## [0.18.0] - 2026-11-03

### Added

- Configurable log processors and shell pipelines through project `ui.logs`,
  personal `logs`, and service `ui.logs` settings.
- Terminal viewers for frozen snapshots of selected runs and the active regex
  filter. Exiting a viewer restores the previous run, search and scroll position.
- `Ctrl+G` to toggle processed/original logs or open the configured viewer.
- `Shift+X` to switch all services between latest-run and all-runs views,
  preserving independent action and pinned selections.
- `examples/log-tools` with synthetic logs, action reports, a shell colorizer,
  and tailspin and less profiles.

### Changed

- Log panel headers show processing status without shortcut hints. Shortcuts
  remain listed in help.
- Updated the GoReleaser GitHub Action to 7.3.0.

### Fixed

- Terminal viewers exiting immediately instead of opening interactively.
  The correction also applies to command shells and interactive actions.
- Shift+Left/Right not adjusting numeric action parameters by steps of ten.

### Security

- Updated Vite to 6.4.4 to address five security advisories in documentation
  tooling.

## [0.17.1] - 2026-10-18

### Added

- `Shift+A` selects all retained text in the current log selection snapshot;
  `a` selects the visible viewport. Both shortcuts appear as clickable controls
  in the selection footer and respect the selected panel, run and filter.

### Fixed

- Log selection counts no longer assemble the full selected text on every
  redraw, reducing allocations when selecting large snapshots.
- Action status messages stay at the right of the log selection controls
  without adding a footer row.
- Clearing a log selection keeps the position reached by scrolling during
  selection instead of jumping back to its starting position.
- Action parameter controls focus on a single click and activate on a double
  click, so reading a parameter no longer changes its value.
- The action parameter indicator stays beside the command name, before run
  status and duration, so it remains visible in narrow lists.

## [0.17.0] - 2026-10-15

### Added

- Select and copy log fragments in main and pinned service/action panels,
  in Combined and Single run views. Drag text, double-click a token,
  triple-click a line, or select a keyboard range with `y` and `Shift+Up/Down`.
  `Enter` copies the source text; `Esc` returns to normal log navigation.
  A bounded frozen snapshot preserves the selection through incoming output,
  Unicode, wrapping and filtering, without copying generated timestamps or labels.
- A Clear button beside Select & copy in log panels opens the existing
  log-clearing confirmation.

### Fixed

- Double-clicking an action now expands or collapses its parameters, matching Enter.
- Large log histories no longer hang the TUI while loading or navigating output.
- Moving focus between panels preserves the selected service log run.
- Whole-run clipboard export works in alternate-screen TUI sessions. Clipboard
  output failures are reported, and oversized requests are refused without truncation.

### Changed

- Update ANSI/Unicode width handling and system dependencies.

## [0.16.5] - 2026-10-07

### Changed

- TUI timeout, restart backoff, and action duration labels omit zero units and
  separate remaining units with spaces, preserving configured precision.
- Uptime uses whole seconds below a minute, minutes and seconds below an hour,
  hours and minutes below a day, days/hours/minutes below a week,
  weeks/days/hours below a month, months/days/hours below a year, and
  years/months/days thereafter. TUI units are separated by spaces; CLI units
  remain compact. Calendar units are calculated in UTC.
- Building from source now requires Go 1.26 or newer, matching the updated
  `golang.org/x/sys` dependency. Prebuilt archives and packages do not require Go.
- Documentation build dependencies update Vue and its server renderer to
  3.5.43 and source-map-js to 1.2.2.

### Fixed

- Quit and runtime-stop confirmation shortcuts align with the dialog content.
- Health history and notification dialogs use bounded widths, wrap long
  messages, and support keyboard scrolling instead of clipping content.

### Documentation

- MCP confirmation tokens remain valid until used or invalidated by a runtime
  session or configuration change; they have no time-based expiry.

## [0.16.4] - 2026-09-29

### Added

- The Kranz MCP server and agent skill are packaged as a Claude plugin, with a
  repository marketplace and installation instructions.

### Fixed

- Stopping an action terminates remaining child processes after the command
  parent exits, including when they outlive the graceful stop timeout.
- Scrolling action output before it fills the viewport keeps following new
  lines, so delayed output and live search matches remain visible.

## [0.16.3] - 2026-09-25

### Fixed

- `kranz down` and the runtime list can gracefully stop sessions using older
  protocols 1 and 2 without attaching to them. The TUI reads the old session's
  shutdown plan before asking for confirmation; normal attachment still
  requires the current protocol.
- When a runtime cannot be stopped safely, the TUI explains why and points to
  the matching older Kranz version instead of offering a stop action that does
  nothing.

## [0.16.2] - 2026-09-24

### Added

- The runtime list can stop another local runtime without attaching: select it,
  press `s`, review the shutdown plan, and confirm. The current runtime has no
  stop action in this list; its existing `q` flow remains available.
- An incompatible runtime stays visible with a warning and can be stopped
  through the verified recovery path. Its confirmation explains that detached
  resources may remain running because their stop plan cannot be read.

## [0.16.1] - 2026-09-24

### Changed

- **Breaking:** local runtime IPC moved from protocol 2 to 3. Clients and
  running sessions must use the same protocol; restart an older session after
  upgrading Kranz. See [Upgrading to 0.16.1](docs/releases/0.16.1.md).
- The TUI detects configuration edits and shows that a reload is available, but
  applies them only after `Ctrl+L`. Explicit reloads are not dropped when a
  configuration check is in progress. Removing a running service asks whether
  to stop it, keep it running outside the configured list, or cancel.

### Fixed

- Log and action-output navigation stays anchored while new output arrives,
  including wrapped, filtered, pinned, and long histories. Clearing or deleting
  retained output refreshes the displayed window and cursors. Service logs keep
  their default retained history across managed restarts.
- Captured process and detached output is assembled into complete lines with
  bounded buffering. Readiness markers from an earlier run cannot satisfy a
  new run, and run selection rejects invalid or out-of-range addresses.
- Reload reconciliation preserves running services and run history through
  renames, applies port policy consistently, and reports pending changes when
  a running service cannot be stopped. Configuration change detection follows
  selected sources, discovery depth, globs, and symlink policy.
- CLI, MCP, and TUI runtime selection honor the chosen project and source
  without silently switching to a same-named runtime elsewhere. Appearance
  previews survive configuration reloads until saved.
- The TUI log header separates `WRAP` and `TIME` from adjacent status labels.
  Radio and checkbox choices move to aligned rows when they do not fit the
  parameter form, so every option remains visible.

## [0.16.0] - 2026-09-21

### Added

- Parameterized actions. One action declares typed controls (`checkbox`,
  `radio`, `select`, `text`, `number`) under `params` and projects each value
  into the command through `flag`, `arg`, `positional`, `env`, or an
  option-level projection. Values reach an action through `kranz actions run
  --param NAME=VALUE`, the MCP `action_run.params` object, the TUI's inline
  parameter tree, and static prerequisite `params`. A parameterized action runs
  an explicit `argv` without a shell, so a value never becomes shell source.
  Value-dependent `confirm` participates in the plan-bound confirmation token.
  In the TUI, a text or number parameter is typed in its own row, and `c` opens
  every value of one action as a form with the command it builds above them. A
  parameter can be left out of an invocation entirely, with `--no-param NAME`,
  a `null` in the MCP params object, or `d` in the TUI.

### Fixed

- The TUI can run lifecycle operations for disjoint service sets concurrently.
  An operation still blocks an overlapping target, while a forced operation
  cancels only the work that overlaps it.
- Parameterized interactive actions now execute the exact rendered `argv`
  reviewed by the confirmation plan. The runtime no longer reacquires the
  unrendered action after confirmation.
- `$$` now escapes a dollar in a configuration file. Expansion runs over the
  whole file before it is parsed, so a shell variable written in a command used
  to be emptied silently and the command kept running against the wrong value.
- An override file no longer discards declaration order. Applying one used to
  reorder a service's or group's actions into map order; action and parameter
  order now survive the override round trip.

## [0.15.2] - 2026-09-16

### Fixed

- Confirmation tokens now survive configuration polling that finds no change,
  is debounced, or fails before a new configuration is accepted. This restores
  the documented two-call MCP confirmation flow while the dashboard is attached.
  A successful reload still invalidates tokens through their session,
  generation, and resolved-plan binding. Token-backed execution no longer mints
  a throwaway token, and bounded FIFO pools keep plan previews from evicting
  pending execution confirmations.

## [0.15.1] - 2026-09-15

### Fixed

- An included configuration that omits `defaults.dir` now resolves the working
  directory for its services, action groups, lifecycle commands, and actions to
  the directory containing that file.
  Previously, their implicit `.` could point to the composition root and cause
  commands to miss files in the included project.

## [0.15.0] - 2026-09-14

### Added

- Configuration composition. A root file can `include` other autonomous
  configurations by exact `path`, sorted `glob`, or bounded `discover`, with an
  optional include-graph `max_depth`. Each file keeps its own `project`, `ui`,
  `defaults`, `.env`, and relative paths. Colliding service names are qualified
  by the smallest useful directory prefix, and a stable ID ties every service to
  its source file. Without a root file, discovery builds a virtual project named
  after the directory.
- Ordered override layers: a file's own `overrides:` list, and the repeatable
  global `--override PATH` with its `KRANZ_OVERRIDE` default for layers applied
  after composition. `protected` values apply last, and the outermost policy
  wins.
- Native files can include Procfile and supported Process Compose projects as
  terminal leaves. Their services keep source-relative paths and participate in
  the same stable-ID graph; native `include` and `overrides` remain exclusive to
  Kranz files.
- `--follow-symlinks` opts discovery into following symlinks.
- `kranz config sources` lists every configuration file in merge order as an
  include tree, with the services each defined and the fields each overrode.
  `--by-service` lists each service with its defining file and later overrides.
- The dashboard's `m` key opens the same configuration map, with `Tab` to switch
  direction and line, page, and end-to-end scrolling.
- Reload results report `pending` changes: a running service that was changed,
  renamed, or removed keeps its accepted snapshot until an explicit restart,
  with the reason. `kranz://config` and `kranz://services` carry sources, stable
  IDs, and reload state.

### Changed

- **Breaking:** repeated `-f` now composes independent projects instead of
  merging later files into earlier ones. Move partial files to `--override`; see
  [Upgrading to 0.15.0](docs/releases/0.15.0.md).
- **Breaking:** colliding service names from different files are qualified by
  directory, so a bare shared name in a selector or `depends_on` fails.
- **Breaking:** `reload --output json` no longer has a `restarted` set; changed
  running services appear under `pending` instead.
- **Breaking:** `confirm: true` is now fail-closed consistently across CLI and
  MCP. `kranz actions run OWNER/ACTION` returns the resolved confirmation plan;
  repeat it with `--confirm` to run. Actions without confirmation remain
  single-step.

## [0.14.0] - 2026-09-09

### Added

- `kranz ps` and `kranz clients` accept Docker-style `--format` Go templates,
  including a `table ` prefix for aligned output with headers.
- `status`, `ports`, `doctor`, `config explain`, `services`, `actions`, and
  `tags` support the same row formatter.
- Top-level `kranz services`, `kranz actions`, and `kranz tags` commands give
  every inspectable collection a direct noun. The `actions` group defaults to
  listing and also owns `run` and `info`. The old `list` command and singular
  `action` group have been removed.
- `kranz plan --operation start|stop|restart` previews every service a
  lifecycle operation would affect; bare `plan` remains a start preview.
- `kranz runs` supports target, status, time-window, and newest-count filters,
  plus Docker-style row templates. `kranz runs retention` now owns the
  separate per-target retention table and its formatter fields.
- `ps`, `clients`, and `status` accept exact, repeatable `--filter` values and
  interruptible `--watch` refreshes. `--interval` controls refresh frequency,
  and `--count` bounds snapshots for automation.
- The TUI quit confirmation offers `c` for **Close & choose**: it stops the
  current runtime and opens the live runtime chooser without leaving the TUI.
  The chooser remains usable when no other runtime is available.

### Changed

- `kranz up` now creates a runtime without starting services, matching the TUI
  and MCP surfaces. Selectors still start the named services; `--start`
  explicitly starts every enabled service. Foreground ownership, log streaming,
  project exit codes, and `-d` behavior are unchanged. The redundant
  `--no-start` flag has been removed.

- Interactive `kranz init` is now a draft-based terminal wizard. It supports
  any number of editable and removable services and actions, independent
  project appearance controls with a live theme preview, and a final YAML or
  replacement diff before the only write. Init no longer scans `package.json`
  or implicitly imports nearby files; conversion requires explicit `--from`.

- The obsolete MCP `--attach-only` flag has been removed. Version-specific
  future-command wording in CLI help is now release-neutral.
- `kranz init --name NAME` is now the only project-name option. Global
  `-p/--project` consistently addresses a runtime and is rejected by `init`.
- Project, service, and port inspection now follow their entities explicitly:
  `kranz project`, `kranz services info SERVICE`, and
  `kranz ports inspect PORT`. Bare `services` and `ports` select their `list`
  operations. The overloaded `info` command and singular `port` group have
  been removed.
- Conflicting `graph --format` and `--output=json` selections now fail instead
  of silently choosing JSON. Help and shell-completion generation explicitly
  reject JSON output because their products are text artifacts.

- `kranz clients` now presents each connection in one compact `CLIENT` column,
  such as `TUI`, `CLI: foreground`, or `MCP: codex`. It no longer reports the
  runtime's background ownership connection as a client, matching `kranz ps`
  and the TUI Runtimes window. `kranz ps` now shows the owning supervisor's PID
  directly.
- The canonical action table shows whether each action requires confirmation.
- Root help keeps `actions` beside `services` and `tags`, matching the command
  model users configure and operate in the TUI.

## [0.13.1] - 2026-09-07

### Fixed

- A running runtime can no longer be stranded by the loss of its registry
  descriptor. Losing that one file used to make the project invisible to
  `kranz`, `kranz status`, and `kranz down` while a fresh start was still
  refused as already active, with nothing able to recover it. Each runtime
  now records its descriptor in the lock file it already holds, and
  discovery restores a missing descriptor from there whenever the lock is
  still held and the runtime still answers.
- Modal dialogs remain visually distinct from the dashboard on black and
  near-black terminal backgrounds.
- Opening Run history for a service or action with no runs now shows a
  dismissible explanation instead of appearing to do nothing. The Run history
  footer also advertises both arrow-key and `j`/`k` navigation.
- The runtime switcher now includes the current dashboard's `TUI` connection
  in `CLIENTS`, so concurrent `MCP` and `CLI` use stays visible on the current
  row. Client surfaces use a compact space-separated form such as
  `CLI MCP TUI` that fits in the 11-cell column.

## [0.13.0] - 2026-09-06

### Added

- The TUI can switch between local Kranz runtimes without restarting: press
  `p` for a live-updating list of every runtime registered on the machine,
  and connect to another one in place. Each visited runtime keeps its own
  selection, log filters, pinned log, and scroll position for the life of
  the TUI process.
- Losing the connection to the current runtime no longer closes the TUI; a
  recovery screen offers to restart the same project or choose another
  already-running runtime.
- Running bare `kranz` outside a project directory now opens the same
  runtime list immediately, when at least one local runtime is running,
  instead of failing outright.

### Changed

- Pressing `q` in the TUI always opens the quit confirmation, including when
  no service is running, so detaching can preserve the runtime and run history.
- Switching runtimes never stops, restarts, or cancels work already accepted
  by the runtime being left; an in-flight operation keeps running and its
  result is shown if you switch back to it later.
- Runtime discovery probes registered supervisors with bounded concurrency,
  so one slow socket does not consume the rest of the list's refresh budget.
- The runtime switcher now has aligned status, client-surface, service-count,
  uptime, and directory columns, including a visible table header.

### Fixed

- Runtime and run-history modals now fit narrow terminals by selecting compact
  table columns, wrapping complete shortcut groups, and reserving the wrapped
  footer's height instead of clipping content at the screen edge.
- Supervisor client surfaces and labels are stripped of terminal control
  characters and length-limited before they reach runtime lists or logs.

## [0.12.1] - 2026-09-02

This is the first published 0.12 release. The immutable `v0.12.0` tag stopped
in its pre-publish workflow and produced no GitHub release or downloadable
artifacts.

### Added

- The TUI quit confirmation can stop the runtime, detach while keeping it
  running, or stay in the TUI, with the same choices for keyboard and mouse.

### Changed

- TUI, CLI, foreground `up`, and MCP now connect to an independently owned
  per-project supervisor, so disconnecting a client does not stop services.
- Idle dashboards cache rendered state, suppress redundant frames, bound mouse
  refreshes, maintain log retention incrementally, and back off failed port
  discovery.

### Fixed

- Foreground `kranz up` now reliably preserves `SIGINT` and `SIGTERM` process
  death on macOS even when the signal was temporarily blocked during handler
  restoration.
- The release workflow now builds its pre-publish package snapshot through the
  pinned GoReleaser action, avoiding a newer Go toolchain requirement than the
  project declares while retaining amd64 and arm64 installation checks.

## [0.12.0] - 2026-09-02

### Added

- The TUI quit confirmation now offers three explicit outcomes: stop the
  runtime and quit, detach while keeping the runtime running, or stay in the
  TUI. The same choices are available from the keyboard and mouse, and the
  dialog still distinguishes managed processes, configured external stop
  commands, and external resources that Kranz will leave active.

### Changed

- Every project runtime now has an independent background supervisor. Bare
  `kranz`, foreground `kranz up`, attached TUIs, CLI commands, and MCP clients
  connect to that owner instead of tying service lifetime to a client process.
- Idle dashboards do substantially less work: rendered blocks and action state
  are cached, redundant frames are suppressed, mouse refreshes are bounded,
  log retention is maintained incrementally, and failed port discovery backs
  off until there is useful work to retry.
- `kranz clients` spells the built-in connection labels with the product name
  capitalised: `Kranz CLI`, `Kranz dashboard`, `Kranz attach`,
  `Kranz foreground`, and `Kranz background`.

### Fixed

- A regular development build refreshes both `bin/kranz` and the
  checkout-facing `bin/kranz-dev`, so a linked development command cannot lag
  behind a successful build.
- The configuration guide no longer shows `kranz path/to/kranz.yaml`, a form
  the CLI rejects; the documented spelling is `kranz -f path/to/kranz.yaml`.
- The `kranz ps` and `kranz clients` reference example now matches real output:
  a running runtime always has its owning process as a client, and the columns
  align the way `kranz clients` prints them.
- The reference documents `runtime.name` and the per-service
  `is_dotenv_disabled` field, which the schema already accepted.

## [0.11.1] - 2026-08-29

### Added

- `KRANZ_PROJECT`, `KRANZ_DIRECTORY`, and `KRANZ_CONFIG` provide environment
  defaults for the global `-p`, `-C`, and repeatable `-f` coordinates. Explicit
  command-line options always win, including replacement of inherited
  configuration layers.
- An installable English `kranz-services` agent skill teaches coding agents to
  discover and reuse the developer's live runtime, prefer MCP reads, route
  declared actions through Kranz, and keep lifecycle mutations explicit.

### Changed

- The colored site hero now reaches a running MoonFlight graph in a few
  seconds, runs `catalog-api/reindex` twice, and browses the two retained
  results instead of pinning duplicate copies of one service log. The actions
  guide includes its own focused numbered-run recording.

## [0.11.0] - 2026-08-28

### Changed

- **Breaking.** `kranz mcp` is no longer bound to one project. It starts
  without `-C`/`-p`, in any directory including one with no Kranz
  configuration, registers no runtime of its own, and never creates a runtime
  because a client connected. One global registration serves every project and
  every agent.
- **Breaking.** Every runtime-scoped MCP tool takes an optional `runtime`
  argument. The address resolves as: explicit argument, then the `-C`/`-p`
  pin, then the directory the MCP process was started in as a registry lookup,
  then `runtime_required` carrying every running runtime as a candidate.
  `runtimes` stays global and takes no `runtime`.
- **Breaking.** `schema_version` is `2`. `session` now names the runtime that
  answered the call rather than what the connection was bound to, and is
  absent from answers no runtime served. `current` is gone from the runtime
  listing. There is no transition period.
- **Breaking.** `kranz ps` drops the `MODE` column and gains `CLIENTS`. With
  the MCP adapter gone from the registry, the remaining modes described how a
  runtime was launched rather than what it is.
- `-C`, `-f`, and `-p` on `kranz mcp` are now deliberate pinning: the server
  resolves everything to that project and refuses any other address with
  `runtime_pinned`. Existing registrations keep working. `--attach-only` is
  accepted and ignored.

### Added

- MCP `up` starts the runtime of a project that has none, and starts no
  service. It requires `confirm: true`, and the runtime it creates is an
  ordinary detached background process that outlives the session. No other tool
  creates a runtime; every other tool answers `runtime_not_found` and names
  `up`.
- MCP `down` stops a runtime this MCP session started with `up`. Any other
  runtime answers `not_owned`.
- `kranz clients` lists the CLI, TUI, and MCP clients attached to each runtime,
  with surface, label, PID, and connection age. Runtimes are listed by `ps`;
  the clients working in them are a separate question.
- Runtime-scoped MCP resources have an addressed form,
  `kranz://runtimes/{runtime}/config` and so on, published through
  `resources/templates/list`.
- New causal codes: `runtime_required`, `runtime_pinned`, `not_owned`, and
  `runtime_version_mismatch`, which fails one call against an incompatible
  runtime while the process keeps serving every other one.

## [0.10.0] - 2026-08-28

### Added

- Stable absolute `SERVICE#N` and `OWNER/ACTION#N` identities across the TUI,
  CLI, runtime API, and MCP. Each real start has provenance, start reason,
  timing, live/final status, PID, exit code, and cause in a bounded per-target
  run catalog independent from log output and the transition journal.
- A run-aware TUI log viewer with Combined and Single run modes, previous/next
  and previous-failed navigation, a status-filterable keyboard/mouse run list,
  independent scroll/follow/search state, immutable historical pin/split
  snapshots, newer-run indication, and a quick return to latest.
- Explicit selected-run export to the terminal clipboard or a user-chosen file,
  including identity, provenance, canonical capture metadata, and exact
  truncation information. Run history remains scoped to the live runtime and
  is never persisted in the background.
- Completed runs can be removed from Run history with `d`, from the CLI with
  `kranz runs delete TARGET#N --confirm`, or through the MCP `run_delete` tool
  with `confirm: true`. Active runs are protected and run numbers are not reused.
- `kranz runs` and MCP run retention metadata expose the oldest retained run,
  independent run/entry/byte budgets, evicted summaries, and complete,
  partial, or unavailable output state.
- MCP runtime discovery through `kranz://runtimes` and the read-only `runtimes`
  tool. Results flag the connection's fixed binding; cross-runtime selector
  misses name matching sessions instead of implying global unavailability.
- `kranz mcp --attach-only` for agent registrations that must fail rather than
  silently create a missing runtime. Deliberate owner fallback now reports
  `owner_reason: created_missing_runtime` and hints about other live sessions.

### Changed

- Stdout, stderr, and lifecycle markers now share one capture-ordered sequence
  with timestamp and source. Config reloads appear inside the continuing run
  with their new generation instead of looking like a process restart.
- Relative log selectors such as `--run -1` resolve against the run catalog,
  while output always prints the absolute `#N` identity. A retained run whose
  prefix was evicted reports exact missing lines and bytes before its tail.

- Run view labels are a fraction instead of a phrase: `ALL RUNS`, `RUN #3/3`,
  and `RUN #2/3 · [L] LATEST` replace `ALL RUNS · INCLUDES NEW`,
  `LATEST RUN #3`, and `HISTORY · RUN #2 · 1 NEWER · [L] LATEST`. The words
  LATEST, HISTORY, and "N NEWER" each restated what the fraction already says.
- The action output title no longer repeats the run number in the target name,
  which in combined mode named a single run while the panel showed all of them,
  and no longer prints "succeeded" beside the `✓` that already means it. A word
  appears only where the indicator cannot carry the outcome: `×` covers both
  failed and timed out. That word now trails the run label instead of preceding
  it, so starting and finishing a run no longer slides the run position
  sideways under the cursor.
- The run list's filter moved into the `[Tab]` shortcut and is offered only
  when a filter would divide the list, and retention budgets appear only
  alongside a gap they explain, in readable units. On an intact history both
  lines only reported that nothing had been lost.

### Fixed

- The TUI run list now windows itself to the terminal height and shows a
  `position/total` indicator. A target retains up to a hundred runs, and the
  unwindowed modal grew past the screen, so the overlay clipped the selection
  and the shortcut footer while the cursor kept moving invisibly.
- Clicking a run in the run list now selects that run rather than one whose
  number is a prefix of it, so `#12` is no longer read as `#1`.
- The run list's `Tab` cycle now offers only the filters the focused target's
  history can satisfy. Services and actions use disjoint status vocabularies —
  a service that exits cleanly is `stopped` and never `succeeded` — so the
  fixed cycle always contained options that could match nothing.
- `logs --run N` for a run that is not retained now fails with
  `run_not_retained` and names the range each selected stream can answer for.
  Returning an empty success made a typo, a deleted run, and a run that
  produced no output indistinguishable.
- `kranz runs` prints retention and run summaries as two separate tables. They
  share no columns, and one tabwriter stretched the run table's `DURATION`
  column to fit a retention budget string. A target with no retained runs now
  shows `-` instead of `#0`.
- Run labels and action status separators are visually cleaner, the run catalog
  has an explicit column header, and the shortcut reference is narrower,
  shorter, and gives section headings a distinct neutral hierarchy.
- The isolated latest-run view now follows subsequent starts until the user
  explicitly enters history. Combined action output scrolls across all retained
  runs instead of using the latest result as its viewport boundary, and the
  shortcut reference is a sectioned single-column list.
- Run-view titles now distinguish auto-updating combined output, the latest
  isolated run, and historical runs without conflating "live" process state
  with history position. Pinned panels show the `Shift+3` unpin action, which
  now removes the existing pin from any focused panel.
- Config and MCP service views now redact credential-bearing URLs even when
  their environment variable name is not itself secret-looking.
- Replacing an in-process runtime can no longer capture the outgoing owner's
  project directory as its restore point, which could leave an embedded client
  or test process in a deleted temporary directory after shutdown.

## [0.9.0] - 2026-08-25

### Added

- A foreground stdio MCP adapter in the existing `kranz` binary. Coding agents
  attach to the same registry/IPC runtime as the TUI and CLI, with owner
  fallback only when no runtime exists.
- Versioned MCP resources and an explicit safe tool allow-list for services,
  plans, ports, bounded normalized logs, waits, actions, and lifecycle changes.
- Shared application contracts for selectors, plans, confirmation tokens,
  action-run result history, config redaction, primary service actions, and log
  queries used by both CLI and MCP.
- A runtime journal, and the `changes` tool that reads it. The difference
  between two `status` results is not what happened: a service that crashed and
  was restarted looks identical to one that never moved. `changes` returns
  service transitions, detected-port changes, action runs, and configuration
  reloads after a cursor, and reports `truncated` when its bounded history has
  already dropped part of the answer. `wait` hands back the same cursor, so
  "what happened while I waited" is one follow-up call.
- Structured causes on service state. A service that stayed stopped because a
  prerequisite failed now says so, naming the action and the run of it that
  failed, and the same applies to a port conflict, a failed dependency, a start
  that could not exec, and an unsuccessful exit. Reading the causal chain out of
  log text was the part an agent could get wrong.
- Probe detail on health: the target each readiness and liveness check
  contacted and the error it last returned, through the new `health` tool with
  its recorded history.
- Run numbers for services, not only actions. Every start opens a numbered run
  and the lines it produces carry it, so `kranz logs api --run -1` reads the
  newest start alone instead of a time range guessed around a restart. A service
  line is labelled with its run only when the window spans more than one start.
- `kranz://graph` and the `graph` tool: nodes for services, action groups, and
  actions, with `dependency`, `prerequisite`, and `owns` edges and live service
  state folded in.
- MCP reaches the rest of the service, action, and group surface it was missing:
  `reload` after an agent edits a configuration, `doctor` for the same preflight
  checks `kranz doctor` runs, `port_inspect` for who holds any local port, and
  loader diagnostics in `kranz://config`.
- Every MCP tool declares an `outputSchema`, and `resources/templates/list`
  answers with an empty list rather than a method-not-found error.

### Fixed

- `kranz down` now completes an MCP-owned runtime instead of only stopping its
  managed application state. It removes the old registry session before
  disconnecting attached MCP bridges, closes every supervisor client without a
  shutdown deadlock, and waits for disappearance before printing `Stopped`, so
  an MCP client's immediate restart can initialize against a fresh owner.
- An MCP tool that panics now fails that one call. The MCP process may also be
  the supervisor, where an unrecovered panic took every managed service down
  with it; a service the runtime declines to answer for is reported as
  `service_unavailable` instead of dereferencing nil.
- A resolved plan with no targets no longer reports one empty wave, which a
  reader counting waves took for work to do.
- A request cancellation whose id is spelled differently than the request spelled
  it (`1` against `1.0`) now cancels that request.
- `kranz doctor` and the MCP preflight run one implementation of the checks
  rather than two that could drift apart.
- A `wait` that times out says so. The runtime now owns the wait deadline; the
  delivery adapter's own request deadline expired first and reported a timeout
  as a cancellation, which named neither what it was waiting for nor why.
- A prerequisite failure keeps its identity across the runtime socket. An
  attached client received "operation_failed" and a sentence to parse, while
  the owner process saw the structured failure; both now get
  `prerequisite_failed` with the service, the gating action, and its run.

## [0.8.2] - 2026-08-24

### Added

- `--help` documents the options each command parses, not just their spellings
  in the usage line. A flag whose value carries meaning now says what it means:
  `--run N` explains that a negative N counts back from the newest buffered run,
  so `--run -2` is the run before the latest.
- The CLI reference documents `--run`, `--runs`, `--source`, `--with-actions`,
  the display flags, and `kranz logs clear`, which it had omitted.
- Shell completion covers each command's own options, not just the command
  names: `kranz logs --<TAB>` offers the log flags and `kranz logs clear --<TAB>`
  offers only the two that command takes. An option with a fixed set completes
  its values, and one that takes a path completes filenames.

### Fixed

- The generated bash completion no longer uses `mapfile`, which the bash 3.2
  that macOS ships does not have; sourcing it there answered every keystroke
  with "command not found".
- `kranz logs -f` no longer looks like a `--follow` shorthand. The global parser
  claims `-f` as `--config` wherever it appears, so the alias could never reach
  the logs command; `--follow` is the spelling.

## [0.8.1] - 2026-08-23

### Added

- `kranz logs OWNER/ACTION` reads an action's output after it has finished, so a
  report or a migration can be read again without running it a second time.
  Actions are addressed by the same name `kranz action run` uses.
- Run addressing for action logs. Every execution is numbered and framed in the
  buffer; `--run N` selects one, `--run -1` the latest, and `--runs N` the last
  N. `--since` still narrows by time, and the three compose with `--tail`.
- `--with-actions` folds an owner's actions into one timeline with the owner's
  own output, labelled per line. An action group has no output of its own, so
  its bare name reports what to name instead.
- `kranz logs clear [SELECTOR ...]` discards buffered history for what it names,
  or for the whole project with `--force`.
- Display flags for reading one stream back: `--plain` prints the output as the
  command printed it, `--no-timestamps` and `--no-labels` drop one column each,
  and `--source stdout|stderr|kranz` narrows by origin before the tail applies.
- `kranz status` accepts tags, which the other selector commands already did.

### Changed

- A bare action selector now shows its whole latest run. An action produces a
  finite report, and capping it at the last lines cut off the part explaining
  what the run did. Services keep the recent-lines default; `--tail` and `--all`
  override both.
- A selector has one meaning across the CLI: a name a service answers to means
  that service, and a name no service answers to is tried as a tag. `plan` and
  `ports` previously unioned the two, so they could cover different services
  than `start` and `stop` did for the same word.
- Log lines are labelled `[stream source]` rather than `[service/source]`,
  because the stream address itself now contains a slash for an action.
- JSON log events carry `stream`, `kind`, `owner`, `action`, and `run` in place
  of `service`.
- A project may no longer define an action group and a service with the same
  name. Every action under such a group was ambiguous and unreachable, while the
  configuration still validated cleanly; `kranz config check` now says so.

### Fixed

- `--tail N` returns N lines. A pipe hands Kranz whatever chunk it read, and a
  chunk could hold many lines while counting as one, so the flag returned an
  unpredictable number of lines and could cut in the middle of one. Captured
  output is now stored one line per entry, which also corrects the log search
  hit count in the interface, the `N lines omitted` cap on a failed lifecycle
  hook, and the service prefix printed by a foreground `kranz up`, all of which
  counted chunks.
- `kranz action run --output json` returns one array element per output line.

## [0.8.0] - 2026-08-21

### Added

- A complete command-line workflow over one project runtime. `kranz up -d`
  leaves a project running in the background; `kranz ps`, `status`, `logs`,
  `start`, `stop`, `restart`, `reload`, `attach`, and `down` drive it from any
  terminal, and `down --force` recovers a session that has stopped answering.
- `kranz init` creates a configuration, as a wizard when there is a terminal
  and from flags when there is not. It converts an existing Kranz, Process
  Compose, or Procfile source, offers `package.json` scripts as actions without
  running them, previews the file before writing it, never replaces an existing
  file without consent, and reloads what it wrote before reporting success.
- Project inspection that needs no running runtime: `config check`,
  `config show` with secrets redacted, `config explain` for per-field
  provenance, `doctor`, `list`, `info`, `plan`, `graph`, `ports`, and
  `port inspect`. `plan` prints the same dependency waves the supervisor gates
  readiness on.
- `kranz logs` with selectors, `--tail`, `--since`, and `--follow`. Log entries
  carry a source and a monotonic sequence, both preserved across a hot reload,
  so following resumes from a cursor instead of reprinting. A stopped service
  keeps its buffer.
- `kranz action list`, `action info`, and `action run`. An action is identified
  by owner and name together, and a failed action fails the command.
- `kranz completion` for bash, zsh, and fish, generated from the command tree so
  a shell cannot offer a command the binary does not have.
- `--output json` on non-interactive result commands, wrapping results and
  failures in one versioned envelope, with exit codes that distinguish usage,
  configuration, missing, conflicting, and unavailable. Mutation results name
  the runtime and services they changed; `init` and `up -d` report the
  resources they created, and failed diagnostics remain one valid result
  envelope with a non-zero exit code.
- Linux `.deb` and `.rpm` packages for amd64 and arm64, installing the binary,
  the shell completions, and the documentation. Package verification pins the
  container platform to the package architecture, so it also works from an
  Apple Silicon release machine; set `PACKAGE_ARCH=arm64` to test arm64.

### Changed

- A command group runs its obvious subcommand when invoked bare: `kranz config`
  shows the configuration, `kranz action` lists actions, and `kranz port 8080`
  inspects that port.
- `kranz ports` reports the ports a running runtime saw its services open, not
  only the ports the configuration declares.
- `kranz status` reports health, uptime, and detected ports, and shows `-`
  rather than `0` for a service that has no process of its own. `kranz ps`
  reports running and total services instead of a bare total.
- A service with no configured readiness or liveness probe now shows `-`
  instead of the misleading `ready`; JSON uses `null` for unconfigured
  probes.
- `kranz info SERVICE` adds what the service is doing right now when a runtime
  is up.
- `start`, `stop`, `restart`, `reload`, and `down` say what they changed. A stop
  that expands to dependents names all of them.
- A bare `kranz logs` returns the last fifty lines instead of every buffered
  line; `--all` returns everything.
- `kranz graph` draws a dependency tree instead of listing each service with its
  dependencies indented beneath it.
- `kranz config explain` on a single-layer project says every field comes from
  that layer instead of repeating the filename on every row, and lists only
  leaf fields rather than every mapping on the way down.
- A command that needs a runtime the project has not started now says how to
  start one instead of reporting that a runtime the user never named is missing.
- The positional configuration form is removed. `kranz prod.yaml` becomes
  `kranz -f prod.yaml`, and the old shape is recognised and answered with that
  correction. Bare `kranz` still opens the TUI and every existing configuration
  file loads unchanged.
- `-p` is optional for every command. Without it, the target runtime is the one
  the working directory's configuration names; with it, the explicit value
  always wins, including from a directory that has a project of its own.
  Previously `status` resolved the runtime from the directory while `start`,
  `stop`, `restart`, `reload`, and `down` required `-p`, so a service the tool
  had just listed could not be acted on without naming the project again.

## [0.7.2] - 2026-08-18

### Fixed

- Services, action groups, and actions are now listed in the order the
  configuration declares them instead of alphabetically. Layered configurations
  keep the order of the base file and append only the entries an override
  introduces, in the order the override declares them.

### Security

- The documentation site now builds against a patched Vite, resolving three
  Vite development server advisories and one esbuild development server
  advisory reported against the previous transitive dependency.

## [0.7.1] - 2026-08-17

### Fixed

- Double-clicking a service or action group now opens it consistently with the
  keyboard interaction.
- Mouse clicks now make the focused service or action the footer command target
  instead of operating on the service selected during startup. Explicit
  checkbox multi-selection is preserved, and service-only controls are hidden
  and blocked while an action or action group is focused.

## [0.7.0] - 2026-08-13

### Added

- Detached service supervision with optional lifecycle start, stop, status,
  and log commands, observe-only resources, external-state reconciliation, and
  `stop_on_exit` ownership.
- Configurable lifecycle start confirmation and a runnable detached lifecycle
  playground covering actions, health, dependencies, and status transitions.
- A VitePress documentation site configured for GitHub Pages at `/kranz/`,
  including guides, reference pages, safe runnable examples, and link checks.
- Beginner-oriented documentation, individual walkthroughs for every runnable
  example, theme-aware brand artwork, and responsive SVG lifecycle diagrams.
- `before_start` prerequisites: a service can require named actions to succeed
  before it starts, referencing its own, another service's, or an action
  group's action, running them once per session or before every start, and
  sharing one run between services that require the same prerequisite.
- A runnable prerequisites example, an annotated reference configuration that
  is loaded and validated by a test, a complete field-by-field configuration
  reference, and new CLI, appearance, troubleshooting, and Process Compose
  compatibility pages.
- Interactive actions: `interactive: true` hands the real terminal to a command
  that has to be answered, such as a migration that confirms before it writes,
  and records its exit code and duration when it finishes. Running one always
  asks first, warning that Kranz is about to leave the screen, so the interface
  never disappears unannounced. Lifecycle commands
  and prerequisites cannot be interactive, because both run unattended.
- A MoonFlight showcase example: shared detached infrastructure, a migration
  other services wait to finish, two APIs behind an edge gateway, a front end
  on a runtime-discovered port with a prerequisite, two workers, and a project
  action group. It is the project shown in the documentation recordings.
- Reproducible terminal recordings generated from tapes in
  `docs/assets/tapes/`, one per feature: actions, interactive handoff,
  dependency gates, log search, appearance, prerequisites, detached lifecycle,
  runtime ports, and the Procfile quickstart. The site hero and the quickstart
  were previously captured by hand and could not be reproduced.

### Changed

- `command` is now shorthand for `lifecycle.start` and is normalized before
  layered configuration merging.
- A lifecycle status probe now follows the ordinary shell convention by
  default: exit `0` means running and any other exit code means stopped.
  Declaring `stopped_exit_codes` opts into the three-way contract in which an
  unlisted code is unclassified and becomes `unknown`. A probe that produced no
  exit code at all is never reported as stopped.
- `lifecycle.status.stopped_interval` defaults to a flat `30s` instead of a
  value derived from `interval`.
- TUI service stops always require confirmation, including `s`, `Shift+S`,
  restart, and all-service variants.
- The README is now a concise project overview and quickstart, with detailed
  usage moved into the documentation site.
- Detached services with a status probe show a neutral checking state before
  the first observation and can attach to an already-running external resource
  without invoking the start command again.
- Successful lifecycle commands keep noisy tool progress out of service logs;
  failed lifecycle commands retain bounded diagnostic output.
- Quit confirmation now presents the actual exit plan, separating managed
  processes, detached stop commands, and detached resources that will remain
  running, with retained resources visually emphasized.
- The primary list panel is labeled `SERVICES`, `ACTIONS`, or
  `SERVICES/ACTIONS` according to whether it contains services, top-level
  action groups, or both.
- Lifecycle start confirmation highlights each affected service and the exact
  command awaiting approval, including confirmed dependency starts.
- Confirmed actions use the same visual hierarchy for their owner,
  description, and command so consequential operations stand out before run.

### Fixed

- Quitting Kranz while an action holds the terminal no longer blocks shutdown
  forever waiting for a command only the user can finish.
- Documentation recordings sit in an evenly padded frame instead of gaining
  vertical-only spacing from the surrounding paragraph.
- `disabled` services are now actually excluded from select-all and start-all
  batch operations instead of only displaying a badge that claimed they were.
- An out-of-range service status is no longer rendered as the deliberate
  `unknown` state.

## [0.6.1] - 2026-08-10

### Changed

- Modal dialogs now use borderless elevated surfaces with more deliberate spacing and an adaptive color-preserving scrim for both light and dark themes.

### Fixed

- Mouse tracking is periodically re-enabled and restored on focus, so clicks recover when an integrated terminal silently drops mouse reporting.
- Returning focus to the terminal no longer starts a background-color probe that could briefly flash or repaint the TUI.
- Global and project appearance saves now require explicit confirmation, show the exact destination, and reuse the theme picker's styled appearance summary.

## [0.6.0] - 2026-08-06

### Added

- Live six-digit hex editors for custom accent and canvas colors in the theme picker, including keyboard editing, paste, mouse focus, immediate swatches, and preview updates.
- Custom `#RRGGBB` canvas values in `ui.background`; Kranz derives the remaining palette and readable text set from the selected canvas.
- A theme-picker action to reload the saved project and personal appearance without restarting Kranz.

### Changed

- Accent and canvas controls now cycle among the sources that actually exist, preserving custom colors after another source is previewed.
- Theme previews now resolve the complete candidate appearance, including project, theme, and custom color sources, and modal styling is consistent across confirmations and editors.
- Service Details are organized more clearly, project-local working directories are shown relative to the directory Kranz runs in, and stopped services with a dynamic health target show `[PORT]` instead of suggesting that listener detection is still running.

### Fixed

- Theme-picker state and layout remain stable while sources are edited, applied, saved, or reloaded.
- Modal borders are painted on the modal surface instead of inheriting the canvas behind them.
- User-entered accent colors are rendered verbatim rather than being silently shifted to meet an automatic contrast floor.

## [0.5.0] - 2026-08-04

### Added

- Native zero-configuration loading for `Procfile` and `Procfile.dev`, including strict parsing, adjacent `.env` loading, configuration watching, and commands that run from the Procfile directory.
- Runtime discovery of TCP listeners opened by a service or its child processes on macOS and Linux, with distinct declared and detected port roles in Details.
- Dynamic TCP and HTTP health targets that can follow a single detected listener or select one from a sorted multi-port service.
- Runnable Procfile, native Kranz YAML, Process Compose, and runtime-port examples in the repository.

### Changed

- Configuration auto-discovery now falls back to `Procfile.dev` and then `Procfile` after native Kranz and Process Compose files.
- Dashboard panel titles now sit within their borders, preserving more room for service details and logs while making focus clearer.
- The theme picker now separates temporary apply, global save, and project save actions, with clearer shortcuts and layout.

### Fixed

- Linux listener smoke coverage now verifies that its real test socket is released after inspection.
- Release automation now publishes the matching version section from this changelog as the GitHub Release body.

## [0.4.0] - 2026-08-01

### Added

- Full line editing in the regex log search, with caret movement, `Home`/`End`, `Ctrl+W` word deletion, `Ctrl+U` erase to the caret, and `Ctrl+V` paste.
- Horizontal scrolling in the search editor so a pattern wider than the bar stays visible under the caret.
- `Esc` in the dashboard to clear an active log filter, separating leaving the search from resetting the filter.
- A blink on the filtered log panel when a click lands outside the open search editor.
- A pinned golangci-lint configuration and a CI lint job.

### Changed

- `Enter` in the regex log search now applies the query without closing the editor, so a pattern can be refined in place.
- `Esc` in the regex log search now closes the editor and keeps the applied filter, discarding edits made since the last `Enter`.
- `Tab` now jumps to the first match when switching to highlight mode over an applied pattern.
- Opening the search now focuses the log panel being filtered, from both the keyboard and the footer control.
- `make lint` now runs a pinned golangci-lint through `go run` and no longer requires a local install.
- Race-detector tests now run on macOS as well as Linux in CI.

### Removed

- An unreachable start-all code path in the UI layer that was never bound to a key.

### Fixed

- Follow-up messages from the search editor are now forwarded to it, so clipboard paste and the caret blink work.
- A `//nolint` directive in the terminal background probe that used an unsupported separator and therefore suppressed nothing.
- Deprecated `lipgloss.Style.Copy` calls.
- A configuration test that wrote into the tracked `testdata` directory and left process environment changes behind.
- Log searcher tests that ignored the error from setting their pattern, so a broken pattern would have made them assert nothing.

## [0.3.0] - 2026-07-27

### Added

- `Left` and `Right` navigation to cycle the focused Services/Tags panel.
- Color-coded service state in focused and pinned log titles.
- Distinct lifecycle log boundaries for starts, stops, exits, and recovery attempts.
- Last-start, uptime, last-exit, and clearer restart-limit information in Details.
- Dependency-aware shutdown that stops transitive dependents before their dependencies.
- `Shift+S` forced shutdown for stopping only the selected targets.

### Changed

- Log clearing now asks for confirmation and targets the focused log panel, including pinned logs.
- Ordinary service output now uses neutral theme text while source prefixes are muted and Kranz lifecycle messages use a dedicated system color.
- Panel titles now separate their dynamic metadata consistently with a vertical divider.

### Fixed

- Mouse hover and wheel events now focus and scroll the panel beneath the pointer.
- The Forest theme now uses neutral primary text instead of a green-tinted near-white.

## [0.2.0] - 2026-07-26

### Added

- Expandable tag groups with aggregate details and inline service navigation.
- Tag selection that automatically selects every matching service.
- `Tab` and `Shift+Tab` navigation across dashboard panels, including pinned logs.

### Fixed

- Disabled ambiguous log pinning while a tag group row is focused.

## [0.1.1] - 2026-07-25

### Added

- Compact dashboard panels that collapse inactive sections in short terminals.
- Width-aware Details rendering for ports, ownership, directories, descriptions, tags, dependencies, checks, lifecycle settings, environment files, and commands.

### Fixed

- Mouse-wheel navigation in the Services and Tags panel.
- Homebrew formula generation to install the published release binaries correctly.

## [0.1.0] - 2026-07-22

### Added

- Keyboard-first service orchestration with dependency-aware and forced startup.
- Readiness and liveness checks, port ownership inspection, and safe external-port release.
- Searchable, wrappable, timestamped, and pinnable service logs.
- Contrast-oriented themes with independent project accent and terminal/theme background sources.
- Light and dark variants for every theme, with persisted Auto/Dark/Light selection.
- Explicit global-user and project-config save destinations in the live theme picker.
- Native compatibility for common Process Compose configurations.

[Unreleased]: https://github.com/kranz-org/kranz/compare/v0.22.1...HEAD
[0.22.1]: https://github.com/kranz-org/kranz/compare/v0.22.0...v0.22.1
[0.22.0]: https://github.com/kranz-org/kranz/compare/v0.21.1...v0.22.0
[0.21.1]: https://github.com/kranz-org/kranz/compare/v0.21.0...v0.21.1
[0.21.0]: https://github.com/kranz-org/kranz/compare/v0.20.1...v0.21.0
[0.20.1]: https://github.com/kranz-org/kranz/compare/v0.20.0...v0.20.1
[0.20.0]: https://github.com/kranz-org/kranz/compare/v0.19.1...v0.20.0
[0.19.1]: https://github.com/kranz-org/kranz/compare/v0.19.0...v0.19.1
[0.19.0]: https://github.com/kranz-org/kranz/compare/v0.18.1...v0.19.0
[0.18.1]: https://github.com/kranz-org/kranz/compare/v0.18.0...v0.18.1
[0.18.0]: https://github.com/kranz-org/kranz/compare/v0.17.1...v0.18.0
[0.17.1]: https://github.com/kranz-org/kranz/compare/v0.17.0...v0.17.1
[0.17.0]: https://github.com/kranz-org/kranz/compare/v0.16.5...v0.17.0
[0.16.5]: https://github.com/kranz-org/kranz/compare/v0.16.4...v0.16.5
[0.16.4]: https://github.com/kranz-org/kranz/compare/v0.16.3...v0.16.4
[0.16.3]: https://github.com/kranz-org/kranz/compare/v0.16.2...v0.16.3
[0.16.2]: https://github.com/kranz-org/kranz/compare/v0.16.1...v0.16.2
[0.16.1]: https://github.com/kranz-org/kranz/compare/v0.16.0...v0.16.1
[0.16.0]: https://github.com/kranz-org/kranz/compare/v0.15.2...v0.16.0
[0.15.2]: https://github.com/kranz-org/kranz/compare/v0.15.1...v0.15.2
[0.15.1]: https://github.com/kranz-org/kranz/compare/v0.15.0...v0.15.1
[0.15.0]: https://github.com/kranz-org/kranz/compare/v0.14.0...v0.15.0
[0.14.0]: https://github.com/kranz-org/kranz/compare/v0.13.1...v0.14.0
[0.13.1]: https://github.com/kranz-org/kranz/compare/v0.13.0...v0.13.1
[0.13.0]: https://github.com/kranz-org/kranz/compare/v0.12.1...v0.13.0
[0.12.1]: https://github.com/kranz-org/kranz/compare/v0.12.0...v0.12.1
[0.12.0]: https://github.com/kranz-org/kranz/compare/v0.11.1...v0.12.0
[0.11.1]: https://github.com/kranz-org/kranz/compare/v0.11.0...v0.11.1
[0.11.0]: https://github.com/kranz-org/kranz/compare/v0.10.0...v0.11.0
[0.10.0]: https://github.com/kranz-org/kranz/compare/v0.9.0...v0.10.0
[0.9.0]: https://github.com/kranz-org/kranz/compare/v0.8.2...v0.9.0
[0.8.2]: https://github.com/kranz-org/kranz/compare/v0.8.1...v0.8.2
[0.8.1]: https://github.com/kranz-org/kranz/compare/v0.8.0...v0.8.1
[0.8.0]: https://github.com/kranz-org/kranz/compare/v0.7.2...v0.8.0
[0.7.2]: https://github.com/kranz-org/kranz/compare/v0.7.1...v0.7.2
[0.7.1]: https://github.com/kranz-org/kranz/compare/v0.7.0...v0.7.1
[0.7.0]: https://github.com/kranz-org/kranz/compare/v0.6.1...v0.7.0
[0.6.1]: https://github.com/kranz-org/kranz/compare/v0.6.0...v0.6.1
[0.6.0]: https://github.com/kranz-org/kranz/compare/v0.5.0...v0.6.0
[0.5.0]: https://github.com/kranz-org/kranz/compare/v0.4.0...v0.5.0
[0.4.0]: https://github.com/kranz-org/kranz/compare/v0.3.0...v0.4.0
[0.3.0]: https://github.com/kranz-org/kranz/compare/v0.2.0...v0.3.0
[0.2.0]: https://github.com/kranz-org/kranz/compare/v0.1.1...v0.2.0
[0.1.1]: https://github.com/kranz-org/kranz/compare/v0.1.0...v0.1.1
[0.1.0]: https://github.com/kranz-org/kranz/releases/tag/v0.1.0
