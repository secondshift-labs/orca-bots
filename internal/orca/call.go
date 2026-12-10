package orca

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/secondshift-labs/orca-bots/internal/proc"
)

// Answer is what one Orca command answered, read as the batch commands read it: the result, or the reason that
// there is none, in Orca's own words where Orca gave any.
type Answer struct {
	// Result is the `result` of Orca's answer. It is nil when Error has text.
	Result json.RawMessage
	// Error says why the call has no result. It is empty for a call that has one.
	Error string
	// Code is Orca's code for a refusal, such as selector_not_found. It is empty for any other failure.
	Code string
	// TimedOut reports that the call ran past its limit. A caller words that message itself, because it names the
	// limit and the variable that raises it.
	TimedOut bool
}

// Flag is one flag of a call, with its value where it takes one.
type Flag struct {
	name  string
	value string
	bare  bool
}

// With is a flag that takes a value: --name value.
func With(name, value string) Flag { return Flag{name: name, value: value} }

// On is a flag that takes none: --name.
func On(name string) Flag { return Flag{name: name, bare: true} }

// Call runs one Orca command with --json and a time limit. The command is one of Uses, by its name there, such
// as "automations list", and each flag is one that the entry lists.
//
// A call that the table does not hold is refused before Orca is asked. So the table cannot fall behind the code,
// and `orca-bots doctor` can tell when an update of Orca took away a command or a flag that orca-bots uses.
//
// The answer is read as the batch scripts read it. Orca prints JSON for a refusal too, so a status other than 0
// with JSON on stdout is a refusal with Orca's message, and not a failure of the call.
func (c Client) Call(ctx context.Context, limit time.Duration, command string, flags ...Flag) Answer {
	use, known := find(command)
	if !known {
		return Answer{Error: "orca-bots' table of Orca commands does not hold `orca " + command + "`"}
	}
	for _, f := range flags {
		if !contains(use.Flags, f.name) {
			return Answer{Error: "orca-bots' table of Orca commands does not hold `orca " + command + " --" + f.name + "`"}
		}
	}
	args := Args(command, flags...)
	res, err := c.Run.Capture(ctx, proc.Cmd{Name: "orca", Args: append(args, "--json"), Limit: limit})
	if errors.Is(err, proc.ErrTimeout) {
		return Answer{TimedOut: true, Error: "orca " + strings.Join(args, " ") + " did not answer in time"}
	}
	if err != nil {
		return Answer{Error: err.Error()}
	}
	out := strings.TrimSpace(string(res.Stdout))
	if res.Status != 0 && out == "" {
		detail := strings.TrimSpace(string(res.Stderr))
		if detail == "" {
			detail = "orca " + strings.Join(args, " ") + " exited with status " + itoa(res.Status)
		}
		return Answer{Error: detail}
	}
	var parsed struct {
		OK     *bool           `json:"ok"`
		Result json.RawMessage `json:"result"`
		Error  json.RawMessage `json:"error"`
	}
	if err := json.Unmarshal([]byte(out), &parsed); err != nil {
		return Answer{Error: "unparseable JSON (" + err.Error() + ")"}
	}
	if parsed.OK != nil && !*parsed.OK {
		// The message, where the error is an object that has one. Any other shape is reported whole.
		var refusal struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		}
		if json.Unmarshal(parsed.Error, &refusal) == nil && refusal.Message != "" {
			return Answer{Error: refusal.Message, Code: refusal.Code}
		}
		return Answer{Error: out, Code: refusal.Code}
	}
	return Answer{Result: parsed.Result}
}

// Args returns a call's arguments as Call sends them, without the --json that it adds: the command's words, and
// each flag with its value after it. A caller's message names a call with these.
func Args(command string, flags ...Flag) []string {
	args := strings.Fields(command)
	for _, f := range flags {
		args = append(args, "--"+f.name)
		if !f.bare {
			args = append(args, f.value)
		}
	}
	return args
}

func find(command string) (Use, bool) {
	for _, u := range Uses {
		if u.Command == command {
			return u, true
		}
	}
	return Use{}, false
}

func contains(list []string, s string) bool {
	for _, item := range list {
		if item == s {
			return true
		}
	}
	return false
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}
