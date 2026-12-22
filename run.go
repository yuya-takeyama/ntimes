package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/spf13/pflag"
)

const (
	appName   = "ntimes"
	waitDelay = 3 * time.Second
)

var (
	version   = ""
	gitCommit = ""
)

type config struct {
	n               int
	parallels       int
	interval        time.Duration
	continueOnError bool
	command         string
	args            []string
}

func run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	cfg, code, done := parseCLI(args, stdout, stderr)
	if done {
		return code
	}
	return execute(ctx, cfg, stdin, stdout, stderr)
}

func parseCLI(args []string, stdout, stderr io.Writer) (config, int, bool) {
	fs := pflag.NewFlagSet(appName, pflag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.SortFlags = false
	fs.SetInterspersed(true)

	var (
		cfg         config
		showVersion bool
		showHelp    bool
	)
	fs.IntVarP(&cfg.parallels, "parallels", "p", 1, "parallel degree of execution")
	fs.DurationVarP(&cfg.interval, "interval", "i", 0, "wait between starting iterations")
	fs.BoolVar(&cfg.continueOnError, "continue-on-error", false, "continue remaining iterations after a command fails")
	fs.BoolVarP(&showVersion, "version", "v", false, "show version")
	fs.BoolVarP(&showHelp, "help", "h", false, "show help")

	if err := fs.Parse(protectNegativePositionals(args)); err != nil {
		errorf(stderr, "%s", err.Error())
		return config{}, 1, true
	}
	if showHelp {
		printHelp(stdout, fs)
		return config{}, 0, true
	}
	if showVersion {
		_, _ = fmt.Fprintf(stdout, "%s v%s, build %s\n", appName, version, gitCommit)
		return config{}, 0, true
	}

	rest := restoreNegativePositionals(fs.Args())
	if len(rest) == 0 {
		errorf(stderr, "missing N")
		return config{}, 1, true
	}

	n, err := strconv.Atoi(rest[0])
	if err != nil {
		errorf(stderr, "invalid N %q: must be an integer", rest[0])
		return config{}, 1, true
	}
	if n < 0 {
		errorf(stderr, "N must be >= 0")
		return config{}, 1, true
	}
	if cfg.parallels <= 0 {
		errorf(stderr, "--parallels must be > 0")
		return config{}, 1, true
	}
	if cfg.interval < 0 {
		errorf(stderr, "--interval must be >= 0")
		return config{}, 1, true
	}
	if len(rest) < 2 {
		errorf(stderr, "missing COMMAND")
		return config{}, 1, true
	}

	cfg.n = n
	cfg.command = rest[1]
	cfg.args = append([]string(nil), rest[2:]...)
	return cfg, 0, false
}

const negativePositionalPrefix = "ntimesneg:"

func protectNegativePositionals(args []string) []string {
	out := make([]string, 0, len(args))
	needValue := false
	for i, arg := range args {
		if arg == "--" {
			out = append(out, args[i:]...)
			break
		}
		if needValue {
			out = append(out, arg)
			needValue = false
			continue
		}
		if takesFlagValue(arg) {
			out = append(out, arg)
			needValue = !strings.Contains(arg, "=")
			continue
		}
		if isNegativeInt(arg) {
			out = append(out, negativePositionalPrefix+arg)
			continue
		}
		out = append(out, arg)
	}
	return out
}

func restoreNegativePositionals(args []string) []string {
	out := make([]string, len(args))
	for i, arg := range args {
		out[i] = strings.TrimPrefix(arg, negativePositionalPrefix)
	}
	return out
}

func takesFlagValue(arg string) bool {
	switch {
	case arg == "-p" || arg == "--parallels" || strings.HasPrefix(arg, "--parallels="):
		return true
	case arg == "-i" || arg == "--interval" || strings.HasPrefix(arg, "--interval="):
		return true
	case strings.HasPrefix(arg, "-p") && len(arg) > 2:
		return true
	case strings.HasPrefix(arg, "-i") && len(arg) > 2:
		return true
	default:
		return false
	}
}

func isNegativeInt(arg string) bool {
	if len(arg) < 2 || arg[0] != '-' {
		return false
	}
	for _, r := range arg[1:] {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func printHelp(w io.Writer, fs *pflag.FlagSet) {
	_, _ = fmt.Fprintf(w, `Usage:
  ntimes N [OPTIONS] -- COMMAND
  ntimes [OPTIONS] N -- COMMAND

Execute COMMAND N times.

Options:
%s`, fs.FlagUsages())
}

type runState struct {
	mu              sync.Mutex
	failed          bool
	failCode        int
	continueOnError bool
	cancel          context.CancelFunc
}

func execute(ctx context.Context, cfg config, stdin io.Reader, stdout, stderr io.Writer) int {
	if cfg.n == 0 {
		return 0
	}

	stdin = lockReader(stdin)
	stdout = lockWriter(stdout)
	stderr = lockWriter(stderr)

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	state := &runState{continueOnError: cfg.continueOnError, cancel: cancel}
	sem := make(chan struct{}, cfg.parallels)
	var wg sync.WaitGroup

	for i := range cfg.n {
		if !readyToStart(ctx, i, cfg.interval) {
			break
		}
		if !acquireSlot(ctx, sem) {
			break
		}

		wg.Go(func() {
			defer func() { <-sem }()
			code, err := runCommand(ctx, cfg.command, cfg.args, stdin, stdout, stderr)
			state.finishCommand(ctx, stderr, code, err)
		})
	}

	wg.Wait()
	return state.exitCode(ctx)
}

func readyToStart(ctx context.Context, i int, interval time.Duration) bool {
	if ctx.Err() != nil {
		return false
	}
	if i == 0 || interval <= 0 {
		return true
	}
	return waitInterval(ctx, interval) == nil
}

func acquireSlot(ctx context.Context, sem chan struct{}) bool {
	select {
	case <-ctx.Done():
		return false
	case sem <- struct{}{}:
		return true
	}
}

func (s *runState) finishCommand(ctx context.Context, stderr io.Writer, code int, err error) {
	if err == nil && code == 0 {
		return
	}
	if shouldReportStartError(ctx, err) {
		errorf(stderr, "%s", err.Error())
	}
	s.recordFailure(code)
}

func shouldReportStartError(ctx context.Context, err error) bool {
	if err == nil || ctx.Err() != nil {
		return false
	}
	_, isExit := errors.AsType[*exec.ExitError](err)
	return !isExit
}

func (s *runState) recordFailure(code int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.failed {
		s.failed = true
		s.failCode = normalizeExitCode(code)
	}
	if !s.continueOnError {
		s.cancel()
	}
}

func (s *runState) exitCode(ctx context.Context) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failed {
		return s.failCode
	}
	if ctx.Err() != nil {
		return 1
	}
	return 0
}

func normalizeExitCode(code int) int {
	if code <= 0 {
		return 1
	}
	return code
}

func waitInterval(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func runCommand(ctx context.Context, name string, args []string, stdin io.Reader, stdout, stderr io.Writer) (int, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdin = stdin
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.WaitDelay = waitDelay
	prepareCommand(cmd)
	cmd.Cancel = func() error {
		return cancelProcess(cmd)
	}

	err := cmd.Run()
	if err == nil {
		return 0, nil
	}

	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
		return exitErr.ExitCode(), err
	}
	return 1, err
}

func errorf(stderr io.Writer, format string, args ...any) {
	_, _ = fmt.Fprintf(stderr, appName+": "+format+"\n", args...)
}

type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func lockWriter(w io.Writer) io.Writer {
	if w == nil {
		return nil
	}
	return &lockedWriter{w: w}
}

func (w *lockedWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.w.Write(p)
}

type lockedReader struct {
	mu sync.Mutex
	r  io.Reader
}

func lockReader(r io.Reader) io.Reader {
	if r == nil {
		return nil
	}
	return &lockedReader{r: r}
}

func (r *lockedReader) Read(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.r.Read(p)
}
