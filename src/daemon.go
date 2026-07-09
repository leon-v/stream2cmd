// This file is responsible for process lifecycle: PID files, instance listing,
// /proc introspection, and flag dispatch.
// All functions must be a member of an appropriate struct within each file so they are referenced as `Type.Function()`
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Daemon manages the process lifecycle: PID files, instance listing,
// and /proc introspection.
type daemon struct {
	Context         context.Context
	cancel          context.CancelFunc
	pidFilePath     string // set by Daemonise, cleaned up at process exit
	ErrDaemonised   error
	ErrShuttingDown error
}

var Daemon = daemon{
	ErrDaemonised:   fmt.Errorf("daemon started"),
	ErrShuttingDown: fmt.Errorf("shutting down"),
}

// Shutdown returns ErrShuttingDown if the daemon context has been cancelled
// (e.g. by SIGINT/SIGTERM). Callers should use this to begin clean shutdown.
func (daemon *daemon) Shutdown() error {
	if daemon.Context != nil && daemon.Context.Err() != nil {
		return daemon.ErrShuttingDown
	}

	return nil
}

// Cancel cancels the daemon context, triggering a clean shutdown.
func (daemon *daemon) Cancel() {
	if daemon.cancel != nil {
		daemon.cancel()
	}
}

// PidPath returns a predictable PID file path derived from Flags.FIFOPath.
func (daemon) PidPath() string {
	hash := sha256.Sum256([]byte(Flags.FIFOPath.Value().(string)))
	return fmt.Sprintf("/tmp/stream2cmd-%s.pid", hex.EncodeToString(hash[:8]))
}

// pidFileValue extracts a named flag value from the JSON metadata embedded in a
// PID file. Returns nil if the file is too short, unparseable, or the key is missing.
func (daemon) pidFileValue(contents []byte, key string) *string {
	lines := strings.SplitN(string(contents), "\n", 3)
	if len(lines) >= 3 {
		var values map[string]any

		err := json.Unmarshal([]byte(lines[1]), &values)
		if err == nil {
			v, ok := values[key].(string)
			if ok {
				return &v
			}
		}
	}

	return nil
}

// ListInstances prints all running stream2cmd daemons by scanning PID files.
func (daemon) ListInstances() {
	pidFiles, err := filepath.Glob("/tmp/stream2cmd-*.pid")
	if err != nil {
		Log.Out(Levels.Error, "failed to list PID files: %v", err)
		os.Exit(1)
	}

	if len(pidFiles) == 0 {
		fmt.Println("No running stream2cmd instances")
		return
	}

	fmt.Printf("%-8s %-32s %s\n", "PID", "FIFO", "COMMAND")

	for _, pidFile := range pidFiles {
		fileContents, err := os.ReadFile(pidFile)
		if err != nil {
			continue
		}

		processID, err := strconv.Atoi(strings.TrimSpace(string(fileContents)))
		if err != nil {
			continue
		}

		// Check if the process is still alive.
		process, err := os.FindProcess(processID)
		if err != nil || process.Signal(syscall.Signal(0)) != nil {
			os.Remove(pidFile)

			continue
		}

		placeholder := "?"
		fifoPath := Daemon.pidFileValue(fileContents, "fifo")
		if fifoPath == nil {
			fifoPath = &placeholder
		}

		command := Daemon.pidFileValue(fileContents, "cmd")
		if command == nil {
			command = &placeholder
		}

		fmt.Printf("%-8d %-32s %s\n", processID, *fifoPath, *command)
	}
}

// Dispatch handles early-exit flags (--version, --ls, --end).
// Returns handled=true and an error (nil on success).
func (daemon) Dispatch() (handled bool, err error) {

	if Flags.Version.Value().(bool) {
		fmt.Println(version)

		return true, nil
	}

	if Flags.LS.Value().(bool) || Flags.List.Value().(bool) {
		Daemon.ListInstances()

		return true, nil
	}

	if Flags.End.Value().(bool) {
		pidFilePath := Daemon.PidPath()
		pidFileContents, err := os.ReadFile(pidFilePath)
		if err != nil {
			return true, fmt.Errorf("no running instance found for %s", Flags.FIFOPath.Value().(string))
		}
		processID, err := strconv.Atoi(strings.SplitN(string(pidFileContents), "\n", 2)[0])
		if err != nil {
			return true, fmt.Errorf("invalid PID file: %s", err)
		}
		process, err := os.FindProcess(processID)
		if err != nil {
			return true, fmt.Errorf("process not found: %d", processID)
		}
		err = process.Signal(syscall.SIGTERM)
		if err != nil {
			return true, fmt.Errorf("signal failed: %s", err)
		}
		os.Remove(pidFilePath)
		Log.Out(Levels.Notice, "sent SIGTERM to %d", processID)

		return true, nil
	}

	return false, nil
}

func (daemon *daemon) Daemonise() error {
	if Flags.Daemon.Value().(bool) && os.Getenv("STREAM2CMD_DAEMON") != "1" {
		daemonCommand := exec.Command(os.Args[0], os.Args[1:]...)
		daemonCommand.Env = append(os.Environ(), "STREAM2CMD_DAEMON=1")
		daemonCommand.Stdin = nil
		daemonCommand.Stdout = os.Stdout
		daemonCommand.Stderr = os.Stderr
		daemonCommand.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		err := daemonCommand.Start()
		if err != nil {
			return fmt.Errorf("daemonise failed: %w", err)
		}
		Log.Out(Levels.Notice, "daemon started (PID %d)", daemonCommand.Process.Pid)

		return daemon.ErrDaemonised
	}

	daemon.pidFilePath = Daemon.PidPath()

	values := make(map[string]any, len(Flags.Array()))

	for _, flag := range Flags.Array() {
		values[flag.CLI] = flag.Value()
	}

	jsonData, _ := json.Marshal(values)

	contents := fmt.Sprintf("%d\n%s\n", os.Getpid(), jsonData)

	err := os.WriteFile(daemon.pidFilePath, []byte(contents), 0644)
	if err != nil {
		return fmt.Errorf("failed to write PID file: %w", err)
	}

	daemon.Context, daemon.cancel = context.WithCancel(context.Background())

	signalChannel := make(chan os.Signal, 1)
	signal.Notify(signalChannel, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		<-signalChannel
		daemon.cancel()
	}()

	timeoutMs := Flags.TimeoutMs.Value().(int)
	if timeoutMs > 0 {
		time.AfterFunc(time.Duration(timeoutMs)*time.Millisecond, daemon.Cancel)
	}

	context.AfterFunc(daemon.Context, func() {
		Log.Out(Levels.Debug, "removing pid file %s", daemon.pidFilePath)

		os.Remove(daemon.pidFilePath)
	})

	return nil
}
