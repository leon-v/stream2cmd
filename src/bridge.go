// This file is responsible for bridging the stream from fifo.go to command.go
// It must have a minimal and abstract  interface so that it can be used with minimal support code.
// Imagine this file is like a class with a constructor and a destructor that uses open/close principals.
// It should have one function to open it, one function to do it's work, and one function to close it.
// You MUST make sure that absolutely no code that is relates to the responsibilities of this file are misplaced outside of this file.
// All functions must be a member of an appropriate struct within each file so they are referenced as `Type.Function()`
package main

import (
	"errors"
	"os"
	"time"
)

// Bridge connects a FIFO to a subprocess, feeding lines from the pipe
// into the command's stdin and decorating its stdout with a prefix.
type bridge struct{}

var Bridge bridge

// Open applies the total timeout, opens the FIFO (blocking until a writer
// connects), and parses the command.
func (bridge *bridge) Open() error {
	err := Daemon.Shutdown()
	if err != nil {
		return err
	}

	err = Fifo.Open(Daemon.Context, Flags.FIFOPath.Value().(string))
	if err != nil {
		if Daemon.Shutdown() != nil {
			return Daemon.ErrShuttingDown
		}

		return err
	}

	commandParts, err := Flags.ParseCommand(Flags.Command.Value().(string))
	if err != nil {
		Fifo.Close()
		return err
	}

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
		err := Daemon.Shutdown()
		if err != nil {
			Command.Close()
			return err
		}

		// Send event to process command lifecycle
		Command.Tick()

		// Read a line from the FIFO.
		// Will block until a writer is connected + line is available.
		line, err := Fifo.read(Daemon.Context)

		// Check if daemon has cancelled after read.
		if err != nil {

			// If timeout, we can continue.
			if errors.Is(err, os.ErrDeadlineExceeded) {
				continue
			}

			return err
		}

		err = Command.Write(line)
		if err != nil {
			return err
		}
	}
}

// Close drains any running command and closes the FIFO.
func (bridge *bridge) Close() {
	Command.Close()
	Fifo.Close()
}
