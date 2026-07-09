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
	"errors"
	"fmt"
	"io"
	"os"
	"syscall"
	"time"
)

// maxLineLength is the maximum line length the scanner will buffer (256 KiB).
const maxLineLength = 256 * 1024

// fifoLine is a single line read from the FIFO with its arrival timestamp.
type fifoLine struct {
	Text string
	Time time.Time
}

// fifo wraps a named pipe with a buffered background line scanner.
type fifo struct {
	file        *os.File
	lineChannel chan fifoLine
	scanError   error
	Sequence    int
	path        string
	readTimeout time.Duration
}

// Fifo is the public FIFO instance.
var Fifo = fifo{
	readTimeout: 50 * time.Millisecond,
}

// Open ensures path is a FIFO (creating it if needed), blocks until a
// writer connects, and starts a background line scanner.
func (fifo *fifo) Open(runContext context.Context, path string) error {
	fileInfo, err := os.Stat(path)
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("stream2cmd: cannot stat FIFO %s: %w", path, err)
	}

	// If something exists at path but isn't a FIFO, move it aside.
	if err == nil && fileInfo.Mode()&os.ModeNamedPipe == 0 {
		err = os.Rename(path, path+".old")
		if err != nil {
			return fmt.Errorf("failed to rename %s: %w", path, err)
		}

		err = os.ErrNotExist
	}

	// Close any previous open.
	if fifo.file != nil {
		fifo.file.Close()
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

	openChannel := make(chan openResult, 1)

	go func() {
		openedFile, err := os.OpenFile(path, os.O_RDONLY, 0)
		openChannel <- openResult{openedFile, err}
	}()

	select {
	case <-runContext.Done():
		return runContext.Err()
	case result := <-openChannel:
		if result.err != nil {
			return fmt.Errorf("stream2cmd: cannot open FIFO %s: %w", path, result.err)
		}

		fifoFile = result.file
	}

	fifo.file = fifoFile
	fifo.lineChannel = make(chan fifoLine, 256)
	fifo.Sequence++
	fifo.path = path
	fifo.scanError = nil

	scanner := bufio.NewScanner(fifo.file)
	scanner.Buffer(make([]byte, maxLineLength), maxLineLength)

	Log.Out(Levels.Debug, "opened FIFO %s (reader, seq=%d)", path, fifo.Sequence)

	// Background goroutine drains the FIFO line by line, capturing the
	// arrival time of each line as it comes off the pipe.
	go func() {
		for scanner.Scan() {
			fifo.lineChannel <- fifoLine{
				Text: scanner.Text(),
				Time: time.Now(),
			}
		}

		fifo.scanError = scanner.Err()
		close(fifo.lineChannel)
	}()

	return nil
}

// read returns the next line from the FIFO. It blocks until a line
// arrives, the context is cancelled, or the readTimeout expires.
// When the writer disconnects (EOF), the FIFO closes and re-opens
// transparently — the caller never sees EOF.
func (reader *fifo) read(runContext context.Context) (fifoLine, error) {
	for {
		line, err := reader.readOnce(runContext)
		if err == nil {
			return line, nil
		}

		// Transparent reconnect on writer disconnect.
		if errors.Is(err, io.EOF) {
			Log.Out(Levels.Debug, "writer disconnected — reopening FIFO %s (seq=%d)", reader.path, reader.Sequence)

			openErr := reader.Open(runContext, reader.path)
			if openErr != nil {
				return fifoLine{}, openErr
			}

			continue
		}

		return fifoLine{}, err
	}
}

// readOnce is the inner select — reads one line or returns timeout / EOF.
func (reader *fifo) readOnce(runContext context.Context) (fifoLine, error) {
	var timerChannel <-chan time.Time

	if reader.readTimeout > 0 {
		timer := time.NewTimer(reader.readTimeout)
		defer timer.Stop()
		timerChannel = timer.C
	}

	select {
	case <-runContext.Done():
		return fifoLine{}, runContext.Err()
	case line, ok := <-reader.lineChannel:
		if !ok {
			if reader.scanError != nil {
				return fifoLine{}, fmt.Errorf("stream2cmd: FIFO read error: %w", reader.scanError)
			}

			return fifoLine{}, io.EOF
		}

		Log.Out(Levels.Debug, "<-- %s", line.Text)

		return line, nil
	case <-timerChannel:
		return fifoLine{}, os.ErrDeadlineExceeded
	}
}

// Close closes the underlying FIFO file.
func (fifo *fifo) Close() error {
	if fifo.file == nil {
		return nil
	}

	return fifo.file.Close()
}
