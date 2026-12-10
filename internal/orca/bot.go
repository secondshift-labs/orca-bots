package orca

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"
)

// The calls that the bot commands make: the bots of this machine, the projects that Orca tracks, and a bot's
// automations with their runs. Each goes through Call, so each command and flag is in Uses.

// Bot is one bot of this machine, as `orca bot list` gives it.
type Bot struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Paused bool   `json:"paused"`
}

// Repo is one project that Orca tracks, as `orca repo list` gives it. DisplayName is the project's name in
// Orca, and Path its folder, which has no text for a project on another host.
type Repo struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
	Path        string `json:"path"`
}

// Automation is one automation, as `orca automations list` gives it. BotID has no text for an automation
// that no bot runs. Schedule is what Orca keeps in `rrule`: the five cron fields that the automation was
// made with, or a rule of another form.
type Automation struct {
	ID      string
	Name    string
	BotID   string
	Enabled bool
	Prompt  string
	// Precheck is the precheck's command, and PrecheckSeconds its time limit. An automation with no
	// precheck has neither.
	Precheck        string
	PrecheckSeconds int
	Schedule        string
}

// Run is one run of an automation. Status is Orca's word for how it ended, and SkippedPrecheck is the word
// for a run that the precheck stopped.
type Run struct {
	Status string `json:"status"`
	Error  string `json:"error"`
}

// SkippedPrecheck is the status of a run that the automation's precheck stopped before any agent started.
const SkippedPrecheck = "skipped_precheck"

// NewAutomation is an automation to create for a bot.
type NewAutomation struct {
	// Bot is the bot's name, and Name the automation's.
	Bot, Name string
	Prompt    string
	// Schedule holds the five cron fields.
	Schedule string
	// Precheck is the command that decides whether a scheduled run starts, and PrecheckSeconds the time
	// that Orca gives it.
	Precheck        string
	PrecheckSeconds int
}

// CallError is a call to Orca that gave no result: the arguments, and Orca's reason in its own words.
type CallError struct {
	Args   []string
	Reason string
	// Missing says that the orca program is not on PATH, or that its runtime does not answer.
	Missing bool
	// Unknown says that this Orca does not know the command: it is older than the command.
	Unknown bool
}

func (e *CallError) Error() string {
	return "orca " + strings.Join(e.Args, " ") + " failed: " + e.Reason
}

// result runs one command and reads its result into a value.
func (c Client) result(ctx context.Context, limit time.Duration, into any, command string, flags ...Flag) error {
	answer := c.Call(ctx, limit, command, flags...)
	if answer.Error != "" {
		return &CallError{Args: Args(command, flags...), Reason: answer.Error,
			Missing: strings.Contains(answer.Error, "program not found") || answer.Code == "runtime_unavailable",
			// Orca answers a command that it does not have with this code and these words.
			Unknown: answer.Code == "invalid_argument" && strings.HasPrefix(answer.Error, "Unknown command")}
	}
	if into == nil {
		return nil
	}
	if err := json.Unmarshal(answer.Result, into); err != nil {
		return &CallError{Args: Args(command, flags...), Reason: "its answer cannot be read (" + err.Error() + ")"}
	}
	return nil
}

// Bots lists the bots of this machine.
func (c Client) Bots(ctx context.Context, limit time.Duration) ([]Bot, error) {
	var answer struct {
		Bots *[]Bot `json:"bots"`
	}
	if err := c.result(ctx, limit, &answer, "bot list"); err != nil {
		return nil, err
	}
	if answer.Bots == nil {
		return nil, missing("bot list", "result.bots")
	}
	return *answer.Bots, nil
}

// Repos lists the projects that Orca tracks.
func (c Client) Repos(ctx context.Context, limit time.Duration) ([]Repo, error) {
	var answer struct {
		Repos *[]Repo `json:"repos"`
	}
	if err := c.result(ctx, limit, &answer, "repo list"); err != nil {
		return nil, err
	}
	if answer.Repos == nil {
		return nil, missing("repo list", "result.repos")
	}
	return *answer.Repos, nil
}

