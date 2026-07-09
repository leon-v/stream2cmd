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
	"os"
	"strings"
	"unsafe"
)

// Log provides level-based debug logging with coloured output
// and per-level stream routing. Predeclare a package-level var so
// callers write Log.Out(…).
type log struct {
	writer io.Writer
	Level  *Level
}

// Log is the package-level logger instance.
var Log = log{writer: os.Stderr}

// Out writes a formatted debug message at the given Level when
// the configured --debug threshold permits it.
func (logger log) Out(level Level, format string, args ...any) {
	threshold := Flags.Debug.Value().(string)

	selectedLevel := Levels.Get(threshold)

	if selectedLevel == nil {
		selectedLevel = &Levels.Notice
	}

	if level.rank < selectedLevel.rank {
		return
	}

	stream := level.Stream
	if stream == nil {
		stream = logger.writer
	}

	fmt.Fprintf(stream, "%s[stream2cmd] ", level.Colour)
	fmt.Fprintf(stream, format, args...)
	fmt.Fprintf(stream, "\033[0m\n")
}

// Level carries the colour and output stream for a syslog-compatible
// severity level. rank is the syslog ordinal (0 = Emergency, 7 = Debug)
// used for threshold comparisons.
type Level struct {
	Name   string
	Colour string
	Stream io.Writer
	rank   int
}

// level holds the named severity constants reachable via Log.Level.*.
type levels struct {
	Emergency Level
	Alert     Level
	Critical  Level
	Error     Level
	Warning   Level
	Notice    Level
	Info      Level
	Debug     Level
}

// levels holds the predefined syslog severity constants.
var Levels = levels{
	Emergency: Level{Name: "emergency", Colour: "\033[31m", Stream: os.Stderr, rank: 0},
	Alert:     Level{Name: "alert", Colour: "\033[31m", Stream: os.Stderr, rank: 1},
	Critical:  Level{Name: "critical", Colour: "\033[31m", Stream: os.Stderr, rank: 2},
	Error:     Level{Name: "error", Colour: "\033[31m", Stream: os.Stderr, rank: 3},
	Warning:   Level{Name: "warning", Colour: "\033[33m", Stream: os.Stderr, rank: 4},
	Notice:    Level{Name: "notice", Colour: "\033[36m", Stream: os.Stderr, rank: 5},
	Info:      Level{Name: "info", Colour: "\033[32m", Stream: os.Stdout, rank: 6},
	Debug:     Level{Name: "debug", Colour: "\033[34m", Stream: os.Stdout, rank: 7},
}

// Get returns the Level for a case-insensitive name, or nil.
func (levels levels) Get(name string) *Level {
	name = strings.ToLower(name)

	basePointer := unsafe.Pointer(&levels)
	stepSize := unsafe.Sizeof(Level{})
	numberOfLevels := int(unsafe.Sizeof(levels) / stepSize)

	for i := range numberOfLevels {
		levelPointer := (*Level)(unsafe.Add(basePointer, uintptr(i)*stepSize))

		if levelPointer.Name == name {
			return levelPointer
		}
	}

	return nil
}
