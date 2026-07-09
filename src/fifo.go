// This file is responsible for FIFO I/O and lifecycle.
// It must have a minimal and abstract  interface so that it can be used with minimal support code.
// Imagine this file is like a class with a constructor and a destructor that uses open/close principals.
// It should have one function to open it, one function to do it's work, and one function to close it.
// You MUST make sure that absolutely no code that is relates to the responsibilities of this file are misplaced outside of this file.
// All functions must be a member of an appropriate struct within each file so they are referenced as `Type.Function()`
package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"syscall"
	"time"
)

// maxLineLen is the maximum line length the scanner will buffer (256 KiB).
const maxLineLen = 256 * 1024

// fifoLine is a single line read from the FIFO with its arrival timestamp.
type fifoLine struct {
	Text string
	Time time.Time
}

// fifo wraps a named pipe with a buffered background line scanner.
type fifo struct {
	file     *os.File
	lineCh   chan fifoLine
	scanErr  error
	Sequence int
}

// Fifo is the public FIFO instance.
var Fifo fifo

// Open ensures path is a FIFO (creating it if needed), blocks until a
// writer connects, and starts a background line scanner.
func (f *fifo) Open(runContext context.Context, path string) error {
	fileInfo, err := os.Stat(path)
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("stream2cmd: cannot stat FIFO %s: %w", path, err)
	}

	// If something exists at path but isn't a FIFO, move it aside.
	if err == nil && fileInfo.Mode()&os.ModeNamedPipe == 0 {
		if err := os.Rename(path, path+".old"); err != nil {
			return fmt.Errorf("failed to rename %s: %w", path, err)
		}

		err = os.ErrNotExist
	}

	// Close any previous open.
	if f.file != nil {
		f.file.Close()
	}

	// Create the FIFO with world-readable permissions.
	if os.IsNotExist(err) {
		umask := syscall.Umask(0)
		err = syscall.Mkfifo(path, 0666)
		syscall.Umask(umask)
		if err != nil {
			return fmt.Errorf("stream2cmd: cannot create FIFO %s: %w", path, err)
		}
	}

	// Block in the kernel until a writer connects, but use a goroutine so
	// context cancellation (SIGTERM) can interrupt the wait.
	type openResult struct {
		file *os.File
		err  error
	}

	var fifoFile *os.File

	openCh := make(chan openResult, 1)

	go func() {
		f, err := os.OpenFile(path, os.O_RDONLY, 0)
		openCh <- openResult{f, err}
	}()

	select {
	case <-runContext.Done():
		return runContext.Err()
	case result := <-openCh:
		if result.err != nil {
			return fmt.Errorf("stream2cmd: cannot open FIFO %s: %w", path, result.err)
		}

		fifoFile = result.file
	}

	f.file = fifoFile
	f.lineCh = make(chan fifoLine, 256)
	f.Sequence++
	f.scanErr = nil

	scanner := bufio.NewScanner(f.file)
	scanner.Buffer(make([]byte, maxLineLen), maxLineLen)

	Log.Out(Levels.Debug, "opened FIFO %s (reader, seq=%d)", path, f.Sequence)

	// Background goroutine drains the FIFO line by line, capturing the
	// arrival time of each line as it comes off the pipe.
	go func() {
		for scanner.Scan() {
			f.lineCh <- fifoLine{
				Text: scanner.Text(),
				Time: time.Now(),
			}
		}

		f.scanErr = scanner.Err()
		close(f.lineCh)
	}()

	return nil
}

// read returns the next line from the FIFO. It blocks until a line
// arrives, the context is cancelled, or the timeout expires. A zero
// timeout means wait indefinitely. It returns io.EOF when the FIFO
// writer closes permanently.
func (reader *fifo) read(runContext context.Context, timeout time.Duration) (fifoLine, error) {
	if timeout <= 0 {
		select {
		case <-runContext.Done():
			return fifoLine{}, runContext.Err()
		case line, ok := <-reader.lineCh:
			if !ok {
				if reader.scanErr != nil {
					return fifoLine{}, fmt.Errorf("stream2cmd: FIFO read error: %w", reader.scanErr)
				}

				return fifoLine{}, io.EOF
			}

			Log.Out(Levels.Debug, "<-- %s", line.Text)

			return line, nil
		}
	}

	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case <-runContext.Done():
		return fifoLine{}, runContext.Err()
	case line, ok := <-reader.lineCh:
		if !ok {
			if reader.scanErr != nil {
				return fifoLine{}, fmt.Errorf("stream2cmd: FIFO read error: %w", reader.scanErr)
			}

			return fifoLine{}, io.EOF
		}

		Log.Out(Levels.Debug, "<-- %s", line.Text)

		return line, nil
	case <-timer.C:
		return fifoLine{}, os.ErrDeadlineExceeded
	}
}

// close closes the underlying FIFO file.
func (f *fifo) close() error {
	if f.file == nil {
		return nil
	}

	return f.file.Close()
}
