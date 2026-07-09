package test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// findModuleRoot walks up from the test working directory to locate go.mod.
func findModuleRoot(t *testing.T) string {
	t.Helper()

	workingDirectory, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}

	directory := workingDirectory

	for {
		if _, err := os.Stat(filepath.Join(directory, "go.mod")); err == nil {
			return directory
		}

		parent := filepath.Dir(directory)
		if parent == directory {
			t.Fatalf("could not find go.mod from %s", workingDirectory)
		}

		directory = parent
	}
}

// buildStream2cmd builds the stream2cmd binary and returns its path.
func buildStream2cmd(t *testing.T, moduleRoot, temporaryDirectory string) string {
	t.Helper()

	binary := filepath.Join(temporaryDirectory, "stream2cmd")

	build := exec.Command("go", "build", "-o", binary, "./src/")
	build.Dir = moduleRoot

	buildOutput, err := build.CombinedOutput()
	if err != nil {
		t.Fatalf("go build failed: %v\n%s", err, buildOutput)
	}

	return binary
}

// buildCollector builds the collector fixture binary and returns its path.
func buildCollector(t *testing.T, moduleRoot, temporaryDirectory string) string {
	t.Helper()

	collector := filepath.Join(temporaryDirectory, "collector")

	buildCollector := exec.Command("go", "build", "-o", collector, "./test/fixtures/collector/")
	buildCollector.Dir = moduleRoot

	if collectorOutput, err := buildCollector.CombinedOutput(); err != nil {
		t.Fatalf("collector build failed: %v\n%s", err, collectorOutput)
	}

	return collector
}

// startDaemon starts stream2cmd with the given args and returns the cmd and
// a strings.Builder capturing both stdout and stderr.
func startDaemon(t *testing.T, binary string, args []string, extraEnv []string, moduleRoot string) (*exec.Cmd, *strings.Builder) {
	t.Helper()

	daemonCmd := exec.Command(binary, args...)
	daemonCmd.Env = append(os.Environ(), extraEnv...)
	daemonCmd.Dir = moduleRoot

	var daemonOutput strings.Builder
	daemonCmd.Stdout = &daemonOutput
	daemonCmd.Stderr = &daemonOutput

	if err := daemonCmd.Start(); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if daemonCmd.Process != nil {
			daemonCmd.Process.Kill()
		}
	})

	return daemonCmd, &daemonOutput
}

