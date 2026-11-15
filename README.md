# gosyncnotifier

🚧 This program is still in very early stage, work in progress 🚧

This is a small utility for invoking a sync executable such as `rsync`, `rclone`, or similar tools based on timer and file modification events.

It is based on the idea described in [this blog post](https://book.rymcg.tech/blog/linux/rclone_sync/), just written into a general tool in golang.

## Overview

`gosyncnotifier`/`gosn` watches a directory for changes and triggers a command when:

- a file is created, modified, or deleted
- a timer interval elapses

This is useful for:

- keeping a remote destination in sync
- running a sync step after local file updates
- reducing the need for manual sync commands during frequent file changes
- running other tasks on file changes, such as compiling

## Features

- watches file system activity recursively (create, modify, delete)
- coalesces bursts of file events and runs the command once after a quiet period (debouncing, default 1s)
- triggers a configurable sync command, run as `<program> arg1 arg2 ...`
- optional `-precmd` shell check that gates every run (e.g. skip syncing on a metered connection) and `-postcmd` shell hook that runs afterwards (e.g. report conflicts produced by `rclone bisync`)
- supports time-based sync intervals, which reset whenever file activity is observed
- works with common sync tools such as `rsync`, `rclone`, and similar executables
- provides desktop notifications via D-Bus, with an optional `notify-send`-compatible command backend
- ships a companion `gosnctl` binary talking to `gosn` over a Unix control socket: status, pause/resume (optionally timed), toggle pause state, and trigger a run
- configurable log level (`debug`, `info`, `warn`, `error`)
- graceful shutdown on `SIGINT` (Ctrl-C) and `SIGTERM`
- lightweight Go-based implementation

## Installation

Requires Go 1.26 or later.

From source:

```bash
git clone https://github.com/bosim/gosyncnotifier.git
cd gosyncnotifier
go build -o gosn ./cmd/gosn
go build -o gosnctl ./cmd/gosnctl
```

Or install the binaries with Go:

```bash
go install github.com/bosim/gosyncnotifier/cmd/gosn@latest
go install github.com/bosim/gosyncnotifier/cmd/gosnctl@latest
```

The binary is installed into `$(go env GOPATH)/bin` (usually `~/go/bin`), which
must be on your `$PATH` to invoke `gosn` directly.

Run the test suite with:

```bash
go test ./...
```

## Usage

Run `gosn --help` to get a full description of options:

```
gosn - run commands based on timer or file activity

Basic syntax:
  gosn <flags> -- <command>

The command is run when the timer triggers or file activity occurs

The following flags are available:

  -control-socket string
    	Unix socket gosnctl uses to query and control this instance, empty disables the control socket (default "/run/user/1000/gosn.sock")
  -debounce-interval duration
    	Quiet period for coalescing file events before running the command, 0 is disabled (default 1s)
  -log-level string
    	The minimum log level (debug, info, warn, error) (default "info")
  -notifier-backend string
    	Notification backend: "dbus" or "command" (default "dbus")
  -notifier-enabled
    	Whether desktop notifications are sent or not (default true)
  -notifier-exec string
    	Name or location of a notify-send compatible executable (command backend only) (default "notify-send")
  -notifier-post-command
    	Send a low priority desktop notification after the command has completed
  -postcmd string
    	Shell command (sh -c) run after each command run; a non-zero exit sends a critical notification with its output
  -precmd string
    	Shell command (sh -c) run before each command run; a non-zero exit skips the run
  -timer-interval int
    	Specifies the interval (in minutes) on how often the timer part should trigger, 0 is disabled (default 10)
  -watcher-path string
    	Directory to watch for file changes, empty disables the watcher

Example:
  gosn -timer-interval 0 -watcher-path /home/user/test -- rsync -avz -e ssh /home/user/test user@server:/dir
```

### Notification backends

By default, notifications are sent directly through the freedesktop.org D-Bus
notification service:

```bash
gosn -notifier-backend=dbus ...
```

If you prefer to use a `notify-send`-compatible executable instead, select the
command backend and optionally point it at a different executable:

```bash
gosn -notifier-backend=command -notifier-exec=notify-send ...
```

The command backend is useful if you already depend on a specific
`notify-send`-compatible wrapper or want to keep the previous command-based
behavior.

Typical workflow:

1. choose a directory to watch
2. configure the sync command to run when changes are detected
3. optionally set a timer-based trigger to run periodic syncs even when files have not changed

### Example

```bash
gosn -timer-interval 10 -watcher-path /home/user/test -- rsync -avz -e ssh /home/user/test user@server:/dir
```

This will:

- watch `/home/user/test` (recursively) for file changes and run `rsync` when something changes
- run `rsync` once immediately at startup
- run `rsync` at least every 10 minutes of inactivity; the interval restarts whenever file activity is observed
- send a desktop notification if `rsync` fails

### Timer only (polling without file watching)

Omit `-watcher-path`, or pass an empty string, to disable the watcher and run the command on the interval only:

```bash
gosn -watcher-path "" -timer-interval 30 -- rclone sync /home/user/data remote:bucket
```

At least one of the watcher or the timer must be active, otherwise `gosn` exits with an error. An empty `-watcher-path` disables watching; if a non-empty path is supplied but cannot be accessed or recursively watched at startup, `gosn` exits with an error rather than silently running in timer-only mode.

### Debouncing file events

Filesystem activity rarely arrives as a single event: an editor save or a
`cp` into the watched directory typically produces a burst of create, write,
and rename events. `gosn` coalesces each burst and runs the command once,
after no new event arrived for the quiet period:

```bash
gosn -debounce-interval 2s ...   # wait for 2s of quiet before running
gosn -debounce-interval 0 ...    # disable: run once per file event
```

The default quiet period is 1 second. The coalesced event still describes
the whole burst: when a burst touches more than one file, the log line
reports `files` (how many distinct files were affected) and, with
`-log-level debug`, each affected file is printed on its own line together
with the event type it received. Directory watches are still registered and
removed immediately while a burst is pending, and timer runs are never
delayed by debouncing. If changes keep arriving without a quiet period (a
long copy into the watched tree), the timer still triggers a run as a
safety net.

### Pre and post commands

Two optional shell commands can wrap the main command. Both are executed
with `sh -c`, inherit `gosn`'s environment and working directory, and are
subject to the same serial execution as the main command:

- `-precmd` runs before the main command on every run (startup, timer, file
  activity, `gosnctl trigger`). A non-zero exit skips the run: neither the
  main command nor the postcmd executes. The skip is only written to the
  log — no desktop notification is sent, and `gosnctl status` does not
  record it as a sync (`last sync` keeps the previous real run, while
  `last event` still shows the trigger).
- `-postcmd` runs after the main command whenever the main command ran,
  even when it failed. Its output is still printed to `gosn`'s
  stdout/stderr; when it exits non-zero, `gosn` logs a warning and sends a
  critical notification containing the captured output (truncated to 500
  characters).

A common `-precmd` is gating the sync on an unmetered connection:

```bash
# Skip the run while NetworkManager reports a metered connection
gosn -precmd 'nmcli -t -f METERED general status | grep -q "^no"' \
     -watcher-path ~/projects/source -- rsync -avz ~/projects/source server:src
```

The check matches the `no` prefix rather than the whole value, so
`no (guessed)` — NetworkManager's usual default when nothing has declared the
link metered — passes the gate. `yes` and `yes (guessed)` skip the run, and so
does `unknown`, which is what NetworkManager reports while nothing is
connected.

`rclone bisync` keeps both copies of a conflicting file by renaming them
with a `.conflict<N>` suffix (unless `--conflict-resolve` says otherwise).
A `-postcmd` script that lists such files and exits non-zero turns them
into a desktop notification:

```bash
gosn -watcher-path ~/photos \
     -postcmd '/usr/local/bin/report-bisync-conflicts' \
     -- rclone bisync ~/photos server:photos
```

```sh
#!/bin/sh
# report-bisync-conflicts: list bisync conflict files, exit 1 when any exist.
conflicts=$(find ~/photos -name '*.conflict[0-9]*' -type f 2>/dev/null)
if [ -n "$conflicts" ]; then
    echo "rclone bisync conflicts:"
    echo "$conflicts" | head -20
    exit 1
fi
```

The notification repeats on every run until the conflicts are resolved,
because the `.conflict<N>` files remain in the tree.

### Logging

```bash
gosn -log-level debug ...    # verbose: watched paths and every file event
gosn -log-level warn ...     # warnings and errors only
gosn -log-level error ...    # errors only
```

### Notifications

Desktop notifications are sent over the session D-Bus bus by default
(`-notifier-backend=dbus`). With `-notifier-backend=command`, they go through a
`notify-send`-compatible executable instead (default `notify-send`, available on
most Linux desktops).

- a critical notification is sent when the command fails
- a critical notification containing its output (truncated to 500 characters) is sent when `-postcmd` fails
- a low priority notification is sent after a successful run when `-notifier-post-command` is set (both the main command and `-postcmd`, if any, must succeed)
- `-notifier-enabled=false` disables notifications entirely
- `-notifier-exec` points to a different executable

If the `command` backend's executable cannot be found, `gosn` logs a warning at
startup and continues without sending notifications.

### Controlling gosn with gosnctl

`gosn` listens on a Unix control socket so a second binary, `gosnctl`, can
inspect and control the running instance. Build it next to `gosn`:

```bash
go build -o gosnctl ./cmd/gosnctl
```

By default the socket is `$XDG_RUNTIME_DIR/gosn.sock` — on a systemd Linux
system that is `/run/user/<uid>/gosn.sock`. If `XDG_RUNTIME_DIR` is unset,
`gosn` uses `/run/user/<uid>/gosn.sock` when that directory exists, otherwise
it falls back to a per-user socket in the system temp directory. The socket is
created with permissions `0600` so only the owner can connect. Move it with
`-control-socket` on `gosn` (an empty value disables it) and point `gosnctl` at
non-default paths with `-socket`. Only one instance can own a given socket: if
a second `gosn` starts on the same path it logs a warning and runs without a
control socket, and a stale socket file left behind by a killed instance is
removed automatically on the next start.

Running multiple instances? Give each one its own socket and point `gosnctl`
at the instance you want to talk to:

```bash
gosn -watcher-path ~/photos -control-socket /run/user/1000/gosn-photos.sock -- rsync -avz ~/photos server:photos
gosn -watcher-path ~/docs   -control-socket /run/user/1000/gosn-docs.sock   -- rsync -avz ~/docs   server:docs

gosnctl -socket /run/user/1000/gosn-photos.sock status   # talk to the photos instance
gosnctl -socket /run/user/1000/gosn-docs.sock   pause    # pause only the docs instance
```

Commands:

| Command | Description |
|---------|-------------|
| `gosnctl status` | Show sync state, last sync, last event, next timer run and configuration |
| `gosnctl -json status` | The same status as machine-readable JSON |
| `gosnctl pause [duration]` | Pause syncs until `gosnctl resume`; with a Go duration such as `30m` it auto-resumes after that period |
| `gosnctl resume` | End the pause and queue a catch-up run |
| `gosnctl toggle` | Toggle between paused and running; resuming queues a catch-up run |
| `gosnctl trigger` | Queue a sync run now; rejected while paused |

```bash
gosnctl status
gosnctl -json status | jq .last_sync
gosnctl pause 30m         # e.g. while on a metered connection
gosnctl resume
gosnctl toggle          # toggle pause state (handy for Waybar)
gosnctl trigger
```

Example output:

```
state:         running
run:           idle
last sync:     2026-11-05 19:21:45 (ok, 1.8s, origin watcher)
last event:    2026-11-05 19:21:43 (modified via watcher, /home/user/test/a.txt)
next timer:    2026-11-05 19:31:45 (in 9m58s)
started:       2026-11-05 19:00:00 (uptime 21m45s)
watcher:       /home/user/test
timer:         10m
debounce:      1s
command:       rsync -avz -e ssh /home/user/test user@server:/dir
```

Pause semantics:

- while paused, timer and file events keep being observed and recorded
  (visible as `last event`, and they keep resetting the timer interval), but
  no command runs
- `gosnctl resume` queues a catch-up run immediately, and so does the
  automatic resume of a timed pause — both behave like the run `gosn` performs
  at startup
- `gosnctl toggle` pauses indefinitely when running, and resumes with a
  catch-up run when paused
- `gosnctl trigger` is refused while paused, so an explicit run cannot bypass
  a deliberate pause
- a command already in flight when the pause arrives is not interrupted; its
  result still appears as `last sync`

If `gosnctl` reports it cannot connect (`is gosn running?`), check that `gosn`
is running with the control socket enabled and that `-socket` matches its
`-control-socket` path.

### Waybar status module

Waybar can show the status of a running `gosn` instance using its custom module.
This example requires `gosnctl` and `jq` to be available in Waybar's `PATH`.

Save the following jq filter as `~/.config/waybar/gosn.jq`:

```jq
{
  text: (
    if .state == "paused" then "☁⏸ paused"
    elif .command_running then "☁↻ syncing"
    else "☁ on"
    end
  ),
  class: (
    if .state == "paused" then "paused"
    elif .command_running then "syncing"
    else "running"
    end
  ),
  tooltip: (
    "gosn: " + .state
    + (if .command_running then " (syncing)" else "" end)
    + "\n"
    + (
      if .last_sync then
        "Last sync: "
        + (if .last_sync.ok then "OK" else "FAILED" end)
        + " — "
        + .last_sync.finished_at
        + " (origin: "
        + .last_sync.origin
        + ")"
      else
        "No sync yet"
      end
    )
  )
}
```

Add the module to a Waybar module list (for example, `modules-right`) and define it:

```jsonc
"modules-right": ["custom/gosn", "clock"],

"custom/gosn": {
  "exec": "gosnctl -json status | jq -c -f $HOME/.config/waybar/gosn.jq",
  "return-type": "json",
  "interval": 5,
  "format": "{}",
  "on-click": "gosnctl toggle"
},
```

Left-clicking the module toggles pause state; resuming queues a catch-up run.

Add these rules to `~/.config/waybar/style.css` to give the module a background
matching the standard Waybar clock and colors for each state:

```css
#custom-gosn {
  padding: 0 10px;
  background-color: #64727D;
}

#custom-gosn.running { color: #2ecc71; }
#custom-gosn.syncing { color: #2980b9; }
#custom-gosn.paused  { color: #f1c40f; }
```

The module displays whether `gosn` is on, actively running a sync command, or
paused; its tooltip shows the last sync result. If the instance uses a
non-default control socket, pass it to `gosnctl` with `-socket`, for example:
`gosnctl -socket /path/to/gosn.sock -json status`.

### Graceful shutdown

`gosn` shuts down gracefully when it receives `SIGINT` (Ctrl-C) or `SIGTERM`:

- the file watcher, debouncer, and timer stop immediately; a burst still waiting for its debounce quiet period is dropped
- a command that is currently running is allowed to finish before `gosn` exits,
  and no new command is started
- failure and post-command notifications are suppressed during shutdown
- pressing Ctrl-C a second time force-quits immediately, e.g. if the command hangs

Note: when run interactively, Ctrl-C is delivered by the terminal to the whole
foreground process group, so the command itself may still receive `SIGINT`
directly. `SIGTERM` (e.g. `kill`, systemd) is only handled by `gosn`, which then
waits for the command to complete.

## Behaviour notes

- **Startup run**: the command is executed once immediately at startup, before the first file event or timer tick.
- **Recursive watching**: the whole tree below `-watcher-path` is watched; directories created while running are picked up automatically, removed ones are unwatched.
- **Timer reset**: file activity resets the interval timer, so `-timer-interval` is the maximum idle time between periodic runs rather than a fixed schedule.
- **One command at a time**: commands run serially and further events wait until the running command finishes. A burst of changes is debounced: it triggers a single run once the filesystem has been quiet for `-debounce-interval` (default 1s), so consecutive runs only happen when activity resumes after the quiet period.
- **Suspend**: the timer is based on the wall clock and fires shortly after the system wakes up. File changes made while the system was suspended are not reported by the file watcher, so keep the timer enabled to catch up after waking.

## Notes

- Use a sync command that matches your environment and destination.
- Keep the watched directory scope narrow to avoid unnecessary syncs.
- If your sync tool is expensive or slow, consider batching changes or setting a reasonable interval.
- The tool should cope with laptops being suspended which the basic `inotifywait` cannot cope with.
- Direct D-Bus notifications require `DBUS_SESSION_BUS_ADDRESS` to point at a session bus. Use `-notifier-backend=command` if you prefer a `notify-send`-compatible wrapper.
- Very high event rates can overflow the underlying inotify queue and drop events; the timer acts as a safety net for those cases.

## License

This project is licensed under the MIT License. See the `LICENSE` file for details.
