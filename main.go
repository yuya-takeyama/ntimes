package main

import (
	"context"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	os.Exit(mainExit(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func mainExit(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sigCh)

	code := run(ctx, args, stdin, stdout, stderr)
	if sig := receivedSignal(ctx, sigCh); sig != nil {
		return exitCodeForSignal(sig)
	}
	return code
}

func receivedSignal(ctx context.Context, sigCh <-chan os.Signal) os.Signal {
	select {
	case sig := <-sigCh:
		return sig
	default:
	}
	if ctx.Err() == nil {
		return nil
	}
	// NotifyContext can cancel before this goroutine observes sigCh.
	select {
	case sig := <-sigCh:
		return sig
	case <-time.After(100 * time.Millisecond):
		return nil
	}
}

func exitCodeForSignal(sig os.Signal) int {
	switch sig {
	case os.Interrupt:
		return 130
	case syscall.SIGTERM:
		return 143
	}
	if s, ok := sig.(syscall.Signal); ok {
		return 128 + int(s)
	}
	return 1
}
