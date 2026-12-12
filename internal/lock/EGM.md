# The update's lock

## Overview

This package is a lock of one file, which lets one process at a time do a step. It is gadfly's lock, with the same text in the file. The code is in [lock.go](./lock.go). Its one caller is `internal/update`, which takes two locks in orca-bots' state folder: `install.lock`, so that one update installs a binary or a plugin at a time, and `update.lock`, so that one command at a time looks for a newer release. [../update/install.go:installLock] [../update/auto.go:lookLock]

## Interface

- `Take(path, options)` takes the lock and returns a `*Lock`. It creates the lock's folder when that is missing. [lock.go:Take]
- `Lock.Mine()` reports whether the lock's file still holds this process's id, which it does not after a takeover. `Clear(path)` removes a lock's file that cannot be read as a holder, through the takeover's folder, and leaves a file that holds a lock by then. [lock.go:Mine] [lock.go:Clear] [lock_test.go:TestMineSaysWhetherTheLockIsStillThisProcesss] [lock_test.go:TestClearRemovesAFileThatHoldsNoLockAndLeavesALock]
- `Wait(ctx, path, limit, every, options)` calls `Take`, and tries again every `every` while a live process holds the lock, until `limit` has passed or the context ends. It then returns the `*Held` of the last try. [lock.go:Wait]
- `(*Lock).Release()` removes the lock. [lock.go:Release]
- **Errors.** `*Held` says that a live process holds the lock, with its path, process id and start time. `*Busy` says that the lock could not be taken for another reason, with a `Fix` for a person when one exists. Any other error is a fault of the file system. [lock.go:Held] [lock.go:Busy]
- `Options{Pid, Now, Alive, Log}` replaces what the package reads from the process. The zero value is the real process: `os.Getpid`, `time.Now`, and a signal 0 to test whether a process runs. `Running(pid)` is that test, for a caller whose own `Alive` adds a condition to it. [lock.go:Options] [lock.go:pidAlive] [lock.go:Running]

## Invariants

- **The file's text is gadfly's.** One line of JSON, `{"pid":N,"started_at":"<time>"}`, with the time in UTC with milliseconds. [lock.go:Take] [lock_test.go:TestTakeWritesWhatTheScriptWrites]
- **The file is written whole, and then linked to its name.** The link fails when the name is taken, so two processes that take the lock at once cannot both get it, and one that reads the lock meanwhile, as `Clear` does, never finds it empty. A file system that refuses a hard link gets the lock created exclusively and then written, as before, and a taker that finds no whole holder reads it again for a moment. [lock.go:Take] [lock.go:create] [lock.go:createInPlace] [lock_test.go:TestALockIsNeverSeenEmpty]
- **A lock whose holder no longer runs is taken over.** The lock was left by a crash. The takeover goes through a folder beside the lock, `<lock>.takeover`, which admits one process, so that a second process cannot remove the first one's new lock. `Options.Log` gets one line that names the old holder. [lock.go:takeOver] [lock_test.go:TestOneProcessTakesOverAtATime]
- **A takeover reads the lock again inside that folder.** When the file now holds another process id, another process took the lock meanwhile, and the file stays. [lock.go:takeOver] [lock_test.go:TestATakeoverLeavesALockThatAnotherProcessTookMeanwhile]
- A process that this one may not signal still counts as running. [lock.go:pidAlive]
- A lock file that cannot be read as JSON is not taken. The error is a `*Busy` whose fix names the file to delete. [lock.go:Take] [lock_test.go:TestAnUnreadableLockIsNotTaken]
- `Take` tries twice and no more. A process that loses the file to another after a takeover gets a `*Busy`. [lock.go:Take]
- **A process releases only its own lock.** `Release` leaves a file that holds another process id, which is what a takeover from a hung process leaves. [lock.go:Release] [lock_test.go:TestReleaseLeavesALockThatWasTakenOver]
- `Wait` returns at once for any error other than `*Held`. [lock.go:Wait]

## Side Effects

- Creates the lock's folder with mode `0755`, and the lock file with mode `0644`. Creates and removes the takeover folder. Removes the lock file on a takeover and on `Release`. [lock.go:Take] [lock.go:takeOver]
- Sends signal 0 to the holder's process id, which tests for the process and delivers nothing. [lock.go:pidAlive]
- Starts no process and calls nothing on the network.

## Verification

- Run: `mise run check` from the repository root, or `go test ./internal/lock/`.
- Each test takes a lock in its own temporary folder. No test touches the lock of the person who runs it.
