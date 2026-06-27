# stream2cmd

A daemon that bridges a named pipe (FIFO) to a command.

This can be used for such things as streaming log lines to a collector script.
Useful when you want line-buffered delivery with idle-bounded batching,
without the overhead of a syslog daemon or a persistent TCP connection.

## Install

```sh
go install ./cmd/stream2cmd
```

## Quick start

```sh
# Terminal 1: start the daemon
stream2cmd --fifo /tmp/my.fifo --cmd ./my-collector.sh -d

# Now all lines written to /tmp/my.fifo will be sent to my-collector.sh

# Stop
stream2cmd --fifo /tmp/my.fifo --end
```

## How it works

1. Opens a FIFO and reads lines into a channel.
2. When a line arrives, spawns `--cmd` and pipes it to the command's stdin.
3. Keeps piping until an idle gap is detected.
4. Closes stdin — the command sees EOF and exits.
5. Next line spawns a new command. Repeat.

This has the benefit that the writer can keep the FIFO open indefinitely, and the collector script  will only be invoked when there is work to do.

## Flags

| Flag | Default | Description |
|------|---------|-------------|
| `--fifo` | `""` | Path to the FIFO (required) |
| `--cmd` | `""` | Command to spawn (required) |
| `--idle` | `1` | Idle timeout in ms before closing stdin |
| `--timeout` | `0` | Total timeout in ms before the process exits (0 = no limit) |
| `--prefix` | `""` | String prepended to each stdout line from the command |
| `--debug` | `false` | Emit debug events to stdout |
| `-d` / `--daemon` | `false` | Fork into the background |
| `--end` | `false` | Stop a running daemon for the given `--fifo` |
| `--ls` / `--list` | `false` | List running daemons |

## How the idle split works

- The idle timer resets on every new line. A sustained stream keeps the same command alive.
- When no line arrives within `--idle` ms, stdin closes.
- The command reads EOF and exits. The next line spawns a fresh command.
- - Note to self: Add flag to ignore EOF and keep streaming.

## Daemon management

- **Start:** `stream2cmd --fifo /tmp/x.fifo --cmd ./c.sh -d`
- **List:** `stream2cmd --list`
- **Stop:** `stream2cmd --fifo /tmp/x.fifo --end`
- PID files live in `/tmp/stream2cmd-<sha>.pid`.
- `SIGTERM` / `SIGINT` shuts down gracefully.

The `common.sh` helper sets up a FIFO, a seeded counter file, and an EXIT trap for cleanup. The counter file path is passed as the first argument to the collector so each invocation can track its run number.

## Build

```sh
go build -o stream2cmd ./cmd/stream2cmd/
```

## Testing

Tests are shell scripts in `test/`. Each test has a driver script (e.g. `test-debug.sh`) and a matching collector (e.g. `test-debug.collector.sh`).

```sh
cd test
./test-debug.sh
./test-slow-stream.sh
```