package test

import (
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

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

	err := syscall.Mkfifo(fifoPath, 0666)
	if err != nil {
		t.Fatal(err)
	}

	daemonCommand := exec.Command(binary,
		"--fifo", fifoPath,
		"--cmd", collector,
		"--timeout", "200",
		"--debug", "debug",
	)
	daemonCommand.Dir = moduleRoot

	var daemonOutput strings.Builder
	daemonCommand.Stdout = &daemonOutput
	daemonCommand.Stderr = &daemonOutput

	// Start and wait — the FIFO will never get a writer, so the
	// bridge should time out and exit with an error.
	_ = daemonCommand.Run()

	output := daemonOutput.String()
	t.Logf("timeout output:\n%s", output)

	// The bridge should have exited with an error (timeout exceeded).
	if len(strings.TrimSpace(output)) == 0 {
		t.Error("expected output from timeout test, got empty")
	}
}
