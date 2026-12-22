# ntimes

Command to execute a command N times.

## Install

```
go install github.com/yuya-takeyama/ntimes@latest
```

## Usage

```
ntimes N [OPTIONS] -- COMMAND
ntimes [OPTIONS] N -- COMMAND
```

```
$ ntimes 3 -- echo foo bar baz
foo bar baz
foo bar baz
foo bar baz
```

### Parallel execution (`-p`, `--parallels`)

```
$ ntimes 10 -p 3 -- sh -c 'echo "Hi!"; sleep 1; echo "Bye"'
```

### Interval between starts (`-i`, `--interval`)

```
$ ntimes 3 --interval 500ms -- echo hi
```

The interval is the wait between starting iterations. Cancellation and fail-fast stop the wait immediately.

### Continue after failures (`--continue-on-error`)

By default, `ntimes` stops at the first command failure, cancels in-flight work, and exits with that command's status.

```
$ ntimes 5 --continue-on-error -- sh -c 'exit 1'
```

With `--continue-on-error`, all N iterations run. If any command fails, `ntimes` exits non-zero after the last iteration.

### Other options

- `-v`, `--version` — show version
- `-h`, `--help` — show help

`N == 0` runs the command zero times and exits 0. Invalid arguments, a negative interval, or `--parallels <= 0` exit 1.

## Author

Yuya Takeyama

## License

The MIT License
