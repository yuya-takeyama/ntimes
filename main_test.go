package main

import (
	"bytes"
	"errors"
	"os/exec"
	"reflect"
	"strings"
	"testing"
)

func TestSerial(t *testing.T) {
	cmd := exec.Command("go", "run", "main.go", "2", "--", "sh", "-c", `echo "Hi!"; sleep 1; echo "Bye"`)
	stdout := &bytes.Buffer{}
	stderr := &bytes.Buffer{}
	cmd.Stdout = stdout
	cmd.Stderr = stderr

	expected := "Hi!\nBye\nHi!\nBye\n"
	if err := cmd.Run(); err != nil {
		t.Errorf("failed: %v", err)
	}

	if stdout.String() != expected {
		t.Errorf("stdout doesn't match\nExpected:\n%s\nActual:\n%s", expected, stdout.String())
	}
}

func TestParseCommandArgs(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		wantN    int
		wantCmd  string
		wantArgs []string
		wantErr  string
	}{
		{name: "missing arguments", wantErr: "expected N and COMMAND"},
		{name: "missing command", args: []string{"2"}, wantErr: "expected N and COMMAND"},
		{name: "invalid repeat count", args: []string{"many", "echo"}, wantErr: `invalid repeat count "many"`},
		{name: "valid command", args: []string{"2", "echo", "hello"}, wantN: 2, wantCmd: "echo", wantArgs: []string{"hello"}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			gotN, gotCmd, gotArgs, err := parseCommandArgs(test.args)
			if test.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), test.wantErr) {
					t.Fatalf("parseCommandArgs() error = %v, want containing %q", err, test.wantErr)
				}
				return
			}

			if err != nil {
				t.Fatalf("parseCommandArgs() error = %v", err)
			}
			if gotN != test.wantN || gotCmd != test.wantCmd || !reflect.DeepEqual(gotArgs, test.wantArgs) {
				t.Fatalf("parseCommandArgs() = (%d, %q, %v), want (%d, %q, %v)", gotN, gotCmd, gotArgs, test.wantN, test.wantCmd, test.wantArgs)
			}
		})
	}
}
func TestParallel(t *testing.T) {
	cmd := exec.Command("go", "run", "main.go", "-p", "2", "2", "--", "sh", "-c", `echo "Hi!"; sleep 1; echo "Bye"`)
	stdout := &bytes.Buffer{}
	stderr := &bytes.Buffer{}
	cmd.Stdout = stdout
	cmd.Stderr = stderr

	expected := "Hi!\nHi!\nBye\nBye\n"
	if err := cmd.Run(); err != nil {
		t.Errorf("failed: %v", err)
	}

	if stdout.String() != expected {
		t.Errorf("stdout doesn't match\nExpected:\n%s\nActual:\n%s", expected, stdout.String())
	}
}

func TestVersion(t *testing.T) {
	cmd := exec.Command("go", "run", "-ldflags", "-X main.version=1.2.3 -X main.gitCommit=deadbeef", "main.go", "--version")
	stdout := &bytes.Buffer{}
	stderr := &bytes.Buffer{}
	cmd.Stdout = stdout
	cmd.Stderr = stderr

	expected := "ntimes v1.2.3, build deadbeef\n"
	if err := cmd.Run(); err != nil {
		t.Errorf("failed: %v", err)
	}

	if stdout.String() != expected {
		t.Errorf("stdout doesn't match\nExpected:\n%s\nActual:\n%s", expected, stdout.String())
	}
}

func TestHelp(t *testing.T) {
	cmd := exec.Command("go", "run", "main.go", "--help")
	stdout := &bytes.Buffer{}
	stderr := &bytes.Buffer{}
	cmd.Stdout = stdout
	cmd.Stderr = stderr

	expected := `Usage:
  ntimes N [OPTIONS] -- COMMAND

Application Options:
  -p, --parallels= Parallel degree of execution (default: 1)
  -v, --version    Show version

Help Options:
  -h, --help       Show this help message
`
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			t.Errorf("failed: %v", err)
		}
	}

	if stdout.String() != "" {
		t.Errorf("stdout should be empty")
	}

	if stderr.String() != expected {
		t.Errorf("stderr doesn't match\nExpected: \n%s\nActual:\n%s", expected, stderr.String())
	}
}

func TestUnknownOption(t *testing.T) {
	cmd := exec.Command("go", "run", "main.go", "--foo")
	stdout := &bytes.Buffer{}
	stderr := &bytes.Buffer{}
	cmd.Stdout = stdout
	cmd.Stderr = stderr

	expected := "ntimes: flag parse error: unknown flag `foo'\nexit status 1\n"
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			t.Errorf("failed: %v", err)
		}
	}

	if stdout.String() != "" {
		t.Errorf("stdout should be empty")
	}

	if stderr.String() != expected {
		t.Errorf("stderr doesn't match\nExpected: \n%s\nActual:\n%s", expected, stderr.String())
	}
}
