// This file is responsible for debug instrumentation: event logging.
// It must have a minimal and abstract  interface so that it can be used with minimal support code.
// Imagine this file is like a class with a constructor and a destructor that uses open/close principals.
// It should have one function to open it, one function to do it's work, and one function to close it.
// You MUST make sure that absolutely no code that is relates to the responsibilities of this file are misplaced outside of this file.
// All functions must be a member of an appropriate struct within each file so they are referenced as `Type.Function()`
package main

import (
	"fmt"
	"io"
)

// debugLogger holds the debug output writer and monotonically increasing
// event counters scoped to a single Run call.
type debugLogger struct {
	w         io.Writer
	cmdIndex  int
	idleCount int
	dataCount int
}

func (debugLogger) New(w io.Writer) *debugLogger {
	if w == nil {
		return nil
	}

	return &debugLogger{w: w}
}

func (d *debugLogger) cmdStart(command string) {
	if d == nil {
		return
	}

	d.cmdIndex++
	fmt.Fprintf(d.w, "[stream2cmd] Command %d started\n", d.cmdIndex)
}

func (d *debugLogger) cmdEnd() {
	if d == nil {
		return
	}

	fmt.Fprintf(d.w, "[stream2cmd] Command %d ended\n", d.cmdIndex)
}

func (d *debugLogger) idle() {
	if d == nil {
		return
	}

	d.idleCount++
	fmt.Fprintf(d.w, "[stream2cmd] Idle timeout %d — closing pipe\n", d.idleCount)
}

func (d *debugLogger) data() {
	if d == nil {
		return
	}

	d.dataCount++
	fmt.Fprintf(d.w, "[stream2cmd] Line %d received\n", d.dataCount)
}