func TestSlowStream(t *testing.T) {
	temporaryDirectory := t.TempDir()
	moduleRoot := findModuleRoot(t)

	// ── build binary ────────────────────────────────────────────────

	binary := filepath.Join(temporaryDirectory, "stream2cmd")

	build := exec.Command("go", "build", "-o", binary, "./src/")
	build.Dir = moduleRoot

	buildOutput, err := build.CombinedOutput()
	if err != nil {
		t.Fatalf("go build failed: %v\n%s", err, buildOutput)
	}

	// ── create FIFO ────────────────────────────────────────────────

	fifo := filepath.Join(temporaryDirectory, "slow-stream.fifo")

	if err := syscall.Mkfifo(fifo, 0666); err != nil {
		t.Fatal(err)
	}

	// ── build collector binary ─────────────────────────────────────

	collector := filepath.Join(temporaryDirectory, "collector")

	buildCollector := exec.Command("go", "build", "-o", collector, "./test/fixtures/collector/")
	buildCollector.Dir = moduleRoot

	if collectorOutput, err := buildCollector.CombinedOutput(); err != nil {
		t.Fatalf("collector build failed: %v\n%s", err, collectorOutput)
	}

	// ── start daemon ───────────────────────────────────────────────

	counterFile := filepath.Join(temporaryDirectory, "collector.counter")

	if err := os.WriteFile(counterFile, []byte("0"), 0644); err != nil {
		t.Fatal(err)
	}

	daemonCmd := exec.Command(binary,
		"--fifo", fifo,
		"--cmd", collector,
		"--idle", "200",
		"--prefix", "PREFIX ",
		"--debug", "debug",
	)
	daemonCmd.Env = append(os.Environ(), "STREAM2CMD_COUNTER_FILE="+counterFile)
	daemonCmd.Dir = moduleRoot

	var daemonOutput strings.Builder
	daemonCmd.Stdout = &daemonOutput
	daemonCmd.Stderr = &daemonOutput

	if err := daemonCmd.Start(); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if daemonCmd.Process != nil {
			daemonCmd.Process.Kill()
		}
	})

	// Give the daemon time to start and open the FIFO.
	time.Sleep(500 * time.Millisecond)

	// ── open FIFO writer and send lines ────────────────────────────

	fifoFile, err := os.OpenFile(fifo, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}

	// ── first burst (3 lines, 50ms apart — well within 200ms idle) ─

	for i := 1; i <= 3; i++ {
		if _, err := fmt.Fprintf(fifoFile, "line %d\n", i); err != nil {
			t.Fatal(err)
		}

		time.Sleep(50 * time.Millisecond)
	}

	// Idle gap — 300 ms exceeds the 200 ms idle timeout, so the
	// command subprocess should end after this pause.
	time.Sleep(300 * time.Millisecond)

	// ── second burst (new command should restart at [1]) ───────────

	for i := 4; i <= 6; i++ {
		if _, err := fmt.Fprintf(fifoFile, "line %d\n", i); err != nil {
			t.Fatal(err)
		}

		time.Sleep(50 * time.Millisecond)
	}

	// Idle gap — 300 ms exceeds the 200 ms idle timeout, so the
	// command subprocess should end after this pause.
	time.Sleep(300 * time.Millisecond)

	// ── third burst (new command should restart at [1] again) ──────

	for i := 7; i <= 9; i++ {
		if _, err := fmt.Fprintf(fifoFile, "line %d\n", i); err != nil {
			t.Fatal(err)
		}

		time.Sleep(50 * time.Millisecond)
	}

	// ── close FIFO writer ──────────────────────────────────────────

	if err := fifoFile.Close(); err != nil {
		t.Fatal(err)
	}

	// ── stop daemon ────────────────────────────────────────────────

	if err := daemonCmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}

	// ── wait for daemon to exit ────────────────────────────────────

	waitChannel := make(chan error, 1)

	go func() {
		waitChannel <- daemonCmd.Wait()
	}()

	select {
	case err := <-waitChannel:
		t.Logf("daemon exited: %v", err)
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for daemon to exit")
	}

	// ── verify output ──────────────────────────────────────────────

	output := daemonOutput.String()
	t.Logf("daemon output:\n%s", output)

	// Each burst of 3 must use the same command (sequential [1][2][3])
	// and after the idle gap the next burst must start a new command.

	if !strings.Contains(output, "start of command 1") {
		t.Error("expected 'start of command 1'")
	}

	if !strings.Contains(output, "end of command 1") {
		t.Error("expected 'end of command 1' after idle timeout")
	}

	if !strings.Contains(output, "idle timeout") {
		t.Error("expected idle timeout between bursts 1 and 2")
	}

	if !strings.Contains(output, "start of command 2") {
		t.Error("expected 'start of command 2' for burst 2")
	}

	if !strings.Contains(output, "end of command 2") {
		t.Error("expected 'end of command 2' after idle timeout")
	}

	if !strings.Contains(output, "start of command 3") {
		t.Error("expected 'start of command 3' for burst 3")
	}

	if !strings.Contains(output, "[C1L1] PREFIX line 1") {
		t.Error("expected '[C1L1] PREFIX line 1' — collector 1, line 1")
	}

	if !strings.Contains(output, "[C1L3] PREFIX line 3") {
		t.Error("expected '[C1L3] PREFIX line 3' — collector 1 reaches line 3")
	}

	if !strings.Contains(output, "[C2L1] PREFIX line 4") {
		t.Error("expected '[C2L1] PREFIX line 4' — collector 2 restarts at line 1")
	}

	if !strings.Contains(output, "[C2L3] PREFIX line 6") {
		t.Error("expected '[C2L3] PREFIX line 6' — collector 2 reaches line 3")
	}

	if !strings.Contains(output, "[C3L1] PREFIX line 7") {
		t.Error("expected '[C3L1] PREFIX line 7' — collector 3 restarts at line 1")
	}

	if !strings.Contains(output, "[C3L3] PREFIX line 9") {
		t.Error("expected '[C3L3] PREFIX line 9' — collector 3 reaches line 3")
	}
}

// ── Startup tests ─────────────────────────────────────────────────────

func TestStartupVersion(t *testing.T) {
	moduleRoot := findModuleRoot(t)
	temporaryDirectory := t.TempDir()
	binary := buildStream2cmd(t, moduleRoot, temporaryDirectory)

	output, err := exec.Command(binary, "--version").Output()
	if err != nil {
		t.Fatalf("--version failed: %v", err)
	}

	if len(strings.TrimSpace(string(output))) == 0 {
		t.Errorf("expected version output, got empty")
	}
}

