package cli

import (
	"bytes"
	"fmt"
	"io"
	"strings"

	"github.com/secondshift-labs/orca-bots/internal/style"
)

// A command's text is the same with and without color. Color is added to whole lines after the command wrote
// them, and only when the output is a terminal that has color. An agent, a script and a pipe get plain text.

// styleFor builds the styles for one output of this process. isTerminal is the test for that output, and nil
// means that it is not a terminal.
func (d Deps) styleFor(isTerminal func() bool) style.Style {
	return style.New(isTerminal != nil && isTerminal(), d.LookupEnv)
}

// warn prints a `warning:` line on stderr, with its label colored when stderr has color.
func (d Deps) warn(format string, args ...any) {
	stderr, flush := painted(d.Stderr, d.styleFor(d.StderrIsTerminal), paintLabel)
	_, _ = fmt.Fprintf(stderr, "warning: "+format+"\n", args...)
	flush()
}

// fix prints a `fix:` line on stderr, for the warning before it.
func (d Deps) fix(text string) {
	stderr, flush := painted(d.Stderr, d.styleFor(d.StderrIsTerminal), paintLabel)
	_, _ = fmt.Fprintf(stderr, "fix: %s\n", text)
	flush()
}

// painted returns a writer that colors each whole line with paint before it reaches w, and a function that
// writes out a last line that had no end. With color off it returns w itself.
func painted(w io.Writer, st style.Style, paint func(st style.Style, line string) string) (io.Writer, func()) {
	if !st.Color {
		return w, func() {}
	}
	p := &lineWriter{w: w, paint: func(line string) string { return paint(st, line) }}
	return p, p.flush
}

type lineWriter struct {
	w     io.Writer
	paint func(string) string
	rest  []byte
}

func (l *lineWriter) Write(b []byte) (int, error) {
	l.rest = append(l.rest, b...)
	for {
		i := bytes.IndexByte(l.rest, '\n')
		if i < 0 {
			return len(b), nil
		}
		line := l.paint(string(l.rest[:i])) + "\n"
		l.rest = l.rest[i+1:]
		if _, err := io.WriteString(l.w, line); err != nil {
			return len(b), err
		}
	}
}

func (l *lineWriter) flush() {
	if len(l.rest) > 0 {
		_, _ = io.WriteString(l.w, l.paint(string(l.rest)))
		l.rest = nil
	}
}

// paintLabel colors the label of an "error:", a "fix:" or a "warning:" line, and leaves any other line as it is.
func paintLabel(st style.Style, line string) string {
	for label, role := range map[string]int{"error:": 0, "fix:": 1, "warning:": 2} {
		rest, ok := strings.CutPrefix(line, label)
		if !ok {
			continue
		}
		switch role {
		case 0:
			return st.Paint(st.Bad.Bold(true), label) + rest
		case 1:
			return st.Paint(st.Accent.Bold(true), label) + rest
		default:
			return st.Paint(st.Warn, label) + rest
		}
	}
	return line
}

// paintDoctor colors the first word of a row of `orca-bots doctor`, and the labels of a gap's two lines.
func paintDoctor(st style.Style, line string) string {
	word, rest, ok := strings.Cut(line, " ")
	if !ok {
		return paintLabel(st, line)
	}
	switch word {
	case "ok":
		return st.Paint(st.Good, word) + " " + rest
	case "gap":
		return st.Paint(st.Bad.Bold(true), word) + " " + rest
	case "skip", "note":
		return st.Paint(st.Dim, word+" "+rest)
	}
	return paintLabel(st, line)
}

// paintSettings dims a row of `orca-bots settings` whose value is the built-in one, so that what the file or a
// bot's defaults set stands out, and colors the source of the others.
func paintSettings(st style.Style, line string) string {
	i := strings.LastIndex(line, "  ")
	if i < 0 {
		return line
	}
	switch body, source := line[:i+2], line[i+2:]; source {
	case "built-in":
		return st.Paint(st.Dim, line)
	case "file":
		return body + st.Paint(st.Good, source)
	default:
		return body + st.Paint(st.Accent, source)
	}
}
