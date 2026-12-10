# Stand-in programs

## Overview

This package is a test helper. It gives a test small programs that stand in for the ones orca-bots calls, such as `orca`, `gadfly`, `gh` and the harnesses. Each stand-in is an `sh` script in a temporary folder that the test puts on `PATH`. The code is in [standin.go](./standin.go). No code outside a test imports it.

## Interface

- `New(t)` makes the folder and puts it first on `PATH` for the length of the test. Every other program stays reachable. `New` and `Only` also empty `GH_HOST` for the test, so that a value on the machine that runs the tests does not change which host's login orca-bots reads from a stand-in `gh`. A test that needs the variable sets it after the call. [standin.go:New]
- `Only(t, keep...)` makes the folder the whole of `PATH`, so that a program with no stand-in is missing. Each name in `keep` stays reachable through a link to the real program. [standin.go:Only]
- `Add(name, answers...)` writes the stand-in for a program, or gives an existing one more answers. [standin.go:Add]
- `Answer` is what a stand-in does for one call: `When` (the arguments that the call must start with), `Stdout`, `Stderr`, `Status`, and `Run`, which is `sh` text that the stand-in runs with the call's arguments. [standin.go:Answer]
- `Calls(name)` returns the arguments of each call to a program, in the order of the calls. [standin.go:Calls]
- `Path()` returns the folder. `NoAnswer`, 97, is the status of a call that no answer matches. [standin.go:Path] [standin.go:NoAnswer]

## Invariants

- `git` is never stood in for. `Add` fails the test when asked to. A test that needs git runs the real one in a temporary repository. [standin.go:Add]
- For each call, a stand-in takes the first answer that matches and that no earlier call took. When every matching answer was taken, it repeats the last one. So two answers with the same `When` are given in turn. [standin.go:program]
- An empty `When` matches every call. A match is on the leading arguments, and not on the whole list. [standin.go:program]
- A stand-in names `cat`, `mkdir`, `rmdir` and `sh` by full path under `/bin`, because `Only` leaves nothing else on `PATH`. [standin.go:program]
- Calls to one program take turns through a lock folder, so parallel calls are recorded whole and numbered in order. [standin.go:program]
- When `Status` is 0 and `Run` is set, the status of the `Run` text becomes the stand-in's own. [standin.go:program]

## Side Effects

- Changes `PATH` for the test, through `t.Setenv`, so a test that uses it cannot run in parallel with others in its package. [standin.go:New]
- Writes the scripts, the answers and a record of each call under the test's temporary folder, which the test removes. [standin.go:Add]

## Verification

- Run: `mise run check` from the repository root, or `go test ./internal/testutil/standin/`.
