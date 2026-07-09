package test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestFIFOWriterCycles verifies the command survives across FIFO writer
// disconnect/reconnect cycles without restarting.
//
//   - Two independent write sessions (open-write-close), each with one line.
//   - Command must NOT restart between sessions.
//   - FIFO must reopen (seq=1, seq=2).
//   - Collector output proves a single collector instance handled both lines.
func TestFIFOWriterCycles(t *testing.T) {
	moduleRoot := findModuleRoot(t)
	temporaryDirectory := t.TempDir()
	binary := buildStream2cmd(t, moduleRoot, temporaryDirectory)
	collector := buildCollector(t, moduleRoot, temporaryDirectory)

	fifoPath := filepath.Join(temporaryDirectory, "writer-cycles.fifo")

	err := syscall.Mkfifo(fifoPath, 0666)
	if err != nil {
		t.Fatal(err)
	}

	// Long idle so the command never times out.
	daemonCommand, daemonOutput := startDaemon(t, binary, []string{
		"--fifo", fifoPath,
		"--cmd", collector,
		"--idle", "10000",
		"--debug", "debug",
	}, nil, moduleRoot)

	time.Sleep(500 * time.Millisecond)

	// ── First write session ──

	fifoFile, err := os.OpenFile(fifoPath, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}

	_, err = fmt.Fprintf(fifoFile, "line 1\n")
	if err != nil {
		t.Fatal(err)
	}

	err = fifoFile.Close()
	if err != nil {
		t.Fatal(err)
	}

	// Allow the daemon to detect EOF and reopen the FIFO.
	time.Sleep(300 * time.Millisecond)

	// ── Second write session ──

	fifoFile, err = os.OpenFile(fifoPath, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}

	_, err = fmt.Fprintf(fifoFile, "line 2\n")
	if err != nil {
		t.Fatal(err)
	}

	err = fifoFile.Close()
	if err != nil {
		t.Fatal(err)
	}

	time.Sleep(300 * time.Millisecond)

	// ── Stop daemon ──

	err = daemonCommand.Process.Signal(syscall.SIGTERM)
	if err != nil {
		t.Fatal(err)
	}

	waitChannel := make(chan error, 1)

	go func() {
		waitChannel <- daemonCommand.Wait()
	}()

	select {
	case <-waitChannel:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for daemon to exit")
	}

	output := daemonOutput.String()
	t.Logf("writer-cycles output:\n%s", output)

	// FIFO must reopen for the second writer.
	if strings.Count(output, "opened FIFO") != 2 {
		t.Errorf("expected 2 FIFO opens (one per write session), got %d", strings.Count(output, "opened FIFO"))
	}

	// Command must NOT restart — one session for both lines.
	if strings.Count(output, "start of command") != 1 {
		t.Errorf("expected 1 command start across both write sessions, got %d", strings.Count(output, "start of command"))
	}

	// No "start of command 2" must appear.
	if strings.Contains(output, "start of command 2") {
		t.Error("command restarted — found 'start of command 2'")
	}

	// Both lines must be collected by the same collector instance.
	if !strings.Contains(output, "[C1L1] line 1") {
		t.Error("missing [C1L1] line 1")
	}

	if !strings.Contains(output, "[C1L2] line 2") {
		t.Error("missing [C1L2] line 2 — same collector should handle both lines")
	}
}

// TestFIFOStaysOpenOnCommandEnd verifies the FIFO reader is NOT closed or
// reopened when the command ends due to idle timeout — only the subprocess
// restarts.
//
//   - One write session (single fifoFile open for the whole test).
//   - Write line 1, wait for idle timeout (command 1 ends).
//   - Write line 2 (command 2 starts — same FIFO fd).
//   - FIFO must NOT reopen.
//   - Collector restart proves the command cycled.
func TestFIFOStaysOpenOnCommandEnd(t *testing.T) {
	moduleRoot := findModuleRoot(t)
	temporaryDirectory := t.TempDir()
	binary := buildStream2cmd(t, moduleRoot, temporaryDirectory)
	collector := buildCollector(t, moduleRoot, temporaryDirectory)

	fifoPath := filepath.Join(temporaryDirectory, "fifo-stays-open.fifo")

	err := syscall.Mkfifo(fifoPath, 0666)
	if err != nil {
		t.Fatal(err)
	}

	counterFile := filepath.Join(temporaryDirectory, "collector.counter")

	err = os.WriteFile(counterFile, []byte("0"), 0644)
	if err != nil {
		t.Fatal(err)
	}

	// Short idle so the command ends between bursts.
	daemonCmd, daemonOutput := startDaemon(t, binary, []string{
		"--fifo", fifoPath,
		"--cmd", collector,
		"--idle", "200",
		"--debug", "debug",
	}, []string{"STREAM2CMD_COUNTER_FILE=" + counterFile}, moduleRoot)

	time.Sleep(500 * time.Millisecond)

	// Open the FIFO writer once — keep it open for the whole test.
	fifoFile, err := os.OpenFile(fifoPath, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}

	// ── First line ──

	_, err = fmt.Fprintf(fifoFile, "line 1\n")
	if err != nil {
		t.Fatal(err)
	}

	// Wait longer than idle timeout so command 1 ends.
	time.Sleep(500 * time.Millisecond)

	// ── Second line — command 2 should start on the same FIFO ──

	_, err = fmt.Fprintf(fifoFile, "line 2\n")
	if err != nil {
		t.Fatal(err)
	}

	time.Sleep(500 * time.Millisecond)

	// ── Stop daemon ──

	err = fifoFile.Close()
	if err != nil {
		t.Fatal(err)
	}

	err = daemonCmd.Process.Signal(syscall.SIGTERM)
	if err != nil {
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
	t.Logf("fifo-stays-open output:\n%s", output)

	// FIFO must NOT reopen — one session for both commands.
	if strings.Count(output, "opened FIFO") != 1 {
		t.Errorf("expected 1 FIFO open (not reopened on command end), got %d", strings.Count(output, "opened FIFO"))
	}

	// Command must restart after idle timeout.
	if strings.Count(output, "start of command") != 2 {
		t.Errorf("expected 2 command starts (one per line), got %d", strings.Count(output, "start of command"))
	}

	if !strings.Contains(output, "start of command 1") {
		t.Error("missing 'start of command 1'")
	}

	if !strings.Contains(output, "start of command 2") {
		t.Error("missing 'start of command 2' — command should restart after idle")
	}

	// Collector instances must differ (command restarted => new process).
	if !strings.Contains(output, "[C1L1] line 1") {
		t.Error("missing [C1L1] line 1")
	}

	if !strings.Contains(output, "[C2L1] line 2") {
		t.Error("missing [C2L1] line 2 — new collector instance")
	}
}
