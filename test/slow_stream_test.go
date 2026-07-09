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

	err = syscall.Mkfifo(fifo, 0666)
	if err != nil {
		t.Fatal(err)
	}

	// ── build collector binary ─────────────────────────────────────

	collector := filepath.Join(temporaryDirectory, "collector")

	buildCollector := exec.Command("go", "build", "-o", collector, "./test/fixtures/collector/")
	buildCollector.Dir = moduleRoot

	collectorOutput, err := buildCollector.CombinedOutput()
	if err != nil {
		t.Fatalf("collector build failed: %v\n%s", err, collectorOutput)
	}

	// ── start daemon ───────────────────────────────────────────────

	counterFile := filepath.Join(temporaryDirectory, "collector.counter")

	err = os.WriteFile(counterFile, []byte("0"), 0644)
	if err != nil {
		t.Fatal(err)
	}

	daemonCommand := exec.Command(binary,
		"--fifo", fifo,
		"--cmd", collector,
		"--idle", "200",
		"--prefix", "PREFIX ",
		"--debug", "debug",
	)
	daemonCommand.Env = append(os.Environ(), "STREAM2CMD_COUNTER_FILE="+counterFile)
	daemonCommand.Dir = moduleRoot

	var daemonOutput strings.Builder
	daemonCommand.Stdout = &daemonOutput
	daemonCommand.Stderr = &daemonOutput

	err = daemonCommand.Start()
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if daemonCommand.Process != nil {
			daemonCommand.Process.Kill()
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
		_, err = fmt.Fprintf(fifoFile, "line %d\n", i)
		if err != nil {
			t.Fatal(err)
		}

		time.Sleep(50 * time.Millisecond)
	}

	// Idle gap — 300 ms exceeds the 200 ms idle timeout, so the
	// command subprocess should end after this pause.
	time.Sleep(300 * time.Millisecond)

	// ── second burst (new command should restart at [1]) ───────────

	for i := 4; i <= 6; i++ {
		_, err = fmt.Fprintf(fifoFile, "line %d\n", i)
		if err != nil {
			t.Fatal(err)
		}

		time.Sleep(50 * time.Millisecond)
	}

	// Idle gap — 300 ms exceeds the 200 ms idle timeout, so the
	// command subprocess should end after this pause.
	time.Sleep(300 * time.Millisecond)

	// ── third burst (new command should restart at [1] again) ──────

	for i := 7; i <= 9; i++ {
		_, err = fmt.Fprintf(fifoFile, "line %d\n", i)
		if err != nil {
			t.Fatal(err)
		}

		time.Sleep(50 * time.Millisecond)
	}

	// ── close FIFO writer ──────────────────────────────────────────

	err = fifoFile.Close()
	if err != nil {
		t.Fatal(err)
	}

	// ── stop daemon ────────────────────────────────────────────────

	err = daemonCommand.Process.Signal(syscall.SIGTERM)
	if err != nil {
		t.Fatal(err)
	}

	// ── wait for daemon to exit ────────────────────────────────────

	waitChannel := make(chan error, 1)

	go func() {
		waitChannel <- daemonCommand.Wait()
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
