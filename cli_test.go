package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestCLIHelpVersionAndUsage(t *testing.T) {
	bin := buildCLI(t, "")

	t.Run("help", func(t *testing.T) {
		stdout, stderr, code := runCLI(t, bin, "--help")
		if code != 0 {
			t.Fatalf("exit code = %d, stderr=%q", code, stderr)
		}
		if !strings.Contains(stdout, "--interval") || !strings.Contains(stdout, "--continue-on-error") {
			t.Fatalf("help output = %q", stdout)
		}
	})

	t.Run("version", func(t *testing.T) {
		versioned := buildCLI(t, "-X main.version=1.2.3 -X main.gitCommit=deadbeef")
		stdout, stderr, code := runCLI(t, versioned, "--version")
		if code != 0 {
			t.Fatalf("exit code = %d, stderr=%q", code, stderr)
		}
		if got, want := stdout, "ntimes v1.2.3, build deadbeef\n"; got != want {
			t.Fatalf("stdout = %q, want %q", got, want)
		}
	})

	t.Run("intermixed", func(t *testing.T) {
		stdout, stderr, code := runCLI(t, bin, "2", "-p", "1", "--", "echo", "hi")
		if code != 0 {
			t.Fatalf("exit code = %d, stderr=%q", code, stderr)
		}
		if stdout != "hi\nhi\n" {
			t.Fatalf("stdout = %q", stdout)
		}
	})
}

func TestCLISignals(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX signals")
	}

	bin := buildCLI(t, "")

	t.Run("SIGINT", func(t *testing.T) {
		code := interruptCLI(t, bin, os.Interrupt)
		if code != 130 {
			t.Fatalf("exit code = %d, want 130", code)
		}
	})

	t.Run("SIGTERM", func(t *testing.T) {
		code := interruptCLI(t, bin, syscall.SIGTERM)
		if code != 143 {
			t.Fatalf("exit code = %d, want 143", code)
		}
	})
}

func interruptCLI(t *testing.T, bin string, sig os.Signal) int {
	t.Helper()

	cmd := exec.Command(bin, "1", "--", "sleep", "30")
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		t.Fatalf("start: %v", err)
	}

	time.Sleep(150 * time.Millisecond)
	if err := cmd.Process.Signal(sig); err != nil {
		t.Fatalf("signal: %v", err)
	}

	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err == nil {
			return 0
		}
		if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
			return exitErr.ExitCode()
		}
		t.Fatalf("wait: %v", err)
	case <-time.After(5 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatal("timed out waiting for signal shutdown")
	}
	return 1
}

func buildCLI(t *testing.T, ldflags string) string {
	t.Helper()

	bin := filepath.Join(t.TempDir(), "ntimes")
	args := []string{"build", "-o", bin}
	if ldflags != "" {
		args = append(args, "-ldflags", ldflags)
	}
	args = append(args, ".")
	cmd := exec.Command("go", args...)
	cmd.Env = os.Environ()
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	return bin
}

func runCLI(t *testing.T, bin string, args ...string) (string, string, int) {
	t.Helper()

	cmd := exec.Command(bin, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	code := 0
	if err != nil {
		exitErr, ok := errors.AsType[*exec.ExitError](err)
		if !ok {
			t.Fatalf("run: %v", err)
		}
		code = exitErr.ExitCode()
	}
	return stdout.String(), stderr.String(), code
}
