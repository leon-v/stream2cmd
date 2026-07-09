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

func TestFlagTimePrefix(t *testing.T) {
	moduleRoot := findModuleRoot(t)
	temporaryDirectory := t.TempDir()
	binary := buildStream2cmd(t, moduleRoot, temporaryDirectory)
	collector := buildCollector(t, moduleRoot, temporaryDirectory)

	fifoPath := filepath.Join(temporaryDirectory, "time-prefix-test.fifo")

	err := syscall.Mkfifo(fifoPath, 0666)
	if err != nil {
		t.Fatal(err)
	}

	daemonCommand, daemonOutput := startDaemon(t, binary, []string{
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

	_, err = fmt.Fprintf(fifoFile, "hello\n")
	if err != nil {
		t.Fatal(err)
	}

	time.Sleep(100 * time.Millisecond)

	err = fifoFile.Close()
	if err != nil {
		t.Fatal(err)
	}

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

	err := syscall.Mkfifo(fifoPath, 0666)
	if err != nil {
		t.Fatal(err)
	}

	counterFile := filepath.Join(temporaryDirectory, "collector.counter")

	err = os.WriteFile(counterFile, []byte("0"), 0644)
	if err != nil {
		t.Fatal(err)
	}

	// Set idle high so max-life fires before idle timeout.
	daemonCommand, daemonOutput := startDaemon(t, binary, []string{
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
		_, err = fmt.Fprintf(fifoFile, "line %d\n", i)
		if err != nil {
			t.Fatal(err)
		}

		time.Sleep(200 * time.Millisecond)
	}

	err = fifoFile.Close()
	if err != nil {
		t.Fatal(err)
	}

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
	t.Logf("max-life output:\n%s", output)

	if !strings.Contains(output, "max life") {
		t.Error("expected 'max life' exceeded message")
	}

	if !strings.Contains(output, "start of command 2") {
		t.Error("expected 'start of command 2' after max-life restart")
	}
}

func TestCollectorSetsPrefix(t *testing.T) {
	moduleRoot := findModuleRoot(t)
	temporaryDirectory := t.TempDir()
	binary := buildStream2cmd(t, moduleRoot, temporaryDirectory)
	collector := buildCollector(t, moduleRoot, temporaryDirectory)

	fifoPath := filepath.Join(temporaryDirectory, "collector-config-test.fifo")

	err := syscall.Mkfifo(fifoPath, 0666)
	if err != nil {
		t.Fatal(err)
	}

	// NOTE: No --prefix flag — the collector sets "COL> " via
	// --get-stream2cmd-config when STREAM2CMD_COLLECTOR_CONFIG=1.
	daemonCommand, daemonOutput := startDaemon(t, binary, []string{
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

	_, err = fmt.Fprintf(fifoFile, "hello\n")
	if err != nil {
		t.Fatal(err)
	}

	time.Sleep(100 * time.Millisecond)

	err = fifoFile.Close()
	if err != nil {
		t.Fatal(err)
	}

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
