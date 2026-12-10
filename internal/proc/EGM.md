# Process runner

## Overview

This package starts child processes. It is the one package in orca-bots that does, and it starts a program from a list of arguments. It never hands a command line to a shell: an automation's prompt, a bot's name and a folder from the settings are text that a person chose, and a shell would read them as part of a command. The code is in [proc.go](./proc.go).

## Interface

- `Cmd` names one child: `Name`, `Args`, `Dir`, `Env` and `Limit`. [proc.go:Cmd]
- `Runner` is the interface that the other packages take. `OS` is the implementation that starts real processes. A test can supply another. [proc.go:Runner] [proc.go:OS]
- `LookPath(name)` returns the program's path, or an error that wraps `ErrNotFound`. [proc.go:LookPath]
- `Capture(ctx, cmd)` runs the child to its end with no input and returns its stdout, its stderr and its exit status. A status other than 0 is an answer and not an error. The error wraps `ErrNotFound` for a missing program, `ErrTimeout` for a child that was stopped at its limit or at the caller's earlier deadline, with the time that it had, to a tenth of a second, and `ErrOutput` for a child that was stopped because it printed more than `MaxOutput` bytes on stdout or on stderr. `Limit` of zero means `DefaultLimit`, 30 seconds, and `MaxOutput` of zero means no limit. With `ErrFile` and no `MaxOutput`, the child's stderr is a file with no name, of which `Capture` reads the first 1 MiB when the child has ended. [proc.go:Capture] [proc.go:DefaultLimit] [proc.go:capped] [proc_test.go:TestATimeoutSaysTheTimeThatPassed]
- `Pass(ctx, cmd)` runs the child with this process's stdin, stdout and stderr and returns its status. A child that a signal ended gives 128 and the signal's number, as a shell does, so 130 for an interrupt. [proc.go:Pass] [proc_test.go:TestPassGivesAChildThatASignalEndedAStatus]
- `Detach(cmd, logPath)` starts the child in its own session, with stdout and stderr added to the log file, and returns at once. [proc.go:Detach]
- **Environment.** `Capture` and `Pass` add `Env` to this process's environment. `Detach` uses `Env` as the whole environment when it is not nil, and this process's environment when it is. [proc.go:Capture] [proc.go:Detach]

## Invariants

- No function takes a command line as one string. [proc.go:Cmd]
- A captured child leads its own process group, and the stop at the limit kills the whole group, so that a process that the child started ends with it. [proc.go:Capture]
- A child of `Pass` stays in this process's group. A child that reads the terminal from a background group would be stopped by the terminal. [proc.go:Pass]
- While a child of `Pass` runs, this process takes no interrupt and no quit signal: the terminal sends them to the child too, and this process waits for the child and gives its status. [proc.go:Pass] [proc_test.go:TestPassWaitsForAChildThatAnInterruptDidNotEnd]
- `Capture` holds a child's output in memory. No caller of orca-bots sets `MaxOutput` yet: the programs that it starts, `orca`, `gadfly`, `gh`, `git` and the harnesses, end on their own. A caller of a program that could print without end sets it. [proc.go:Capture] [proc_test.go:TestCaptureStopsAChildThatPrintsMoreThanItMay]
- **`ErrFile` is for a program that can die with more to say than a pipe takes.** A program of Node writes its last words without waiting, and what is past a pipe's 64 KB is lost. The harnesses' commands ask for it: Claude Code, Codex and Pi are such programs. The file is made in the folder for temporary files, and its name is removed at once, so that an orca-bots that a signal ends leaves nothing behind. `Capture` keeps the first 1 MiB of it. Where the file cannot be made, as in a sandbox, the child gets a pipe. A command with `MaxOutput` gets a pipe too: a file would take what a child prints without end, and the stop at `MaxOutput` is what ends such a child. [proc.go:Capture] [proc.go:errFileMax] [proc_test.go:TestCaptureGivesTheChildAFileForItsStderrWhereTheCommandAsks]
- A captured child that a signal ended is an error, and not a status. [proc.go:exitStatus]
- The package uses `syscall` calls that exist on macOS and Linux only. The binary is built for those two.

## Side Effects

- Starts processes, and kills a captured child's process group at its limit. With `ErrFile` and no `MaxOutput`, `Capture` makes a file in the folder for temporary files and removes its name at once. [proc.go:Capture]
- `Detach` creates the log file when it is missing, with mode `0600`, and leaves a process running after the call returns. [proc.go:Detach]

## Verification

- Run: `mise run check` from the repository root, or `go test ./internal/proc/`.
- The tests start `sh`. They cover a child stopped past its limit, a child stopped because it printed too much, a child that an interrupt did not end, hostile arguments that reach a child whole, and a detached child that outlives the call.
