package cli

import (
	"errors"
	"fmt"
	"io"
)

// Kind is why a command did not succeed. Its number is the exit status.
type Kind int

// The three kinds.
const (
	// Refused is a check that failed, an answer of no, or something that the command will not do.
	Refused Kind = 1
	// Usage is wrong arguments.
	Usage Kind = 2
	// Fault is something that broke: a program that is missing, a call that failed.
	Fault Kind = 3
)

// Error is a command's failure. Msg is printed as an `error:` line and Fix, when it has text, as a `fix:` line.
// An Error with no Msg prints nothing: the command has already said what it found.
type Error struct {
	Kind Kind
	Msg  string
	Fix  string
}

func (e *Error) Error() string { return e.Msg }

func refused(msg, fix string) *Error { return &Error{Kind: Refused, Msg: msg, Fix: fix} }
func usage(msg string) *Error        { return &Error{Kind: Usage, Msg: msg} }
func fault(msg, fix string) *Error   { return &Error{Kind: Fault, Msg: msg, Fix: fix} }

// report prints an error's lines on w and returns the exit status. It is the one place that turns an error into
// a status. An error that is not an *Error did not come from a command's own code: cobra made it, for a flag or a
// command that does not exist, so it is a usage error.
func report(w io.Writer, err error) int {
	if err == nil {
		return 0
	}
	var e *Error
	if !errors.As(err, &e) {
		e = usage(err.Error())
	}
	if e.Msg != "" {
		_, _ = fmt.Fprintf(w, "error: %s\n", e.Msg)
		if e.Fix != "" {
			_, _ = fmt.Fprintf(w, "fix: %s\n", e.Fix)
		}
	}
	return int(e.Kind)
}
