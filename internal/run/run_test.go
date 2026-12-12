package run

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/mate1983/paritygate/internal/casefile"
)

func TestExecuteTimeoutIsAnError(t *testing.T) {
	if os.Getenv("PARITYGATE_TEST_SLEEP") == "1" {
		time.Sleep(time.Second)
		os.Exit(0)
	}
	result := Execute(t.TempDir(), casefile.Side{
		Argv: []string{os.Args[0], "-test.run=TestExecuteTimeoutIsAnError"},
		Env:  []string{"PARITYGATE_TEST_SLEEP=1"},
	}, nil, 30*time.Millisecond)
	if result.Err == nil {
		t.Fatalf("timed-out command was treated as ordinary exit %d", result.ExitCode)
	}
}

func TestExecuteRejectsOversizedOutput(t *testing.T) {
	if os.Getenv("PARITYGATE_TEST_OUTPUT") == "1" {
		_, _ = os.Stdout.Write(bytes.Repeat([]byte("x"), MaxOutput+1))
		os.Exit(0)
	}
	result := Execute(t.TempDir(), casefile.Side{
		Argv: []string{os.Args[0], "-test.run=TestExecuteRejectsOversizedOutput"},
		Env:  []string{"PARITYGATE_TEST_OUTPUT=1"},
	}, nil, 10*time.Second)
	if result.Err == nil {
		t.Fatalf("oversized output accepted: bytes=%d exit=%d", len(result.Stdout), result.ExitCode)
	}
}

func TestRelativeCommandResolvesFromSideDirectory(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "nested")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "command.sh"), []byte("#!/bin/sh\nprintf nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	result := Execute(root, casefile.Side{Dir: "nested", Argv: []string{"./command.sh"}}, nil, time.Second)
	if result.Err != nil || result.ExitCode != 0 || string(result.Stdout) != "nested" {
		t.Fatalf("relative command: exit=%d output=%q error=%v", result.ExitCode, result.Stdout, result.Err)
	}
}

func TestTimeoutStopsDescendantProcess(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires POSIX shell process groups")
	}
	root := t.TempDir()
	result := Execute(root, casefile.Side{Argv: []string{"sh", "-c", "(sleep 0.3; printf leaked > child-ran) & wait"}}, nil, 40*time.Millisecond)
	if result.Err == nil {
		t.Fatalf("timed out process returned no error")
	}
	time.Sleep(350 * time.Millisecond)
	if _, err := os.Stat(filepath.Join(root, "child-ran")); !os.IsNotExist(err) {
		t.Fatalf("child survived timeout: %v", err)
	}
}
