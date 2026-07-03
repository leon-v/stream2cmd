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

// fifoReader wraps a named pipe with a buffered background line scanner.
type fifoReader struct {
	file    *os.File      // open FIFO file descriptor
	lineCh  chan fifoLine // buffered channel of scanned lines
	scanErr error         // set when the background scanner exits
}

// open ensures path is a FIFO (creating it if needed), blocks until a
// writer connects, and starts a background line scanner.
func (fifoReader) Open(ctx context.Context, path string) (*fifoReader, error) {
	info, err := os.Stat(path)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}

	// If something exists at path but isn't a FIFO, move it aside.
	if err == nil && info.Mode()&os.ModeNamedPipe == 0 {
		if err := os.Rename(path, path+".old"); err != nil {
			return nil, fmt.Errorf("failed to rename %s: %w", path, err)
		}

		err = os.ErrNotExist
	}

	// Create the FIFO with world-readable permissions.
	if os.IsNotExist(err) {
		mask := syscall.Umask(0)
		err = syscall.Mkfifo(path, 0666)
		syscall.Umask(mask)
		if err != nil {
			return nil, err
		}
	}

	// Block in the kernel until a writer opens the other end.
	f, err := os.OpenFile(path, os.O_RDONLY, 0)
	if err != nil {
		return nil, err
	}

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, maxLineLen), maxLineLen)

	fr := &fifoReader{
		file:   f,
		lineCh: make(chan fifoLine, 256),
	}

	// Background goroutine drains the FIFO line by line, capturing the
	// arrival time of each line as it comes off the pipe.
	go func() {
		for scanner.Scan() {
			fr.lineCh <- fifoLine{
				Text: scanner.Text(),
				Time: time.Now(),
			}
		}

		fr.scanErr = scanner.Err()
		close(fr.lineCh)
	}()

	return fr, nil
}

// read returns the next line from the FIFO. It blocks until a line
// arrives, the context is cancelled, or the timeout expires. A zero
// timeout means wait indefinitely. It returns io.EOF when the FIFO
// writer closes permanently.
func (r *fifoReader) read(ctx context.Context, timeout time.Duration) (fifoLine, error) {
	if timeout <= 0 {
		select {
		case <-ctx.Done():
			return fifoLine{}, ctx.Err()
		case l, ok := <-r.lineCh:
			if !ok {
				if r.scanErr != nil {
					return fifoLine{}, r.scanErr
				}

				return fifoLine{}, io.EOF
			}

			return l, nil
		}
	}

	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return fifoLine{}, ctx.Err()
	case l, ok := <-r.lineCh:
		if !ok {
			if r.scanErr != nil {
				return fifoLine{}, r.scanErr
			}

			return fifoLine{}, io.EOF
		}

		return l, nil
	case <-timer.C:
		return fifoLine{}, os.ErrDeadlineExceeded
	}
}

// close closes the underlying FIFO file.
func (r *fifoReader) close() error {
	return r.file.Close()
}
