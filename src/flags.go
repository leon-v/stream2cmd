// This file is responsible for all configuration flags. All data relates to each flag must live in here. Other files can reference this instance to get configuration values. Other files must not copy these values and use copies.
// It must have a minimal and abstract  interface so that it can be used with minimal support code.
// Imagine this file is like a class with a constructor and a destructor that uses open/close principals.
// It should have one function to open it, one function to do it's work, and one function to close it.
// You MUST make sure that absolutely no code that is relates to the responsibilities of this file are misplaced outside of this file.
// All functions must be a member of an appropriate struct within each file so they are referenced as `Type.Function()`
package main

// TODO: 

import (
	"encoding/json"
	"flag"
	"fmt"
	"os/exec"
	"strings"
	"unsafe"
)

// ── Flags ──────────────────────────────────────────────────────────────

// Flags holds every stream2cmd flag.  This var block is the ONLY place any
// flag is declared.
type flags struct {
	FIFOPath   Flag
	Command    Flag
	Prefix     Flag
	IdleMs     Flag
	MaxLifeMs  Flag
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
	flagSet    *flag.FlagSet // cached after Load()
	array      []*Flag       // cached after first Array() call
}

var Flags = flags{
	FIFOPath: Flag{
		CLI:     "fifo",
		Short:   "f",
		Default: "",
		Desc:    "Path to the FIFO (named pipe) to read from",
	},
	Command: Flag{
		CLI:     "cmd",
		Short:   "c",
		Default: "",
		Desc:    "Command to execute when data arrives (stdin is piped)",
	},
	Prefix: Flag{
		CLI:     "prefix",
		Short:   "p",
		Default: "",
		Desc:    "Prefix each line of the command's stdout with this string",
		Remote:  true,
	},
	IdleMs: Flag{
		CLI:     "idle",
		Short:   "i",
		Default: 1,
		Desc:    "Idle timeout in ms before closing the command's stdin",
		Remote:  true,
	},
	MaxLifeMs: Flag{
		CLI:     "max-life",
		Short:   "m",
		Default: 0,
		Desc:    "Max command lifetime in ms before forcing a restart (0 = off)",
	},
	TimeoutMs: Flag{
		CLI:     "timeout",
		Short:   "t",
		Default: 0,
		Desc:    "Total timeout in milliseconds before the process exits",
		Remote:  true,
	},
	TimePrefix: Flag{
		CLI:     "time-prefix",
		Default: false,
		Desc:    "Prefix each line with the burst start Unix microsecond timestamp",
		Remote:  true,
	},
	D: Flag{
		CLI:     "d",
		Default: false,
		Desc:    "Run as a daemon (background process)",
	},
	Daemon: Flag{
		CLI:     "daemon",
		Short:   "d",
		Default: false,
		Desc:    "Run as a daemon (background process)",
	},
	Debug: Flag{
		CLI:     "debug",
		Default: "",
		Desc:    "Log level (emergency, alert, critical, error, warning, notice, info, debug)",
	},
	LS: Flag{
		CLI:     "ls",
		Default: false,
		Desc:    "List all running stream2cmd instances",
	},
	List: Flag{
		CLI:     "list",
		Short:   "l",
		Default: false,
		Desc:    "List all running stream2cmd instances",
	},
	End: Flag{
		CLI:     "end",
		Short:   "e",
		Default: false,
		Desc:    "Stop a running stream2cmd instance watching the given FIFO",
	},
	V: Flag{
		CLI:     "v",
		Default: false,
		Desc:    "Print version and exit",
	},
	Version: Flag{
		CLI:     "version",
		Short:   "v",
		Default: false,
		Desc:    "Print version and exit",
	},
}

// Array returns every flag so callers can iterate without reflection.
// The result is cached after the first call.
func (flagSet *flags) Array() []*Flag {
	if flagSet.array != nil {
		return flagSet.array
	}

	basePointer := unsafe.Pointer(flagSet)
	stepSize := unsafe.Sizeof(Flag{})
	numberOfFlags := int(unsafe.Offsetof(flagSet.flagSet) / stepSize)

	flags := make([]*Flag, numberOfFlags)

	for i := range numberOfFlags {
		flagPointer := (*Flag)(unsafe.Add(basePointer, uintptr(i)*stepSize))
		flags[i] = flagPointer
	}

	flagSet.array = flags

	return flags
}

// Get returns the Flag with the given CLI name, or nil.
func (flagSet *flags) Get(name string) *Flag {
	for _, flag := range flagSet.Array() {
		if flag.CLI == name {
			return flag
		}
	}

	return nil
}

