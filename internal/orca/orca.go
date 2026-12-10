// Package orca holds every call that orca-bots makes to Orca's command-line program.
package orca

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/secondshift-labs/orca-bots/internal/proc"
)

// Client makes orca calls through a Runner.
type Client struct {
	Run proc.Runner
}

// Status is what `orca status --json` says about the application and its runtime.
type Status struct {
	AppRunning bool
	// Reachable says that the runtime answers calls, which every other Orca command needs.
	Reachable bool
	State     string
}

// Status reads `orca status --json`.
func (c Client) Status(ctx context.Context) (Status, error) {
	var answer struct {
		Result *struct {
			App *struct {
				Running *bool `json:"running"`
			} `json:"app"`
			Runtime *struct {
				State     string `json:"state"`
				Reachable *bool  `json:"reachable"`
			} `json:"runtime"`
		} `json:"result"`
	}
	if err := c.call(ctx, &answer, "status"); err != nil {
		return Status{}, err
	}
	switch {
	case answer.Result == nil:
		return Status{}, missing("status", "result")
	case answer.Result.Runtime == nil:
		return Status{}, missing("status", "result.runtime")
	case answer.Result.Runtime.Reachable == nil:
		return Status{}, missing("status", "result.runtime.reachable")
	}
	s := Status{Reachable: *answer.Result.Runtime.Reachable, State: answer.Result.Runtime.State}
	if app := answer.Result.App; app != nil && app.Running != nil {
		s.AppRunning = *app.Running
	}
	return s, nil
}

// Schema is Orca's own list of its commands, which `orca agent-context --json` prints.
type Schema struct {
	Commands []Command
}

// Command is one entry of the schema. Command holds the full name, such as "automations create".
type Command struct {
	Command string   `json:"command"`
	Flags   []string `json:"flags"`
}

// AgentContext reads `orca agent-context --json`. Orca answers it without a running application.
func (c Client) AgentContext(ctx context.Context) (Schema, error) {
	var answer struct {
		Commands *[]Command `json:"commands"`
	}
	// This command prints the schema itself, with no result wrapper.
	if err := c.call(ctx, &answer, "agent-context"); err != nil {
		return Schema{}, err
	}
	if answer.Commands == nil {
		return Schema{}, missing("agent-context", "commands")
	}
	return Schema{Commands: *answer.Commands}, nil
}

// Refusal is Orca's own answer that it would not, or could not, do what was asked: an object with ok false and
// an error. A runtime that is not ready answers this way.
type Refusal struct {
	// Command is the Orca command, such as "status".
	Command string
	Code    string
	Message string
}

func (r *Refusal) Error() string { return "orca " + r.Command + " refused: " + r.Message }

// call runs one orca command with --json and decodes what it printed. Orca prints JSON for a refusal too, so the
// exit status alone is not an error when the output decodes. A refusal is returned as a *Refusal, with Orca's
// message, and is never read as an answer that lacks a field.
func (c Client) call(ctx context.Context, into any, args ...string) error {
	name := "orca " + strings.Join(args, " ")
	res, err := c.Run.Capture(ctx, proc.Cmd{Name: "orca", Args: append(args, "--json")})
	if err != nil {
		return err
	}
	if err := json.Unmarshal(res.Stdout, into); err != nil {
		detail := strings.TrimSpace(string(res.Stderr))
		if detail == "" {
			detail = err.Error()
		}
		return fmt.Errorf("%s exited with status %d and printed no JSON: %s", name, res.Status, firstLine(detail))
	}
	var envelope struct {
		OK    *bool `json:"ok"`
		Error *struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	// The output decoded once already, so this cannot fail on its syntax. A shape that does not fit, such as
	// an error that is text, leaves the fields empty.
	_ = json.Unmarshal(res.Stdout, &envelope)
	if envelope.OK != nil && !*envelope.OK {
		refusal := &Refusal{Command: strings.Join(args, " "), Message: "Orca gave no reason"}
		if envelope.Error != nil {
			refusal.Code = envelope.Error.Code
			if envelope.Error.Message != "" {
				refusal.Message = firstLine(envelope.Error.Message)
			}
		}
		return refusal
	}
	return nil
}

func missing(command, field string) error {
	return fmt.Errorf("the answer of orca %s has no field %s", command, field)
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}