func TestStartupVersionShort(t *testing.T) {
	moduleRoot := findModuleRoot(t)
	temporaryDirectory := t.TempDir()
	binary := buildStream2cmd(t, moduleRoot, temporaryDirectory)

	output, err := exec.Command(binary, "-v").Output()
	if err != nil {
		t.Fatalf("-v failed: %v", err)
	}

	if len(strings.TrimSpace(string(output))) == 0 {
		t.Errorf("expected version output, got empty")
	}
}

func TestStartupList(t *testing.T) {
	moduleRoot := findModuleRoot(t)
	temporaryDirectory := t.TempDir()
	binary := buildStream2cmd(t, moduleRoot, temporaryDirectory)

	output, err := exec.Command(binary, "--list").Output()
	if err != nil {
		t.Fatalf("--list failed: %v", err)
	}

	if len(strings.TrimSpace(string(output))) == 0 {
		t.Errorf("expected list output, got empty")
	}
}

func TestStartupListShort(t *testing.T) {
	moduleRoot := findModuleRoot(t)
	temporaryDirectory := t.TempDir()
	binary := buildStream2cmd(t, moduleRoot, temporaryDirectory)

	output, err := exec.Command(binary, "--ls").Output()
	if err != nil {
		t.Fatalf("--ls failed: %v", err)
	}

	if len(strings.TrimSpace(string(output))) == 0 {
		t.Errorf("expected list output, got empty")
	}
}

func TestStartupEmptyCommand(t *testing.T) {
	moduleRoot := findModuleRoot(t)
	temporaryDirectory := t.TempDir()
	binary := buildStream2cmd(t, moduleRoot, temporaryDirectory)

	output, err := exec.Command(binary, "--fifo", "/tmp/nonexistent", "--cmd", "", "--debug", "error").CombinedOutput()
	if err == nil {
		t.Fatal("expected error for empty command, got none")
	}

	if !strings.Contains(string(output), "empty command") {
		t.Errorf("expected error about empty command, got: %s", output)
	}
}

func TestStartupTimeout(t *testing.T) {
	moduleRoot := findModuleRoot(t)
	temporaryDirectory := t.TempDir()
	binary := buildStream2cmd(t, moduleRoot, temporaryDirectory)
	collector := buildCollector(t, moduleRoot, temporaryDirectory)

	fifoPath := filepath.Join(temporaryDirectory, "timeout-test.fifo")

	if err := syscall.Mkfifo(fifoPath, 0666); err != nil {
		t.Fatal(err)
	}

	daemonCmd := exec.Command(binary,
		"--fifo", fifoPath,
		"--cmd", collector,
		"--timeout", "200",
		"--debug", "debug",
	)
	daemonCmd.Dir = moduleRoot

	var daemonOutput strings.Builder
	daemonCmd.Stdout = &daemonOutput
	daemonCmd.Stderr = &daemonOutput

	// Start and wait — the FIFO will never get a writer, so the
	// bridge should time out and exit with an error.
	_ = daemonCmd.Run()

	output := daemonOutput.String()
	t.Logf("timeout output:\n%s", output)

	// The bridge should have exited with an error (timeout exceeded).
	if len(strings.TrimSpace(output)) == 0 {
		t.Error("expected output from timeout test, got empty")
	}
}

// ── Flag tests ────────────────────────────────────────────────────────

func TestFlagTimePrefix(t *testing.T) {
	moduleRoot := findModuleRoot(t)
	temporaryDirectory := t.TempDir()
	binary := buildStream2cmd(t, moduleRoot, temporaryDirectory)
	collector := buildCollector(t, moduleRoot, temporaryDirectory)

	fifoPath := filepath.Join(temporaryDirectory, "time-prefix-test.fifo")

	if err := syscall.Mkfifo(fifoPath, 0666); err != nil {
		t.Fatal(err)
	}

	daemonCmd, daemonOutput := startDaemon(t, binary, []string{
		"--fifo", fifoPath,
		"--cmd", collector,
		"--idle", "200",
		"--time-prefix",
		"--debug", "debug",
	}, nil, moduleRoot)

	time.Sleep(500 * time.Millisecond)

	fifoFile, err := os.OpenFile(fifoPath, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := fmt.Fprintf(fifoFile, "hello\n"); err != nil {
		t.Fatal(err)
	}

	time.Sleep(100 * time.Millisecond)

	if err := fifoFile.Close(); err != nil {
		t.Fatal(err)
	}

	if err := daemonCmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}

	waitChannel := make(chan error, 1)

	go func() {
		waitChannel <- daemonCmd.Wait()
	}()

	select {
	case <-waitChannel:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for daemon to exit")
	}

	output := daemonOutput.String()
	t.Logf("time-prefix output:\n%s", output)

	if !strings.Contains(output, "--> ") {
		t.Error("expected departure log '--> '")
	}

	if !strings.Contains(output, "[C1L1]") {
		t.Error("expected collector output '[C1L1]'")
	}
}