// AddRepo adds a folder to Orca as a project, and returns the project. A folder that Orca already tracks
// gives the project that it is.
func (c Client) AddRepo(ctx context.Context, limit time.Duration, path string) (Repo, error) {
	var answer struct {
		Repo *Repo `json:"repo"`
	}
	if err := c.result(ctx, limit, &answer, "repo add", With("path", path)); err != nil {
		return Repo{}, err
	}
	if answer.Repo == nil || answer.Repo.ID == "" {
		return Repo{}, missing("repo add", "result.repo.id")
	}
	return *answer.Repo, nil
}

// automation is an automation as Orca writes it.
type automation struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Prompt   string `json:"prompt"`
	Enabled  bool   `json:"enabled"`
	Schedule string `json:"rrule"`
	Bot      *struct {
		BotID string `json:"botId"`
	} `json:"bot"`
	Precheck *struct {
		Command        string  `json:"command"`
		TimeoutSeconds float64 `json:"timeoutSeconds"`
	} `json:"precheck"`
}

func (a automation) read() Automation {
	out := Automation{ID: a.ID, Name: a.Name, Enabled: a.Enabled, Prompt: a.Prompt, Schedule: a.Schedule}
	if a.Bot != nil {
		out.BotID = a.Bot.BotID
	}
	if a.Precheck != nil {
		out.Precheck, out.PrecheckSeconds = a.Precheck.Command, int(a.Precheck.TimeoutSeconds)
	}
	return out
}

// Automations lists every automation of this machine.
func (c Client) Automations(ctx context.Context, limit time.Duration) ([]Automation, error) {
	var answer struct {
		Automations *[]automation `json:"automations"`
	}
	if err := c.result(ctx, limit, &answer, "automations list"); err != nil {
		return nil, err
	}
	if answer.Automations == nil {
		return nil, missing("automations list", "result.automations")
	}
	out := make([]Automation, 0, len(*answer.Automations))
	for _, a := range *answer.Automations {
		out = append(out, a.read())
	}
	return out, nil
}

// CreateAutomation creates an automation for a bot, turned off, and returns it. The owner turns it on.
func (c Client) CreateAutomation(ctx context.Context, limit time.Duration, n NewAutomation) (Automation, error) {
	var answer struct {
		Automation *automation `json:"automation"`
	}
	err := c.result(ctx, limit, &answer, "automations create",
		With("bot", n.Bot), With("name", n.Name), With("prompt", n.Prompt), With("trigger", n.Schedule),
		With("precheck", n.Precheck), With("precheck-timeout", strconv.Itoa(n.PrecheckSeconds)), On("disabled"))
	if err != nil {
		return Automation{}, err
	}
	if answer.Automation == nil || answer.Automation.ID == "" {
		return Automation{}, missing("automations create", "result.automation.id")
	}
	return answer.Automation.read(), nil
}

// EditAutomation replaces an automation's prompt and its precheck. It passes the precheck's time limit too,
// because an edit of the precheck resets that limit, and it passes nothing else: the schedule, whether the
// automation is on, and where its results go are the owner's.
func (c Client) EditAutomation(ctx context.Context, limit time.Duration, id, prompt, precheck string, precheckSeconds int) error {
	return c.result(ctx, limit, nil, "automations edit",
		With("id", id), With("prompt", prompt), With("precheck", precheck), With("precheck-timeout", strconv.Itoa(precheckSeconds)))
}

// Runs lists the last runs of one automation, the newest first, and at most n of them.
func (c Client) Runs(ctx context.Context, limit time.Duration, id string, n int) ([]Run, error) {
	var answer struct {
		Runs *[]Run `json:"runs"`
	}
	if err := c.result(ctx, limit, &answer, "automations runs", With("id", id), With("limit", strconv.Itoa(n))); err != nil {
		return nil, err
	}
	if answer.Runs == nil {
		return nil, missing("automations runs", "result.runs")
	}
	return *answer.Runs, nil
}

// IsMissing reports whether an error says that Orca is not there to ask: the program is not on PATH, or its
// runtime does not answer.
func IsMissing(err error) bool {
	var call *CallError
	return errors.As(err, &call) && call.Missing
}

// IsUnknown reports whether an error says that this Orca does not know the command that was called. An Orca
// from before bots has no `bot list`, and so no bot.
func IsUnknown(err error) bool {
	var call *CallError
	return errors.As(err, &call) && call.Unknown
}
