package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestRunSerial(t *testing.T) {
	t.Parallel()

	stdout := &bytes.Buffer{}
	stderr := &bytes.Buffer{}
	code := run(context.Background(), []string{"3", "--", "echo", "hi"}, strings.NewReader(""), stdout, stderr)
	if code != 0 {
		t.Fatalf("exit code = %d, stderr = %q", code, stderr.String())
	}
	if got, want := stdout.String(), "hi\nhi\nhi\n"; got != want {
		t.Fatalf("stdout = %q, want %q", got, want)
	}
}

func TestRunOptionsBeforeN(t *testing.T) {
	t.Parallel()

	stdout := &bytes.Buffer{}
	stderr := &bytes.Buffer{}
	code := run(context.Background(), []string{"-p", "1", "2", "--", "echo", "ok"}, strings.NewReader(""), stdout, stderr)
	if code != 0 {
		t.Fatalf("exit code = %d, stderr = %q", code, stderr.String())
	}
	if got, want := stdout.String(), "ok\nok\n"; got != want {
		t.Fatalf("stdout = %q, want %q", got, want)
	}
}

func TestRunZeroIterations(t *testing.T) {
	t.Parallel()

	stdout := &bytes.Buffer{}
	stderr := &bytes.Buffer{}
	code := run(context.Background(), []string{"0", "--", "false"}, strings.NewReader(""), stdout, stderr)
	if code != 0 {
		t.Fatalf("exit code = %d, stderr = %q", code, stderr.String())
	}
	if stdout.Len() != 0 || stderr.Len() != 0 {
		t.Fatalf("expected no output, stdout=%q stderr=%q", stdout.String(), stderr.String())
	}
}

func TestRunParallelOverlap(t *testing.T) {
	t.Parallel()

	stdout := &syncBuffer{}
	stderr := &bytes.Buffer{}
	start := time.Now()
	code := run(context.Background(), []string{"2", "-p", "2", "--", "sh", "-c", `echo Hi; sleep 0.2; echo Bye`}, strings.NewReader(""), stdout, stderr)
	elapsed := time.Since(start)
	if code != 0 {
		t.Fatalf("exit code = %d, stderr = %q", code, stderr.String())
	}
	if elapsed > 350*time.Millisecond {
		t.Fatalf("parallel run took %s, expected overlap", elapsed)
	}
	got := stdout.String()
	if strings.Count(got, "Hi") != 2 || strings.Count(got, "Bye") != 2 {
		t.Fatalf("unexpected stdout %q", got)
	}
}

func TestRunFailFast(t *testing.T) {
	t.Parallel()

	stdout := &bytes.Buffer{}
	stderr := &bytes.Buffer{}
	code := run(context.Background(), []string{"4", "--", "sh", "-c", "echo ran; exit 7"}, strings.NewReader(""), stdout, stderr)
	if code != 7 {
		t.Fatalf("exit code = %d, want 7, stderr = %q", code, stderr.String())
	}
	if got := strings.Count(stdout.String(), "ran"); got != 1 {
		t.Fatalf("fail-fast ran %d times, want 1; stdout=%q", got, stdout.String())
	}
}

func TestRunFailFastCancelsRunning(t *testing.T) {
	t.Parallel()

	lock := filepath.Join(t.TempDir(), "lock")
	stdout := &syncBuffer{}
	stderr := &bytes.Buffer{}
	start := time.Now()
	code := run(context.Background(), []string{
		"2", "-p", "2", "--",
		os.Args[0], "-test.run=^TestHelperProcess$", "--", "failfast", lock,
	}, strings.NewReader(""), stdout, stderr)
	elapsed := time.Since(start)
	if code != 4 {
		t.Fatalf("exit code = %d, want 4, stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	if elapsed > 2*time.Second {
		t.Fatalf("fail-fast did not cancel running command promptly: %s stdout=%q", elapsed, stdout.String())
	}
	if strings.Contains(stdout.String(), "slow") {
		t.Fatalf("cancelled command should not finish: %q", stdout.String())
	}
}

func TestHelperProcess(t *testing.T) {
	args := os.Args
	idx := -1
	for i, arg := range args {
		if arg == "--" {
			idx = i
			break
		}
	}
	if idx < 0 || idx+2 >= len(args) {
		return
	}

	switch args[idx+1] {
	case "failfast":
		lock := args[idx+2]
		if err := os.Mkdir(lock, 0o700); err != nil {
			fmt.Println("fastfail")
			os.Exit(4)
		}
		time.Sleep(5 * time.Second)
		fmt.Println("slow")
		os.Exit(0)
	default:
		fmt.Fprintf(os.Stderr, "unknown helper mode %q\n", args[idx+1])
		os.Exit(2)
	}
}

func TestRunContinueOnError(t *testing.T) {
	t.Parallel()

	stdout := &bytes.Buffer{}
	stderr := &bytes.Buffer{}
	code := run(context.Background(), []string{"3", "--continue-on-error", "--", "sh", "-c", "echo ran; exit 9"}, strings.NewReader(""), stdout, stderr)
	if code != 9 {
		t.Fatalf("exit code = %d, want 9, stderr = %q", code, stderr.String())
	}
	if got := strings.Count(stdout.String(), "ran"); got != 3 {
		t.Fatalf("continue-on-error ran %d times, want 3; stdout=%q", got, stdout.String())
	}
}

func TestRunInterval(t *testing.T) {
	t.Parallel()

	stdout := &bytes.Buffer{}
	stderr := &bytes.Buffer{}
	start := time.Now()
	code := run(context.Background(), []string{"3", "--interval", "40ms", "--", "true"}, strings.NewReader(""), stdout, stderr)
	elapsed := time.Since(start)
	if code != 0 {
		t.Fatalf("exit code = %d, stderr = %q", code, stderr.String())
	}
	if elapsed < 80*time.Millisecond {
		t.Fatalf("interval too short: %s", elapsed)
	}
}

func TestRunIntervalCancellation(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(40 * time.Millisecond)
		cancel()
	}()

	stdout := &bytes.Buffer{}
	stderr := &bytes.Buffer{}
	start := time.Now()
	code := run(ctx, []string{"5", "--interval", "2s", "--", "true"}, strings.NewReader(""), stdout, stderr)
	elapsed := time.Since(start)
	if elapsed > time.Second {
		t.Fatalf("cancellation during interval waited too long: %s", elapsed)
	}
	if code == 0 {
		t.Fatalf("expected non-zero exit after cancellation, got 0")
	}
}

