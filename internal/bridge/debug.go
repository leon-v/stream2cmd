package bridge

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

func newDebugLogger(w io.Writer) *debugLogger {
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