// Register binds every flag to the given FlagSet.
func (flagSet *flags) Register(givenFlagSet *flag.FlagSet) {
	for _, flag := range flagSet.Array() {
		switch defaultValue := flag.Default.(type) {
		case string:
			pointer := new(string)
			*pointer = defaultValue
			flag.ptr = pointer
			givenFlagSet.StringVar(pointer, flag.CLI, defaultValue, flag.Desc)
			if flag.Short != "" {
				givenFlagSet.StringVar(pointer, flag.Short, defaultValue, flag.Desc)
			}
		case int:
			pointer := new(int)
			*pointer = defaultValue
			flag.ptr = pointer
			givenFlagSet.IntVar(pointer, flag.CLI, defaultValue, flag.Desc)
			if flag.Short != "" {
				givenFlagSet.IntVar(pointer, flag.Short, defaultValue, flag.Desc)
			}
		case bool:
			pointer := new(bool)
			*pointer = defaultValue
			flag.ptr = pointer
			givenFlagSet.BoolVar(pointer, flag.CLI, defaultValue, flag.Desc)
			if flag.Short != "" {
				givenFlagSet.BoolVar(pointer, flag.Short, defaultValue, flag.Desc)
			}
		}
	}
}

// ── remote config ──────────────────────────────────────────────────────

// Init registers all flags, parses os.Args, then loads remote config from
// the command binary if it supports --get-stream2cmd-config.
func (flagSet *flags) Init() error {
	flagSet.Register(flag.CommandLine)
	flag.Parse()
	flagSet.flagSet = flag.CommandLine

	return nil
}

// LoadCommand parses the --cmd value, verifies the binary exists, then
// fetches and applies remote config (--get-stream2cmd-config) if supported.
// Must be called after Dispatch so dispatch-only flags (--end, --ls, --version)
// are handled first.
func (flagSet *flags) LoadCommand() error {
	commandParts, err := flagSet.ParseCommand(flagSet.Command.Value().(string))
	if err != nil {
		return err
	}
	binary := commandParts[0]

	Log.Out(Levels.Debug, "command binary %q", binary)

	// Verify the binary exists and is executable before running anything.
	if _, err := exec.LookPath(binary); err != nil {
		Log.Out(Levels.Debug, "binary not found: %v", err)
		return nil
	}

	Log.Out(Levels.Debug, "binary found")

	// Only attempt --get-stream2cmd-config if --help lists it, so we never
	// risk running a command that treats the flag as a filename.
	help, err := exec.Command(binary, "--help").Output()
	if err != nil {
		Log.Out(Levels.Debug, "--help failed: %v", err)
		return nil
	}
	if !strings.Contains(string(help), "get-stream2cmd-config") {
		Log.Out(Levels.Debug, "--get-stream2cmd-config not listed in --help, skipping")
		return nil
	}

	Log.Out(Levels.Debug, "--get-stream2cmd-config supported, fetching config")

	configOutput, err := exec.Command(binary, "--get-stream2cmd-config").Output()
	if err != nil {
		Log.Out(Levels.Debug, "fetch failed: %v", err)
		return nil
	}

	var rawConfig map[string]json.RawMessage
	if err := json.Unmarshal(configOutput, &rawConfig); err != nil {
		Log.Out(Levels.Debug, "config not valid JSON: %v", err)
		return nil
	}

	explicit := make(map[string]bool)
	flagSet.flagSet.Visit(func(flag *flag.Flag) {
		explicit[flag.Name] = true
	})

	for _, flag := range flagSet.Array() {
		if !flag.Remote || explicit[flag.CLI] {
			continue
		}
		if value, ok := rawConfig[flag.CLI]; ok {
			flag.SetJSON(value)
			Log.Out(Levels.Debug, "applied remote config %s", flag.CLI)
		}
	}

	return nil
}

// Usage returns the usage string.
func (flagSet *flags) Usage() string {
	return fmt.Sprintf(strings.Join([]string{
		"Usage: stream2cmd --fifo <path> --cmd <command> [--idle <ms>] [--max-life <ms>] [--timeout <ms>] [--prefix <str>] [--time-prefix] [--debug <level>] [-d|--daemon]",
		"       stream2cmd --fifo <path> --end",
		"       stream2cmd --ls|--list",
		"       stream2cmd -v|--version",
	}, "\n") + "\n")
}

// ParseCommand splits a command string into parts, handling basic
// whitespace splitting. Returns an error if the command is empty.
func (flagSet *flags) ParseCommand(commandString string) ([]string, error) {
	commandParts := strings.Fields(commandString)
	if len(commandParts) == 0 {
		return nil, fmt.Errorf("stream2cmd: empty command")
	}

	return commandParts, nil
}

// ── flag definition ───────────────────────────────────────────────────-
//
// Flag holds a single CLI flag's definition, its parsed value, and whether
// it can be overridden by --get-stream2cmd-config.

type Flag struct {
	CLI     string
	Short   string
	Remote  bool
	Desc    string
	Default any
	ptr     any // *string, *int, or *bool — set by Register, written by flag.Parse()
}

// Value dereferences ptr and returns the current parsed value.
func (flag *Flag) Value() any {
	switch pointer := flag.ptr.(type) {
	case *string:
		return *pointer
	case *int:
		return *pointer
	case *bool:
		return *pointer
	}
	return nil
}

// SetJSON unmarshals raw JSON into the flag's underlying pointer.
func (flag *Flag) SetJSON(rawConfig json.RawMessage) error {
	switch pointer := flag.ptr.(type) {
	case *string:
		return json.Unmarshal(rawConfig, pointer)
	case *int:
		return json.Unmarshal(rawConfig, pointer)
	case *bool:
		return json.Unmarshal(rawConfig, pointer)
	}
	return nil
}
