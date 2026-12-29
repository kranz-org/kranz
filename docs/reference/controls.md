# Keyboard shortcuts

This is the complete keyboard shortcut reference for the Kranz terminal UI.
Press `?` inside Kranz to open the help section list. Start typing to search
shortcuts and descriptions across all sections, or select a section with the
arrow keys and open it with `Enter`. Within a section, `/` opens search and
`Esc` returns to the section list. Press `Esc` from the list to close help.
Use `Page Up` and `Page Down` to move through longer lists or results.
Mouse interaction is also available for panels, rows, checkboxes, modal
actions, search controls, and the theme picker.

## Navigation

| Key | Action |
| --- | --- |
| `1`, `2`, `3` | Focus Services/Tags, Details, or Logs |
| `t`, `←` / `→`, or `1` again | Switch Services and Tags |
| `Tab` / `Shift+Tab` | Focus next or previous panel |
| `↑` / `↓`, `j` / `k` | Navigate or scroll |
| `Shift+3` | Pin the current run, or unpin the existing view from any panel |
| `Enter` | Expand/collapse tags, Compose groups, services, actions, or action groups |
| `g` | Open the read-only [project topology](../guide/tui#inspect-project-topology) from any dashboard panel |

In topology, scroll with `↑` / `↓`, `j` / `k`, or the mouse wheel. Use
`Page Up` / `Page Down` to move by a page and `Home` / `End` to jump to
either end. Press `Esc`, `q`, or `g` to close.

## Lifecycle and actions

| Key | Action |
| --- | --- |
| `Space` | Select/unselect a service or tag |
| `s` | Start dependencies and targets, confirm stop, or run focused action |
| `Shift+S` | Start or stop only the selected targets, or the focused target when there is no selection |
| `r` | Start the focused service with its dependencies, or confirm restarting it and its active dependents. On a Compose group header, review the stack restart plan. |
| `Shift+R` | Start or restart only the selected targets, or the focused target when there is no selection |
| `Ctrl+R` | Confirm restart of all active services |
| `a` | Select or clear all services |
| `Shift+A` | Replace the selection with the focused service and its direct and transitive dependencies, or clear it if the same set is already selected |
| `Shift+D` | Replace the selection with the focused service and its direct and transitive dependents |
| `Shift+Q` | Add the focused service and the direct and transitive dependencies of focused or selected services to the selection |
| `Shift+E` | Add the focused service and the direct and transitive dependents of focused or selected services to the selection |
| `Ctrl+A` | Confirm stop all |
| `Shift+T` | Clear tag selection |

`Shift+S` and `Shift+R` act on the chosen targets without bringing other
services into the operation through the dependency graph.

### Dependency and plan viewer

| Key | Action |
| --- | --- |
| `Shift+G` | Open Graph for one target or Steps for multiple targets |
| `1` / `2` | Show Graph or Steps for the current targets |
| `Tab` / `Shift+Tab` | Switch between Graph and Steps for the selected operation |
| `d` / `u` | Independently show or hide dependencies or dependents in the tree |
| `←` / `→` | Cycle through Start, Stop, and Restart in the current view |
| `s` / `x` / `r` | Choose an operation or request its confirmation |
| `f` | Toggle whether the operation applies only to the targets |
| `Enter` | Run the selected operation in Graph or Steps. Restart skips stopped targets. |
| `↑` / `↓`, `j` / `k`, mouse wheel | Scroll the current view |
| `Page Up` / `Page Down`, `Home` / `End` | Scroll by a page or jump to the first or last row |
| `Esc` | Dismiss confirmation or close the viewer |

The viewer stays open during execution and shows the result in either view.

### CPU and memory

Press `Shift+P` from the dashboard to open resource details for the focused
service. Press `Ctrl+P` to open the Resources list. It shows lifecycle states
alongside the latest samples. It opens with local services, including queued
services, services starting or waiting for readiness, and services stopping.
External service rows are hidden by default. The Environments tab compares system
load and project usage across machines, including hidden services.

| Key | Action |
| --- | --- |
| `Enter` | Open the selected service or supervisor's CPU and memory charts and process list, or open a selected runtime's service list |
| `l` | From a supervisor's services, open Supervisors. From Supervisors, return to the service list you came from. From details, return to the parent list. |
| `1` / `2` | Select Services or Environments. At the top level, select Supervisors or All services. |
| `Tab` / `Shift+Tab` | Cycle tabs, as in the dependency viewer |
| `[` / `]` | Select the previous or next environment on either tab. Press `Enter` on an environment to list its services. |
| `Space` | Freeze or resume the list or charts |
| `f` | Include stopped services or return to the active list |
| `e` | Show external services, including Docker metrics, or return to local processes only |
| `↑` / `↓`, `k` / `j`, mouse wheel | Select a row or scroll process details |
| `Page Up` / `Page Down`, `Home` / `End` | Scroll by a page or jump to the start or end |
| `↑` from the first row | Focus the sort header on a live list. Use `←` or `→` to choose a column, `a` or `d` to set ascending or descending order, and `↓` to return to the rows |
| `w` / `Shift+W` | Move forward or backward through the chart windows of 1, 2, 5, and 10 minutes and 1 hour |
| `r` / `Shift+R` | Move forward or backward through the live refresh intervals of 1, 2, 5, and 10 seconds |
| `Esc` | Return from details to the parent list, or close Resources from a list or directly opened details |
| `Ctrl+P` or `q` | Close Resources |

Click a sortable column heading to change the sort. To see another runtime's
services, press `l` from the initial service list to reach Supervisors,
select the runtime, and press `Enter`.

### Action parameters

An action whose command is assembled from values ends in `◆`, and `c` opens
those values as a form. `Enter` or a double click on the action row toggles
its parameters. A single click on a parameter or option only focuses it, so its
details can be read without changing the value. Double-click a parameter to toggle
a checkbox, expand or collapse its options, or edit text and numbers; double-click
an option to select or toggle it. On a parameter, `Enter` opens it: a checkbox toggles, a list of options
opens for `Enter` or `Space` on the chosen value, and a text or number parameter becomes
editable in place, where `Enter` keeps what was typed and `Esc` restores the
previous value. `Space` marks a value without opening anything, `←` and `→` walk a list of
values or count a number up and down (by ten with `Shift`), and `d` switches a
parameter off entirely, so it reads `DISABLED` and contributes nothing — which
is different from holding its default. Press `d` again to re-enable it.
A parameter that takes a set of
values draws its options as `▣`/`▢` boxes and keeps every one that is checked; a
parameter that takes one draws them as `◉`/`○`. A typed value is underlined, the
way an input field is.

The first row under an open action is the exact invocation, marked with `$` the
way run output is. When the current values cannot build one, that row turns red
and shows the template instead, the value that blocks it is red, and its name
carries the accent; what is actually wrong is said in the details panel. `s` runs
the action from its own row or from the command row — a parameter row offers
neither run nor start, only the form — and a value that asks for confirmation
opens the usual modal showing that same invocation. While a parameter row is
focused, the details panel describes what that parameter accepts, what it holds,
which of its values ask before they run, and, while one is being typed, how to
keep or discard it.

### The parameter form

`c` opens the same values as a form, with the command they build pinned above
the fields. It is the better place for an action with more than a couple of
settings, or when the tree has scrolled the command out of sight. Under each
field is the line that says what it accepts, and that same line turns red with
the reason when the value stops satisfying it.

| Key | Action |
| --- | --- |
| `↑` `↓` or `k` `j` | Move between fields |
| `←` `→` or `h` `l` | Move through a field's values, choosing as it goes for a single choice |
| `Space` | Check a box, or add and remove one value of a set |
| `Shift` + `←` `→` | Count a number by ten |
| `d` | Switch the parameter off, so it is left out of the command |
| `Enter` | Type into a text or number field; `Enter` keeps it and `Esc` discards it |
| `s` | Run what the command line shows |
| `Esc` | Close the form |

Outside a parameterized action `c` keeps its usual meaning of clearing logs.

## Logs

| Key | Action |
| --- | --- |
| `/` | Open regex search |
| `Enter` in search | Apply without closing |
| `Tab` in search | Toggle filter/highlight |
| `Esc` | Close search or clear an active filter |
| `n` / `Shift+N` | Next/previous highlighted match |
| `w` | Toggle wrapping |
| `i` | Toggle captured-at time |
| `f` | Pause/resume following |
| `c` | Confirm clear focused logs |
| `h` | Health history |
| `n` | Notifications when highlight search is inactive |
| `Ctrl+G` | Toggle configured log processing or open the configured terminal log viewer |
| `x` | Toggle Combined/Single run |
| `Shift+X` | Switch all services between their latest run and Combined logs |
| `[` / `]` | Previous/next run |
| `Shift+F` / `l` | Previous failed run / latest run |
| `v` | Open the filterable run list |
| `Shift+3` | Pin the selected `{target, run, view mode}` snapshot |
| `e` / `Ctrl+E` | Export selected run to clipboard / chosen file |

The log header names the history position as a fraction. `ALL RUNS` accepts new
output, `RUN #3/3` is the newest run in isolation, and `RUN #2/3 · [L] LATEST`
is an older one — the numerator is the run's absolute identity and the
denominator is the newest run, so the position, the distance from the end, and
the existence of newer runs are one reading rather than three phrases. The
panel title names the target once; it does not repeat the run number the label
already carries. A pinned panel is frozen and shows `Shift+3 UNPIN` in its
title; while any pin exists the footer starts with `[Shift+3] unpin`, and the
shortcut works from every panel.

An action's outcome is the status indicator. The word appears after the run
label, and only where the glyph cannot carry the difference: `×` covers both
`FAILED` and `TIMED_OUT`, while `✓` and "succeeded" would say the same thing
twice. Keeping the word behind the label matters because it exists only while a
run is live — in front of the label it moved the run position on every start
and every finish.

The run list windows itself to the terminal and shows a `position/total`
indicator when the history is longer than the window, so the selected row and
the shortcut footer stay visible however far back the selection is. Its
`[Tab]` shortcut carries the active filter and appears only when a filter would
actually divide the list: a candidate is offered only if it selects some but
not all retained runs, so three successful actions have nothing to filter and
one failure among them makes `failed` worth offering. Retention budgets are
shown only alongside a gap they explain — dropped summaries, or runs whose
output the buffer no longer holds.

`RUN #N/N` follows future starts automatically. Choosing an older run with `[`,
the catalog, or previous-failed navigation pins the selection; it remains
stable until `l` returns to the latest run. The all-runs view scrolls across
the complete retained output of service and action runs.

The in-app `?` reference is a compact, scrollable single column with separate
sections for navigation, services, action parameters and forms, logs, the run
list, text selection, search, appearance, and application controls.
Neutral section headings are visually distinct from the
accent-coloured shortcuts.

Inside the run list (`v`), use `↑`/`↓` or `j`/`k` to select a run, `Tab` to
cycle available status filters, and `Enter` to show the selected run. `d`
deletes a completed run after confirmation; active runs cannot be deleted.
`Esc`, `q`, or `v` closes the list. If the target has never run, `Enter` or
`Esc` closes its explanation.

## Application

| Key | Action |
| --- | --- |
| `Ctrl+P` | Open Resources |
| `Shift+P` | Open resource details for the focused service. Press `Esc` to close directly. |
| `Ctrl+T` | Theme and appearance picker |
| `Ctrl+L` | Apply detected configuration changes and reload terminal appearance |
| `Ctrl+O` | Hand the terminal to a shell. On Windows, type `exit` to return. On macOS and Linux, press `Ctrl+O` again or exit the shell. |
| `m` | Open the configuration map |
| `p` | Switch to another local Kranz runtime |
| `?` | Help |
| `q` | Open the quit confirmation from the dashboard |
| `Ctrl+C` | Start shutdown without opening the confirmation |

The quit confirmation shows the complete shutdown plan. `Enter` or `y` starts
shutdown and opens progress, `d` detaches the TUI while keeping the runtime
running, and `c` stops the current runtime and opens the live runtime chooser
without leaving the TUI. `Esc` or `n` stays on the current dashboard. Shutdown
stops process-owned services and only detached services with
`stop_on_exit: true`. Other external resources are listed and remain active.

### Shutdown progress

| Key | Action |
| --- | --- |
| `Esc` | Hide the progress view and follow shutdown in the dashboard footer |
| `a` | Cancel shutdown. Stops already in progress finish, and the remaining services keep running |
| `q` | Quit the TUI and let the runtime finish shutdown |

The footer keeps the available actions after you hide progress. Cancellation
leaves the runtime and its remaining services running. Completed stops stay
in effect. When shutdown succeeds, any TUI still following progress exits.

In the runtime list opened with `p`, `Enter` attaches to another compatible
runtime or closes the list when the current runtime is selected. Press `s`
on any other highlighted runtime to review and confirm its shutdown without
attaching; the TUI stays open. The current runtime has no stop shortcut in
this list. Use `q` from its dashboard for its full exit choices. If the
selected runtime has an incompatible protocol, the confirmation lists verified
managed processes and warns that detached resources may remain running.

## Configuration map

`m` opens a read-only map of where the effective configuration came from. It
never reads or writes a file: every row is derived from the configuration the
runtime already loaded. The default **by source** view lists the resolved files
in deterministic order, drawn as the include tree.
How each file joined the merge follows its name in parentheses: `(explicit)`,
`(via glob)`, `(via discover)`, `(override)`, or `(virtual root)`, with an exact
include left untagged, plus `(truncated)` when an include budget cut a source's
children. Under each file it names the services that file defined, the fields
it overrode grouped under `overrides FILE:` for the earlier file whose value
they replaced, and `sets:` for fields no earlier file had set. `Tab` switches to the **by service**
view: one row per service with the file that defined it, and every later
override layer with its fields beneath, so "which file changed this service?" is
one glance away. `↑`/`↓` (or `j`/`k`) scroll a long map line by line,
`PgUp`/`PgDn` page through it, `Home`/`End` (or `g`/`G`) jump to either end, and
`Esc` closes it. `kranz config sources` and `kranz config sources --by-service`
print both views without colour from the same layout, so the dashboard and the
CLI cannot disagree about merge order or attribution.

## Switching runtimes

`p` opens a list of every Kranz runtime registered on the machine, current
runtime first, then the rest ordered by how recently they started. It
refreshes on its own while open — a runtime that starts or stops elsewhere
appears or disappears without reopening the modal.

| Key | Action |
| --- | --- |
| `↑` / `↓`, `j` / `k` | Move the selection |
| `Enter` | Connect to another compatible runtime, or close the list on the current one |
| `s` | Review and stop the selected other runtime |
| `Esc` or `p` | Close the modal and stay on the current runtime |

Uptime in the runtime list and service Details uses whole units separated by
spaces: `42s`, `3m 12s`, `10h 20m`, `2d 4h 15m`, `2w 4d 5h`,
`1mo 2d 3h`, or `1y 2mo 3d`. Smaller units are truncated. Calendar years
and months are calculated in UTC; dates clamp to the last day of a month
when necessary.

Configured durations such as action timeouts, shutdown timeouts, and restart
backoff omit zero units while preserving their exact value: `10m`, `1m 30s`,
`1h 5s`, or `500ms`. Completed action durations use the same spacing and retain
their existing millisecond precision.

The table has separate `RUNTIME`, `STATUS`, `CLIENTS`, `SERVICES`, `UPTIME`,
and `DIRECTORY` columns. `STATUS` is `current` for the runtime already open
and `started` for another available runtime. `CLIENTS` lists the unique client
surfaces connected to it (for example `CLI MCP TUI`) without counts. The
current row includes the dashboard's own `TUI` connection, so another `MCP` or
`CLI` client remains visible beside it. The compact labels fit three standard
surfaces in the 11-cell column, while
`SERVICES` shows running/total in the same `3/5` form as `kranz ps`. A runtime
running an incompatible protocol version, or one the switcher cannot currently
reach, cannot be attached to; the row explains why and `s` offers a confirmed
stop. In a narrow terminal the directory is dropped
first, then the client surfaces shorten, then the runtime name; `UPTIME` and
`CLIENTS` disappear only after that, and `STATUS` and `SERVICES` are the last
to give up any width. Mouse clicks move the selection the same way arrow keys
do, and a second click on the same row within the usual double-click window
connects to it.

The runtime and Run history modals keep a small dashboard gutter instead of
growing to the full terminal width. When space is limited, their tables remove
secondary columns and shorten cells before any horizontal clipping occurs.
Shortcut groups wrap onto complete additional rows, and list windowing reserves
those rows so the cursor and close action remain visible.

Connecting is all-or-nothing: Kranz only switches once the new runtime has
answered a handshake and handed over its configuration and current state. A
failed connection leaves the previous runtime's dashboard exactly as it was,
with an error explaining why. Switching never stops, restarts, or otherwise
disturbs the runtime being left — a start, stop, or restart it already
accepted keeps running, and its result is shown if you switch back before it
finishes. Each visited runtime keeps its own selection, filters, pinned log,
and scroll position for the life of the TUI process; none of it is written to
disk, and it is cleared on exit.

If `kranz` is started outside a project directory but at least one local
runtime is already running, the switcher opens immediately instead of
failing. If neither a configuration nor a runtime is found, Kranz prints an
error to the terminal and exits without opening a screen at all.

### If the current runtime stops

Losing the connection to the runtime the dashboard is showing does not close
the TUI. Instead it shows a recovery screen:

| Key | Action |
| --- | --- |
| `r` or `Enter` | Restart the same project's runtime and reattach |
| `c` | Choose a different, already-running runtime |
| `q` or `Ctrl+C` | Close only the TUI |

The same chooser opens immediately after **Close & choose**. If no runtime
remains, the empty list is valid; press `q` to leave the TUI or `Esc` to return
to the recovery actions.

A restart reuses the project directory and configuration paths Kranz already
had for that runtime; it does not repeat any command a user typed. If it
fails, the reason stays on screen and either action can be tried again. Both
options are also available by clicking their label.

## Select and copy log fragments

In a focused main or pinned log panel, press `y` or drag to select text.
Dragging can start in empty space, including row padding or below the logs.
A plain click only focuses. Double click selects a non-whitespace token; triple
click selects a logical line. Click outside the selection to clear it;
Shift-click extends an existing selection.
Generated timestamps and source labels are excluded from copied text.
Service and action logs support both Combined and Single run views.

| While selecting | Action |
| --- | --- |
| `Up/Down`, `j/k` | Replace the selection with one logical line |
| `Shift+Up/Down` | Extend the line range |
| `PageUp/PageDown` | Move by a page of lines |
| `Alt+PageUp/PageDown` | Extend the range by a page (Shift-page is not decoded by the terminal library) |
| `Home/End`, with `Shift` to extend | First/last snapshot line |
| `a` | Select visible viewport text, including partial wrapped lines |
| `Shift+A` | Select all retained text in the frozen snapshot, respecting the current run and filter |
| `w` | Toggle wrap; preserve the selected source offsets |
| `Enter` | Copy selected text |
| `Esc` | Done; restore previous follow/pause or browse position |

Copy keeps the selection for retry. Scrolling uses the frozen snapshot;
other panels and services keep updating. Selection never crosses panel borders.
Keyboard selection chooses full logical lines, including an invisible nowrap
tail; mouse selection chooses grapheme boundaries. `Ctrl+C` keeps interrupt/quit
semantics. `c` is inactive while selecting; leave selection before clearing logs.
Lifecycle shortcuts require leaving selection first. `e`/`Ctrl+E`
continue to export a whole run outside selection.
