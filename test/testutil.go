package test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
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
		_, err = os.Stat(filepath.Join(directory, "go.mod"))
		if err == nil {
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

	collectorOutput, err := buildCollector.CombinedOutput()
	if err != nil {
		t.Fatalf("collector build failed: %v\n%s", err, collectorOutput)
	}

	return collector
}

// startDaemon starts stream2cmd with the given args and returns the cmd and
// a strings.Builder capturing both stdout and stderr.
func startDaemon(t *testing.T, binary string, args []string, extraEnv []string, moduleRoot string) (*exec.Cmd, *strings.Builder) {
	t.Helper()

	daemonCommand := exec.Command(binary, args...)
	daemonCommand.Env = append(os.Environ(), extraEnv...)
	daemonCommand.Dir = moduleRoot

	var daemonOutput strings.Builder
	daemonCommand.Stdout = &daemonOutput
	daemonCommand.Stderr = &daemonOutput

	err := daemonCommand.Start()
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if daemonCommand.Process != nil {
			daemonCommand.Process.Kill()
		}
	})

	return daemonCommand, &daemonOutput
}
