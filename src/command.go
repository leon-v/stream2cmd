// This file is responsible for the lifecycle of the command that will consume the stream.
// It must have a minimal and abstract  interface so that it can be used with minimal support code.
// Imagine this file is like a class with a constructor and a destructor that uses open/close principals.
// It should have one function to open it, one function to do it's work, and one function to close it.
// You MUST make sure that absolutely no code that is relates to the responsibilities of this file are misplaced outside of this file.
// All functions must be a member of an appropriate struct within each file so they are referenced as `Type.Function()`
package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
)

const cmdWindow = time.Second

// linePrefixer wraps an io.Writer and prefixes each line written to it.
type linePrefixer struct {
	writer io.Writer
	prefix string
	buf    []byte
}

func (w *linePrefixer) Write(p []byte) (int, error) {
	w.buf = append(w.buf, p...)

	for {
		i := bytes.IndexByte(w.buf, '\n')
		if i < 0 {
			break
		}

		line := w.buf[:i+1]
		w.buf = w.buf[i+1:]

		_, err := fmt.Fprintf(w.writer, "%s%s", w.prefix, line)
		if err != nil {
			return 0, err
		}
	}

	return len(p), nil
}

func (w *linePrefixer) Close() error {
	if len(w.buf) > 0 {
		_, err := fmt.Fprintf(w.writer, "%s%s\n", w.prefix, w.buf)
		w.buf = nil

		return err
	}

	return nil
}

// ── Command ────────────────────────────────────────────────────────────

// Command manages the lifecycle of a single subprocess spawned per
// burst: start, feed lines to stdin, and end when the idle window
// expires or the FIFO writer disconnects.
type Command struct {
	cmd       *exec.Cmd
	stdin     io.WriteCloser
	startedAt time.Time
	dl        *debugLogger

	ctx      context.Context
	cmdParts []string
}

var command Command

// Start spawns the subprocess, wires up stdin and stdout prefixing,
// logs the start via the debug logger, and records the start time.
func (c *Command) Start(ctx context.Context, dl *debugLogger, cmdParts []string, lineTime time.Time) error {
	c.ctx = ctx
	c.dl = dl
	c.cmdParts = cmdParts

	return c.start(ctx, dl, cmdParts, lineTime)
}

// Alive reports whether a command is currently running.
func (c *Command) Alive() bool {
	return c.cmd != nil
}

// Tick signals a poll-interval tick. If the command is alive and its
// idle window has expired, the command ends itself. Returns true if
// the command was ended by this tick.
func (c *Command) Tick() bool {
	if c.Alive() && time.Since(c.startedAt) > cmdWindow {
		c.End()

		return true
	}

	return false
}

// Write feeds a line to the command's stdin. If no command is alive,
// it starts one first using the stored context, logger, and parts.
func (c *Command) Write(line fifoLine) error {
	if !c.Alive() {
		if err := c.start(c.ctx, c.dl, c.cmdParts, line.Time); err != nil {
			return err
		}
	}

	_, _ = io.WriteString(c.stdin, line.Text+"\n")

	return nil
}

// start is the internal spawn without storing config (caller has
// already set ctx, dl, cmdParts on the struct).
func (c *Command) start(ctx context.Context, dl *debugLogger, cmdParts []string, lineTime time.Time) error {
	c.cmd = exec.CommandContext(ctx, cmdParts[0], cmdParts[1:]...)

	stdin, err := c.cmd.StdinPipe()
	if err != nil {
		return err
	}
	c.stdin = stdin

	prefix := Flags.Prefix.Value().(string)
	if Flags.TimePrefix.Value().(bool) {
		prefix = fmt.Sprintf("%d ", lineTime.UnixMicro())
	}

	c.cmd.Stdout = &linePrefixer{writer: os.Stdout, prefix: prefix}
	c.cmd.Stderr = os.Stderr

	if err := c.cmd.Start(); err != nil {
		c.stdin.Close()

		return err
	}

	c.startedAt = time.Now()
	c.dl.cmdStart(strings.Join(cmdParts, " "))

	return nil
}

// End closes stdin, waits for the subprocess to exit, and logs the
// end via the debug logger.
func (c *Command) End() {
	if c.dl != nil {
		c.dl.cmdEnd()
	}

	if c.stdin != nil {
		c.stdin.Close()
	}
	if c.cmd != nil {
		_ = c.cmd.Wait()
	}

	c.cmd = nil
	c.stdin = nil
}
