// This file is responsible for process lifecycle: PID files, instance listing,
// /proc introspection, and flag dispatch.
// All functions must be a member of an appropriate struct within each file so they are referenced as `Type.Function()`
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// Daemon manages the process lifecycle: PID files, instance listing,
// and /proc introspection.
type Daemon struct{}

var daemon Daemon

// PidPath returns a predictable PID file path derived from the FIFO path.
func (Daemon) PidPath(fifoPath string) string {
	h := sha256.Sum256([]byte(fifoPath))
	return fmt.Sprintf("/tmp/stream2cmd-%s.pid", hex.EncodeToString(h[:8]))
}

// ListInstances prints all running stream2cmd daemons by scanning PID files.
func (d Daemon) ListInstances() {
	pidFiles, err := filepath.Glob("/tmp/stream2cmd-*.pid")
	if err != nil {
		fmt.Fprintf(os.Stderr, "stream2cmd: failed to list PID files: %v\n", err)
		os.Exit(1)
	}

	if len(pidFiles) == 0 {
		fmt.Println("No running stream2cmd instances")
		return
	}

	fmt.Printf("%-8s %-32s %s\n", "PID", "FIFO", "COMMAND")

	for _, pidFile := range pidFiles {
		data, err := os.ReadFile(pidFile)
		if err != nil {
			continue
		}

		pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
		if err != nil {
			continue
		}

		// Check if the process is still alive.
		proc, err := os.FindProcess(pid)
		if err != nil || proc.Signal(syscall.Signal(0)) != nil {
			os.Remove(pidFile)

			continue
		}

		fifoPath, command := d.ReadProcCmdline(pid)
		fmt.Printf("%-8d %-32s %s\n", pid, fifoPath, command)
	}
}

// ReadProcCmdline extracts --fifo and --cmd values from a process's cmdline.
func (Daemon) ReadProcCmdline(pid int) (fifoPath string, command string) {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
	if err != nil {
		return "?", "?"
	}

	parts := strings.Split(strings.TrimRight(string(data), "\x00"), "\x00")

	for i, part := range parts {
		switch part {
		case "--fifo":
			if i+1 < len(parts) {
				fifoPath = parts[i+1]
			}
		case "--cmd":
			if i+1 < len(parts) {
				command = parts[i+1]
			}
		}
	}

	return
}

// Dispatch handles early-exit flags (--version, --ls, --end).
// Returns true if a flag was handled and the caller should exit.
func (Daemon) Dispatch() bool {
	if Flags.V.Value().(bool) || Flags.Version.Value().(bool) {
		fmt.Println(version)

		return true
	}

	if Flags.LS.Value().(bool) || Flags.List.Value().(bool) {
		daemon.ListInstances()

		return true
	}

	if Flags.End.Value().(bool) {
		pidFile := daemon.PidPath(Flags.FIFOPath.Value().(string))
		data, err := os.ReadFile(pidFile)
		if err != nil {
			fmt.Fprintf(os.Stderr, "stream2cmd: no running instance found for %s\n", Flags.FIFOPath.Value().(string))
			os.Exit(1)
		}
		pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
		if err != nil {
			fmt.Fprintf(os.Stderr, "stream2cmd: invalid PID file: %s\n", err)
			os.Exit(1)
		}
		proc, err := os.FindProcess(pid)
		if err != nil {
			fmt.Fprintf(os.Stderr, "stream2cmd: process not found: %d\n", pid)
			os.Exit(1)
		}
		if err := proc.Signal(syscall.SIGTERM); err != nil {
			fmt.Fprintf(os.Stderr, "stream2cmd: signal failed: %s\n", err)
			os.Exit(1)
		}
		os.Remove(pidFile)
		fmt.Fprintf(os.Stderr, "stream2cmd: sent SIGTERM to %d\n", pid)

		return true
	}

	return false
}

// Daemonise re-executes the process with STREAM2CMD_DAEMON=1 in a new
// session if --daemon/-d was requested and we are not already the child.
func (Daemon) Daemonise() {
	if (Flags.D.Value().(bool) || Flags.Daemon.Value().(bool)) && os.Getenv("STREAM2CMD_DAEMON") != "1" {
		cmd := exec.Command(os.Args[0], os.Args[1:]...)
		cmd.Env = append(os.Environ(), "STREAM2CMD_DAEMON=1")
		cmd.Stdin = nil
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		if err := cmd.Start(); err != nil {
			fmt.Fprintf(os.Stderr, "stream2cmd: daemonise failed: %v\n", err)
			os.Exit(1)
		}
		fmt.Fprintf(os.Stderr, "stream2cmd: daemon started (PID %d)\n", cmd.Process.Pid)
		os.Exit(0)
	}
}

// PidFile writes the PID file for the given fifoPath and returns a
// cleanup function the caller should defer.
func (Daemon) PidFile(fifoPath string) func() {
	pidFile := daemon.PidPath(fifoPath)
	if err := os.WriteFile(pidFile, []byte(fmt.Sprintf("%d\n", os.Getpid())), 0644); err != nil {
		fmt.Fprintf(os.Stderr, "stream2cmd: failed to write PID file: %s\n", err)
		os.Exit(1)
	}

	return func() { os.Remove(pidFile) }
}

// SignalContext returns a context that is cancelled on SIGINT or SIGTERM.
func (Daemon) SignalContext() (context.Context, func()) {
	ctx, cancel := context.WithCancel(context.Background())

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		<-sigCh
		cancel()
	}()

	return ctx, cancel
}