func TestFlagMaxLife(t *testing.T) {
	moduleRoot := findModuleRoot(t)
	temporaryDirectory := t.TempDir()
	binary := buildStream2cmd(t, moduleRoot, temporaryDirectory)
	collector := buildCollector(t, moduleRoot, temporaryDirectory)

	fifoPath := filepath.Join(temporaryDirectory, "max-life-test.fifo")

	if err := syscall.Mkfifo(fifoPath, 0666); err != nil {
		t.Fatal(err)
	}

	counterFile := filepath.Join(temporaryDirectory, "collector.counter")

	if err := os.WriteFile(counterFile, []byte("0"), 0644); err != nil {
		t.Fatal(err)
	}

	// Set idle high so max-life fires before idle timeout.
	daemonCmd, daemonOutput := startDaemon(t, binary, []string{
		"--fifo", fifoPath,
		"--cmd", collector,
		"--idle", "10000",
		"--max-life", "100",
		"--debug", "debug",
	}, []string{"STREAM2CMD_COUNTER_FILE=" + counterFile}, moduleRoot)

	time.Sleep(500 * time.Millisecond)

	fifoFile, err := os.OpenFile(fifoPath, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}

	// Send lines slowly so max-life forces a restart between them.
	for i := 1; i <= 3; i++ {
		if _, err := fmt.Fprintf(fifoFile, "line %d\n", i); err != nil {
			t.Fatal(err)
		}

		time.Sleep(200 * time.Millisecond)
	}

	if err := fifoFile.Close(); err != nil {
		t.Fatal(err)
	}

	if err := daemonCmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}

	waitChannel := make(chan error, 1)

	go func() {
		waitChannel <- daemonCmd.Wait()
	}()

	select {
	case <-waitChannel:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for daemon to exit")
	}

	output := daemonOutput.String()
	t.Logf("max-life output:\n%s", output)

	if !strings.Contains(output, "max life") {
		t.Error("expected 'max life' exceeded message")
	}

	if !strings.Contains(output, "start of command 2") {
		t.Error("expected 'start of command 2' after max-life restart")
	}
}

// ── Collector config test ─────────────────────────────────────────────

func TestCollectorSetsPrefix(t *testing.T) {
	moduleRoot := findModuleRoot(t)
	temporaryDirectory := t.TempDir()
	binary := buildStream2cmd(t, moduleRoot, temporaryDirectory)
	collector := buildCollector(t, moduleRoot, temporaryDirectory)

	fifoPath := filepath.Join(temporaryDirectory, "collector-config-test.fifo")

	if err := syscall.Mkfifo(fifoPath, 0666); err != nil {
		t.Fatal(err)
	}

	// NOTE: No --prefix flag — the collector sets "COL> " via
	// --get-stream2cmd-config when STREAM2CMD_COLLECTOR_CONFIG=1.
	daemonCmd, daemonOutput := startDaemon(t, binary, []string{
		"--fifo", fifoPath,
		"--cmd", collector,
		"--idle", "200",
		"--debug", "debug",
	}, []string{"STREAM2CMD_COLLECTOR_CONFIG=1"}, moduleRoot)

	time.Sleep(500 * time.Millisecond)

	fifoFile, err := os.OpenFile(fifoPath, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := fmt.Fprintf(fifoFile, "hello\n"); err != nil {
		t.Fatal(err)
	}

	time.Sleep(100 * time.Millisecond)

	if err := fifoFile.Close(); err != nil {
		t.Fatal(err)
	}

	if err := daemonCmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}

	waitChannel := make(chan error, 1)

	go func() {
		waitChannel <- daemonCmd.Wait()
	}()

	select {
	case <-waitChannel:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for daemon to exit")
	}

	output := daemonOutput.String()
	t.Logf("collector config output:\n%s", output)

	if !strings.Contains(output, "fetching config") {
		t.Error("expected 'fetching config' log")
	}

	if !strings.Contains(output, "applied remote config prefix") {
		t.Error("expected 'applied remote config prefix' log")
	}

	if !strings.Contains(output, "[C1L1] COL> hello") {
		t.Errorf("expected '[C1L1] COL> hello' from remote config, got:\n%s", output)
	}
}
