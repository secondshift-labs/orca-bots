# orca-bots entry point

## Overview

This folder holds the entry point of the `orca-bots` binary, in [main.go](./main.go). It holds no logic, so that every command is tested through `internal/cli`.

## Interface

- `main` calls `cli.Execute` with `cli.Process()` and the arguments after the program's name, and exits with the status that comes back. [main.go:main]
- [internal/cli](../../internal/cli/EGM.md) gives the commands and the exit statuses.

## Invariants

- No code is added here. A new command goes in `internal/cli`, where a test can run it. [main.go:main]
- The binary carries Go's zone data, `time/tzdata`, so that the times of Orca's runs that a precheck and `status` read are the same instant on a machine that has no zone files. [main.go:main]

## Side Effects

- It ends the process with `os.Exit`. Everything else that a run does comes from the command. [main.go:main]

## Verification

- Run: `mise run check` from the repository root. `go vet` and `golangci-lint` read this file, and it has no test of its own.
- `mise run build` writes `dist/orca-bots`, and `dist/orca-bots --version` prints the version that the build stamped.
