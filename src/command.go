// This file is responsible for the lifecycle of the command that will consume the stream.
// It must have a minimal and abstract  interface so that it can be used with minimal support code.
// Imagine this file is like a class with a constructor and a destructor that uses open/close principals.
// It should have one function to open it, one function to do it's work, and one function to close it.
// You MUST make sure that absolutely no code that is relates to the responsibilities of this file are misplaced outside of this file.
// All functions must be a member of an appropriate struct within each file so they are referenced as `Type.Function()`
package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
)

// ── Command ────────────────────────────────────────────────────────────

// Command manages the lifecycle of a single subprocess spawned per
// burst: start, feed lines to stdin, and end when the idle window
// expires or the FIFO writer disconnects.
type command struct {
	execCommand    *exec.Cmd
	stdin          io.WriteCloser
	startedAt      time.Time
	sequenceNumber int // incremented each time a command starts
	idleWindow     *time.Duration
	maxLifeWindow  *time.Duration
	// dl        *debugLogger

	commandParts []string
}

var Command command

// Alive reports whether a command is currently running.
func (command *command) Alive() bool {
	return command.execCommand != nil
}

// Tick signals a poll-interval tick. If the command is alive and its
// idle window has expired, the command ends itself. Returns true if
// the command was ended by this tick.
func (command *command) Tick() bool {
	if command.Alive() {
		elapsed := time.Since(command.startedAt)

		if *command.maxLifeWindow > 0 && elapsed > *command.maxLifeWindow {
			Log.Out(Levels.Debug, "max life (%s) exceeded — ending command %d", *command.maxLifeWindow, command.sequenceNumber)
			command.Close()

			return true
		}

		if elapsed > *command.idleWindow {
			Log.Out(Levels.Debug, "idle timeout (%s) — ending command %d", *command.idleWindow, command.sequenceNumber)
			command.Close()

			return true
		}
	}

	return false
}

// Write feeds a line to the command's stdin. If no command is alive,
// it starts one first using the stored context, logger, and parts.
func (command *command) Write(line fifoLine) error {
	if !command.Alive() {
		err := command.start(command.commandParts, line.Time)
		if err != nil {
			return err
		}
	}

	prefix := Flags.Prefix.Value().(string)
	if prefix != "" {
		line.Text = prefix + line.Text
	}

	if Flags.TimePrefix.Value().(bool) {
		line.Text = fmt.Sprintf("%d %s", line.Time.UnixMicro(), line.Text)
	}

	_, _ = io.WriteString(command.stdin, line.Text+"\n")

	Log.Out(Levels.Debug, "--> %s", line.Text)

	return nil
}

// start is the internal spawn — uses Daemon.Context so the subprocess is
// killed when the daemon shuts down.
func (command *command) start(commandParts []string, lineTime time.Time) error {
	command.execCommand = exec.CommandContext(Daemon.Context, commandParts[0], commandParts[1:]...)

	stdin, err := command.execCommand.StdinPipe()
	if err != nil {
		return fmt.Errorf("stream2cmd: cannot create stdin pipe for %s: %w", strings.Join(commandParts, " "), err)
	}
	command.stdin = stdin

	command.sequenceNumber++

	command.execCommand.Stdout = os.Stdout
	command.execCommand.Stderr = os.Stderr

	err = command.execCommand.Start()
	if err != nil {
		command.stdin.Close()

		return fmt.Errorf("stream2cmd: cannot start command %s: %w", strings.Join(commandParts, " "), err)
	}

	command.startedAt = time.Now()
	Log.Out(Levels.Debug, "start of command %d", command.sequenceNumber)

	return nil
}

// Close closes stdin, waits for the subprocess to exit, and logs the
// end via the debug logger.
func (command *command) Close() {
	Log.Out(Levels.Debug, "end of command %d", command.sequenceNumber)

	if command.stdin != nil {
		command.stdin.Close()
	}
	if command.execCommand != nil {
		_ = command.execCommand.Wait()
	}

	command.execCommand = nil
	command.stdin = nil
}
