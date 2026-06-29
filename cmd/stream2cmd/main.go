package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/leon-v/stream2cmd/internal/bridge"
)

var version = Version

var sigCh chan os.Signal

// pidPath returns a predictable PID file path derived from the FIFO path.
func pidPath(fifoPath string) string {
	h := sha256.Sum256([]byte(fifoPath))
	return fmt.Sprintf("/tmp/stream2cmd-%s.pid", hex.EncodeToString(h[:8]))
}

// listInstances prints all running stream2cmd daemons by scanning PID files.
func listInstances() {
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

		fifoPath, command := readProcCmdline(pid)
		fmt.Printf("%-8d %-32s %s\n", pid, fifoPath, command)
	}
}

// readProcCmdline extracts --fifo and --cmd values from a process's cmdline.
func readProcCmdline(pid int) (fifoPath string, command string) {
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

func main() {
	fifoPath := flag.String("fifo", "", "Path to the FIFO (named pipe) to read from")
	command := flag.String("cmd", "", "Command to execute when data arrives (stdin is piped)")
	idleMs := flag.Int("idle", 1, "Idle timeout in milliseconds before closing stdin")
	timeoutMs := flag.Int("timeout", 0, "Total timeout in milliseconds before the process exits")
	prefix := flag.String("prefix", "", "Prefix each line of the command's stdout with this string")
	timePrefix := flag.Bool("time-prefix", false, "Prefix each line of the command's stdout with the Unix microsecond timestamp of the burst start")
	d := flag.Bool("d", false, "Run as a daemon (background process)")
	debug := flag.Bool("debug", false, "Enable debug logging to stdout")
	daemon := flag.Bool("daemon", false, "Run as a daemon (background process)")
	ls := flag.Bool("ls", false, "List all running stream2cmd instances")
	list := flag.Bool("list", false, "List all running stream2cmd instances")
	end := flag.Bool("end", false, "Stop a running stream2cmd instance watching the given FIFO")
	v := flag.Bool("v", false, "Print version and exit")
	versionFlag := flag.Bool("version", false, "Print version and exit")
	flag.Parse()

	if *v || *versionFlag {
		fmt.Println(version)
		return
	}

	if *ls || *list {
		listInstances()
		return
	}

	if *end {
		pidFile := pidPath(*fifoPath)
		data, err := os.ReadFile(pidFile)
		if err != nil {
			fmt.Fprintf(os.Stderr, "stream2cmd: no running instance found for %s\n", *fifoPath)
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
		return
	}

	if *fifoPath == "" || *command == "" {
		fmt.Fprintf(os.Stderr, "Usage: stream2cmd --fifo <path> --cmd <command> [--idle <ms>] [--timeout <ms>] [--prefix <str>] [--time-prefix] [--debug] [-d|--daemon]\n")
		fmt.Fprintf(os.Stderr, "       stream2cmd --fifo <path> --end\n")
		fmt.Fprintf(os.Stderr, "       stream2cmd --ls|--list\n")
		fmt.Fprintf(os.Stderr, "       stream2cmd -v|--version\n")
		os.Exit(1)
	}

	cmdParts := bridge.ParseCommand(*command)
	if len(cmdParts) == 0 {
		fmt.Fprintf(os.Stderr, "stream2cmd: empty command\n")
		os.Exit(1)
	}

	// Daemonise: re-execute with a marker env var so the parent can exit.
	if (*d || *daemon) && os.Getenv("STREAM2CMD_DAEMON") != "1" {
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

	// Write PID file
	pidFile := pidPath(*fifoPath)
	if err := os.WriteFile(pidFile, []byte(fmt.Sprintf("%d\n", os.Getpid())), 0644); err != nil {
		fmt.Fprintf(os.Stderr, "stream2cmd: failed to write PID file: %s\n", err)
		os.Exit(1)
	}
	defer os.Remove(pidFile)

	sigCh = make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go func() {
		<-sigCh
		cancel()
	}()

	var debugWriter io.Writer
	if *debug {
		debugWriter = os.Stdout
	}

	for {
		err := bridge.Run(bridge.Config{
			Context:      ctx,
			FIFOPath:     *fifoPath,
			Command:      cmdParts,
			IdleTimeout:  time.Duration(*idleMs) * time.Millisecond,
			TotalTimeout: time.Duration(*timeoutMs) * time.Millisecond,
			Debug:        debugWriter,
			StdoutPrefix: *prefix,
			TimePrefix:   *timePrefix,
		})
		if err != nil {
			// Context cancellation or deadline expiry is the clean shutdown.
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
				fmt.Fprintln(os.Stderr, "stream2cmd: shutting down")
				return
			}
			fmt.Fprintf(os.Stderr, "stream2cmd: %v\n", err)
			time.Sleep(time.Second)
		}

		if ctx.Err() != nil {
			fmt.Fprintln(os.Stderr, "stream2cmd: shutting down")
			return
		}
	}
}
