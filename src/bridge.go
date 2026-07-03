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
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

const pollInterval = 50 * time.Millisecond

// Bridge connects a FIFO to a subprocess, feeding lines from the pipe
// into the command's stdin and decorating its stdout with a prefix.
type Bridge struct {
	ctx      context.Context
	fr       *fifoReader
	dl       *debugLogger
	cmdParts []string
}

var bridge Bridge

// Open applies the total timeout, opens the FIFO (blocking until a writer
// connects), initialises the debug logger, and parses the command.
func (b *Bridge) Open(ctx context.Context, debug io.Writer) error {
	if timeout := Flags.TimeoutMs.Value().(int); timeout > 0 {
		var cancel func()
		ctx, cancel = context.WithTimeout(ctx, time.Duration(timeout)*time.Millisecond)
		defer cancel()
	}

	fr, err := fifoReader{}.Open(ctx, Flags.FIFOPath.Value().(string))
	if err != nil {
		return err
	}

	cmdParts := strings.Fields(Flags.Command.Value().(string))
	if len(cmdParts) == 0 {
		fr.close()
		return fmt.Errorf("stream2cmd: empty command")
	}

	b.ctx = ctx
	b.fr = fr
	b.dl = debugLogger{}.New(debug)
	b.cmdParts = cmdParts

	return nil
}

// Run enters the read-spawn-feed loop. It blocks until the FIFO writer
// closes permanently or an unrecoverable error occurs.
func (b *Bridge) Run() error {
	for {
		command.Tick()

		line, err := b.fr.read(b.ctx, pollInterval)

		if err != nil {
			if errors.Is(err, os.ErrDeadlineExceeded) {
				continue
			}

			if errors.Is(err, io.EOF) {
				command.End()

				return nil
			}

			return err
		}

		b.dl.data()

		if err := command.Write(line); err != nil {
			return err
		}
	}
}

// Close drains any running command and closes the FIFO.
func (b *Bridge) Close() {
	command.End()

	if b.fr != nil {
		b.fr.close()
		b.fr = nil
	}
}
