// This file is responsible for all configuration flags. All data relates to each flag must live in here. Other files can reference this instance to get configuration values. Other files must not copy these values and use copies.
// It must have a minimal and abstract  interface so that it can be used with minimal support code.
// Imagine this file is like a class with a constructor and a destructor that uses open/close principals.
// It should have one function to open it, one function to do it's work, and one function to close it.
// You MUST make sure that absolutely no code that is relates to the responsibilities of this file are misplaced outside of this file.
// All functions must be a member of an appropriate struct within each file so they are referenced as `Type.Function()`
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os/exec"
	"strings"
)

// ── flag definition ───────────────────────────────────────────────────-
//
// Flag holds a single CLI flag's definition, its parsed value, and whether
// it can be overridden by --get-stream2cmd-config.

type Flag struct {
	CLI     string
	Remote  bool
	Desc    string
	Default any
	ptr     any // *string, *int, or *bool — set by Register, written by flag.Parse()
}

// Value dereferences ptr and returns the current parsed value.
func (f *Flag) Value() any {
	switch p := f.ptr.(type) {
	case *string:
		return *p
	case *int:
		return *p
	case *bool:
		return *p
	}
	return nil
}

// SetJSON unmarshals raw JSON into the flag's underlying pointer.
func (f *Flag) SetJSON(raw json.RawMessage) error {
	switch p := f.ptr.(type) {
	case *string:
		return json.Unmarshal(raw, p)
	case *int:
		return json.Unmarshal(raw, p)
	case *bool:
		return json.Unmarshal(raw, p)
	}
	return nil
}

// ── Flags ──────────────────────────────────────────────────────────────

// Flags holds every stream2cmd flag.  This var block is the ONLY place any
// flag is declared.
type flagsStruct struct {
	FIFOPath   Flag
	Command    Flag
	Prefix     Flag
	IdleMs     Flag
	TimeoutMs  Flag
	TimePrefix Flag
	D          Flag
	Daemon     Flag
	Debug      Flag
	LS         Flag
	List       Flag
	End        Flag
	V          Flag
	Version    Flag
}

var Flags = flagsStruct{
	FIFOPath:   Flag{CLI: "fifo", Default: "", Desc: "Path to the FIFO (named pipe) to read from"},
	Command:    Flag{CLI: "cmd", Default: "", Desc: "Command to execute when data arrives (stdin is piped)"},
	Prefix:     Flag{CLI: "prefix", Default: "", Desc: "Prefix each line of the command's stdout with this string", Remote: true},
	IdleMs:     Flag{CLI: "idle", Default: 1, Desc: "Idle timeout in milliseconds before closing stdin", Remote: true},
	TimeoutMs:  Flag{CLI: "timeout", Default: 0, Desc: "Total timeout in milliseconds before the process exits", Remote: true},
	TimePrefix: Flag{CLI: "time-prefix", Default: false, Desc: "Prefix each line with the burst start Unix microsecond timestamp", Remote: true},
	D:          Flag{CLI: "d", Default: false, Desc: "Run as a daemon (background process)"},
	Daemon:     Flag{CLI: "daemon", Default: false, Desc: "Run as a daemon (background process)"},
	Debug:      Flag{CLI: "debug", Default: false, Desc: "Enable debug logging to stdout"},
	LS:         Flag{CLI: "ls", Default: false, Desc: "List all running stream2cmd instances"},
	List:       Flag{CLI: "list", Default: false, Desc: "List all running stream2cmd instances"},
	End:        Flag{CLI: "end", Default: false, Desc: "Stop a running stream2cmd instance watching the given FIFO"},
	V:          Flag{CLI: "v", Default: false, Desc: "Print version and exit"},
	Version:    Flag{CLI: "version", Default: false, Desc: "Print version and exit"},
}

// Array returns every flag so callers can iterate without reflection.
func (s *flagsStruct) Array() []*Flag {
	return []*Flag{
		&s.FIFOPath, &s.Command, &s.Prefix, &s.IdleMs, &s.TimeoutMs,
		&s.TimePrefix, &s.D, &s.Daemon, &s.Debug,
		&s.LS, &s.List, &s.End, &s.V, &s.Version,
	}
}

// Register binds every flag to the given FlagSet.
func (s *flagsStruct) Register(fs *flag.FlagSet) {
	for _, f := range s.Array() {
		switch def := f.Default.(type) {
		case string:
			p := new(string)
			*p = def
			f.ptr = p
			fs.StringVar(p, f.CLI, def, f.Desc)
		case int:
			p := new(int)
			*p = def
			f.ptr = p
			fs.IntVar(p, f.CLI, def, f.Desc)
		case bool:
			p := new(bool)
			*p = def
			f.ptr = p
			fs.BoolVar(p, f.CLI, def, f.Desc)
		}
	}
}

// ── remote config ──────────────────────────────────────────────────────

// Init parses cmd to extract the binary name, runs
// bin --get-stream2cmd-config, and applies returned values for any
// remote-controllable flag the user did not explicitly set.
func (s *flagsStruct) Init(cmd string, fs *flag.FlagSet) error {
	parts, err := s.ParseCommand(cmd)
	if err != nil {
		return err
	}
	bin := parts[0]

	// TODO: Check that the `--get-stream2cmd-config` exists using `--help` before attempting.

	out, err := exec.Command(bin, "--get-stream2cmd-config").Output()
	if err != nil {
		return nil
	}

	var raw map[string]json.RawMessage
	if err := json.Unmarshal(out, &raw); err != nil {
		return nil
	}

	explicit := make(map[string]bool)
	fs.Visit(func(fl *flag.Flag) {
		explicit[fl.Name] = true
	})

	for _, f := range s.Array() {
		if !f.Remote || explicit[f.CLI] {
			continue
		}
		if val, ok := raw[f.CLI]; ok {
			f.SetJSON(val)
		}
	}

	return nil
}

// Usage returns the usage string.
func (s *flagsStruct) Usage() string {
	return fmt.Sprintf(strings.Join([]string{
		"Usage: stream2cmd --fifo <path> --cmd <command> [--idle <ms>] [--timeout <ms>] [--prefix <str>] [--time-prefix] [--debug] [-d|--daemon]",
		"       stream2cmd --fifo <path> --end",
		"       stream2cmd --ls|--list",
		"       stream2cmd -v|--version",
	}, "\n") + "\n")
}

// ParseCommand splits a command string into parts, handling basic
// whitespace splitting. Returns an error if the command is empty.
func (s *flagsStruct) ParseCommand(cmd string) ([]string, error) {
	parts := strings.Fields(cmd)
	if len(parts) == 0 {
		return nil, fmt.Errorf("stream2cmd: empty command")
	}

	return parts, nil
}
