// Package bridge reads log lines from a FIFO, spawns a command per burst,
// and feeds lines to its stdin. When the stream goes idle the command's
// stdin is closed, triggering a clean exit.
package bridge

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

// ensureFIFO creates the FIFO with world-writable permissions if it
// doesn't already exist. If the path exists and is a FIFO this is a no-op.
// If it exists but is not a FIFO, the file is replaced with a FIFO.
func ensureFIFO(path string) error {
	info, err := os.Stat(path)
	if err == nil {
		if info.Mode()&os.ModeNamedPipe != 0 {
			return nil // already a FIFO
		}
		// Path exists but is not a FIFO — remove and recreate.
		if err := os.Remove(path); err != nil {
			return fmt.Errorf("failed to remove %s: %w", path, err)
		}
	} else if !os.IsNotExist(err) {
		return err
	}

	// Temporarily clear umask so the 0666 mode takes full effect.
	mask := syscall.Umask(0)
	defer syscall.Umask(mask)

	return syscall.Mkfifo(path, 0666)
}

// openFIFO opens a FIFO for reading without blocking indefinitely.
// It polls with a context check so cancellation isn't ignored while waiting.
func openFIFO(ctx context.Context, path string) (*os.File, error) {
	for {
		fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NONBLOCK, 0)
		if err == nil {
			syscall.SetNonblock(fd, false)
			return os.NewFile(uintptr(fd), path), nil
		}

		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

const maxLineLen = 256 * 1024

// Config holds the parameters for a single stream-to-command bridge.
type Config struct {
	// Context controls the lifetime of the bridge. Cancel it to stop.
	Context context.Context

	// FIFOPath is the path to the FIFO (named pipe) to read from.
	FIFOPath string

	// Command is the command to execute (first element) and its arguments.
	Command []string

	// IdleTimeout is how long to wait after the last line before closing
	// the command's stdin.
	IdleTimeout time.Duration

	// TotalTimeout is the maximum total time the bridge should run before
	// cancelling. Zero means no timeout.
	TotalTimeout time.Duration

	// Debug is an optional writer for debug logging. When non-nil, the
	// bridge emits timestamped events to it.
	Debug io.Writer

	// StdoutPrefix is an optional prefix prepended to each line of the
	// spawned command's stdout.
	StdoutPrefix string

	// TimePrefix controls whether each line of the spawned command's
	// stdout is prefixed with the Unix microsecond timestamp captured
	// when the first byte of the current burst arrived.
	TimePrefix bool
}

// Run opens the FIFO and enters the read-spawn-feed loop. It blocks until
// the FIFO writer closes permanently, the context is cancelled, or the
// total timeout expires.
func Run(cfg Config) error {
	ctx := cfg.Context

	// Apply total timeout upfront so openFIFO also honours it.
	if cfg.TotalTimeout > 0 {
		var cancel func()
		ctx, cancel = context.WithTimeout(ctx, cfg.TotalTimeout)
		defer cancel()
	}

	if err := ensureFIFO(cfg.FIFOPath); err != nil {
		return err
	}

	fifo, err := openFIFO(ctx, cfg.FIFOPath)
	if err != nil {
		return err
	}
	defer fifo.Close()

	scanner := bufio.NewScanner(fifo)
	scanner.Buffer(make([]byte, maxLineLen), maxLineLen)

	lineCh := make(chan string, 256)
	go func() {
		for scanner.Scan() {
			lineCh <- scanner.Text()
		}
		close(lineCh)
	}()

	dl := newDebugLogger(cfg.Debug)

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case first, ok := <-lineCh:
			if !ok {
				return nil
			}
			dl.data()
			burstTime := time.Now()
			if err := handleBurst(ctx, lineCh, first, burstTime, cfg, dl); err != nil {
				return err
			}
		}
	}
}

func handleBurst(ctx context.Context, lineCh <-chan string, first string, burstTime time.Time, cfg Config, dl *debugLogger) error {
	cmd := exec.CommandContext(ctx, cfg.Command[0], cfg.Command[1:]...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}

	prefix := cfg.StdoutPrefix
	if cfg.TimePrefix {
		prefix = fmt.Sprintf("%d ", burstTime.UnixMicro())
	}
	cmd.Stdout = &linePrefixer{writer: os.Stdout, prefix: prefix}
	cmd.Stderr = os.Stderr

	cmdStr := strings.Join(cfg.Command, " ")
	dl.cmdStart(cmdStr)

	if err := cmd.Start(); err != nil {
		stdin.Close()
		return err
	}

	_, _ = io.WriteString(stdin, first+"\n")
	feedLines(ctx, stdin, lineCh, cfg.IdleTimeout, dl)
	stdin.Close()

	err = cmd.Wait()
	dl.cmdEnd()

	return err
}

// feedLines writes lines from lineCh to dst until idleTimeout elapses
// without a new line arriving, or until the context is cancelled.
func feedLines(ctx context.Context, dst io.Writer, lineCh <-chan string, idleTimeout time.Duration, dl *debugLogger) {
	timer := time.NewTimer(idleTimeout)
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case line, ok := <-lineCh:
			if !ok {
				return
			}
			dl.data()
			_, _ = io.WriteString(dst, line+"\n")
			timer.Reset(idleTimeout)

		case <-timer.C:
			dl.idle()

			return
		}
	}
}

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
	// Flush any remaining partial line.
	if len(w.buf) > 0 {
		_, err := fmt.Fprintf(w.writer, "%s%s\n", w.prefix, w.buf)
		w.buf = nil
		return err
	}

	return nil
}

// ParseCommand splits a command string into parts, handling basic
// whitespace splitting.
func ParseCommand(cmd string) []string {
	return strings.Fields(cmd)
}
