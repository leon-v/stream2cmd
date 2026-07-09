// This file is responsible for bridging the stream from fifo.go to command.go
// It must have a minimal and abstract  interface so that it can be used with minimal support code.
// Imagine this file is like a class with a constructor and a destructor that uses open/close principals.
// It should have one function to open it, one function to do it's work, and one function to close it.
// You MUST make sure that absolutely no code that is relates to the responsibilities of this file are misplaced outside of this file.
// All functions must be a member of an appropriate struct within each file so they are referenced as `Type.Function()`
package main

import (
	"context"
	"errors"
	"io"
	"os"
	"time"
)

// Bridge connects a FIFO to a subprocess, feeding lines from the pipe
// into the command's stdin and decorating its stdout with a prefix.
type bridge struct {
	daemonContext   context.Context
	pollInterval    time.Duration
	ErrShuttingDown error
}

var Bridge = bridge{
	pollInterval:    50 * time.Millisecond,
	ErrShuttingDown: errors.New("shutting down"),
}

// Open applies the total timeout, opens the FIFO (blocking until a writer
// connects), and parses the command.
func (bridge *bridge) Open(daemonContext context.Context) error {
	if daemonContext.Err() != nil {
		return Bridge.ErrShuttingDown
	}

	timeout := Flags.TimeoutMs.Value().(int)
	if timeout > 0 {
		var cancel func()
		daemonContext, cancel = context.WithTimeout(daemonContext, time.Duration(timeout)*time.Millisecond)
		defer cancel()
	}

	if err := Fifo.Open(daemonContext, Flags.FIFOPath.Value().(string)); err != nil {
		return err
	}

	commandParts, err := Flags.ParseCommand(Flags.Command.Value().(string))
	if err != nil {
		Fifo.close()
		return err
	}

	bridge.daemonContext = daemonContext

	Command.runContext = daemonContext
	Command.commandParts = commandParts

	idleWindow := time.Duration(Flags.IdleMs.Value().(int)) * time.Millisecond
	Command.idleWindow = &idleWindow

	maxLifeWindow := time.Duration(Flags.MaxLifeMs.Value().(int)) * time.Millisecond
	Command.maxLifeWindow = &maxLifeWindow

	return nil
}

// Run enters the read-spawn-feed loop. It blocks until the FIFO writer
// closes permanently or an unrecoverable error occurs.
func (bridge *bridge) Run() error {
	for {

		// Check if daemon has cancelled before attempting read.
		if bridge.daemonContext.Err() != nil {
			Command.End()
			return Bridge.ErrShuttingDown
		}

		// Send event to process command lifecycle
		Command.Tick()

		// Read a line from the FIFO.
		// Will block until a writer is connected + line is available.
		line, err := Fifo.read(bridge.daemonContext, Bridge.pollInterval)

		// Check if daemon has cancelled after read.
		if err != nil {

			// If timeout, we can continue.
			if errors.Is(err, os.ErrDeadlineExceeded) {
				continue
			}

			// If EOF, end the command and return nil to exit the loop.
			// TODO: We actually want to keep the command running for the next
			if errors.Is(err, io.EOF) {
				Command.End()
				return nil
			}

			return err
		}

		if err := Command.Write(line); err != nil {
			return err
		}
	}
}

// Close drains any running command and closes the FIFO.
func (bridge *bridge) Close() {
	Command.End()
	Fifo.close()
}