func TestRunInvalidArgs(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		args []string
		want string
	}{
		{name: "missing N", args: nil, want: "missing N"},
		{name: "missing command", args: []string{"3"}, want: "missing COMMAND"},
		{name: "non-integer N", args: []string{"nope", "--", "true"}, want: "invalid N"},
		{name: "negative N", args: []string{"-1", "--", "true"}, want: "N must be >= 0"},
		{name: "negative N after flags", args: []string{"-p", "1", "-3", "--", "true"}, want: "N must be >= 0"},
		{name: "zero parallels", args: []string{"1", "-p", "0", "--", "true"}, want: "--parallels must be > 0"},
		{name: "negative parallels", args: []string{"1", "--parallels", "-2", "--", "true"}, want: "--parallels must be > 0"},
		{name: "negative interval", args: []string{"1", "--interval", "-1s", "--", "true"}, want: "--interval must be >= 0"},
		{name: "unknown flag", args: []string{"--foo", "1", "--", "true"}, want: "unknown flag"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			stdout := &bytes.Buffer{}
			stderr := &bytes.Buffer{}
			code := run(context.Background(), tc.args, strings.NewReader(""), stdout, stderr)
			if code != 1 {
				t.Fatalf("exit code = %d, want 1", code)
			}
			if stdout.Len() != 0 {
				t.Fatalf("stdout should be empty, got %q", stdout.String())
			}
			if !strings.Contains(stderr.String(), "ntimes: ") || !strings.Contains(stderr.String(), tc.want) {
				t.Fatalf("stderr = %q, want substring %q", stderr.String(), tc.want)
			}
		})
	}
}

func TestRunHelpAndVersion(t *testing.T) {
	t.Parallel()

	t.Run("help", func(t *testing.T) {
		t.Parallel()
		stdout := &bytes.Buffer{}
		stderr := &bytes.Buffer{}
		code := run(context.Background(), []string{"--help"}, strings.NewReader(""), stdout, stderr)
		if code != 0 {
			t.Fatalf("exit code = %d, stderr = %q", code, stderr.String())
		}
		out := stdout.String()
		for _, want := range []string{"ntimes N [OPTIONS] -- COMMAND", "--parallels", "--interval", "--continue-on-error", "--version", "--help"} {
			if !strings.Contains(out, want) {
				t.Fatalf("help missing %q:\n%s", want, out)
			}
		}
	})

	t.Run("version", func(t *testing.T) {
		stdout := &bytes.Buffer{}
		stderr := &bytes.Buffer{}
		code := run(context.Background(), []string{"-v"}, strings.NewReader(""), stdout, stderr)
		if code != 0 {
			t.Fatalf("exit code = %d, stderr = %q", code, stderr.String())
		}
		if !strings.HasPrefix(stdout.String(), "ntimes v") {
			t.Fatalf("version output = %q", stdout.String())
		}
	})
}

func TestRunCommandNotFound(t *testing.T) {
	t.Parallel()

	stdout := &bytes.Buffer{}
	stderr := &bytes.Buffer{}
	code := run(context.Background(), []string{"1", "--", "ntimes-definitely-missing-command"}, strings.NewReader(""), stdout, stderr)
	if code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "ntimes: ") {
		t.Fatalf("stderr = %q", stderr.String())
	}
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

var _ io.Writer = (*syncBuffer)(nil)
