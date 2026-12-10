package orca

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/secondshift-labs/orca-bots/internal/testutil/standin"
)

// The calls of the bot commands, against a stand-in Orca. No test asks the real one.

const botLimit = time.Minute

// answered is an answer of Orca with a result.
func answered(result string) string { return `{"ok":true,"result":` + result + `}` + "\n" }

func TestTheListsOfTheBotAreRead(t *testing.T) {
	d := standin.New(t)
	d.Add("orca",
		standin.Answer{When: []string{"bot", "list"}, Stdout: answered(`{"bots":[{"id":"bot-1","name":"Gadfly Reviewer","paused":true,"extra":1}]}`)},
		standin.Answer{When: []string{"repo", "list"}, Stdout: answered(`{"repos":[{"id":"repo-1","displayName":"widget","path":"/code/widget"},{"id":"repo-2","displayName":"remote"}]}`)},
		// One automation of a bot with a precheck, and one with neither.
		standin.Answer{When: []string{"automations", "list"}, Stdout: answered(`{"automations":[` +
			`{"id":"auto-1","name":"the sweep","prompt":"Run it.","enabled":true,"rrule":"0 9-17 * * 1-5","bot":{"botId":"bot-1"},"precheck":{"command":"gadfly sweep --check","timeoutSeconds":90}},` +
			`{"id":"auto-2","name":"by hand","prompt":"Something.","enabled":false,"rrule":"FREQ=DAILY","bot":null,"precheck":null}]}`)},
		standin.Answer{When: []string{"automations", "runs"}, Stdout: answered(`{"runs":[{"status":"skipped_precheck"},{"status":"failed","error":"the agent ended"}]}`)},
	)
	ctx := context.Background()
	bots, err := client().Bots(ctx, botLimit)
	if err != nil || !reflect.DeepEqual(bots, []Bot{{ID: "bot-1", Name: "Gadfly Reviewer", Paused: true}}) {
		t.Errorf("bots = %+v, %v", bots, err)
	}
	repos, err := client().Repos(ctx, botLimit)
	if err != nil || !reflect.DeepEqual(repos, []Repo{{ID: "repo-1", DisplayName: "widget", Path: "/code/widget"}, {ID: "repo-2", DisplayName: "remote"}}) {
		t.Errorf("repos = %+v, %v", repos, err)
	}
	automations, err := client().Automations(ctx, botLimit)
	want := []Automation{
		{ID: "auto-1", Name: "the sweep", BotID: "bot-1", Enabled: true, Prompt: "Run it.", Precheck: "gadfly sweep --check", PrecheckSeconds: 90, Schedule: "0 9-17 * * 1-5"},
		{ID: "auto-2", Name: "by hand", Prompt: "Something.", Schedule: "FREQ=DAILY"},
	}
	if err != nil || !reflect.DeepEqual(automations, want) {
		t.Errorf("automations = %+v, %v\nwant %+v", automations, err, want)
	}
	runs, err := client().Runs(ctx, botLimit, "auto-1", 50)
	if err != nil || !reflect.DeepEqual(runs, []Run{{Status: SkippedPrecheck}, {Status: "failed", Error: "the agent ended"}}) {
		t.Errorf("runs = %+v, %v", runs, err)
	}
	wantCalls := [][]string{
		{"bot", "list", "--json"}, {"repo", "list", "--json"}, {"automations", "list", "--json"},
		{"automations", "runs", "--id", "auto-1", "--limit", "50", "--json"},
	}
	if calls := d.Calls("orca"); !reflect.DeepEqual(calls, wantCalls) {
		t.Errorf("calls = %q, want %q", calls, wantCalls)
	}
}

func TestTheCallsThatChangeOrcaPassWhatTheyAreGivenAndNothingElse(t *testing.T) {
	d := standin.New(t)
	d.Add("orca",
		standin.Answer{When: []string{"repo", "add"}, Stdout: answered(`{"repo":{"id":"repo-9","displayName":"code-reviews","path":"/work/code-reviews"}}`)},
		standin.Answer{When: []string{"automations", "create"}, Stdout: answered(`{"automation":{"id":"auto-9","name":"the sweep","enabled":false}}`)},
		standin.Answer{When: []string{"automations", "edit"}, Stdout: answered(`{}`)},
	)
	ctx := context.Background()
	repo, err := client().AddRepo(ctx, botLimit, "/work/code-reviews")
	if err != nil || repo != (Repo{ID: "repo-9", DisplayName: "code-reviews", Path: "/work/code-reviews"}) {
		t.Errorf("repo = %+v, %v", repo, err)
	}
	made, err := client().CreateAutomation(ctx, botLimit, NewAutomation{
		Bot: "Gadfly Reviewer", Name: "the sweep", Prompt: "Run `gadfly bot print sweep`.", Schedule: "0 9-17 * * 1-5",
		Precheck: "gadfly sweep --check", PrecheckSeconds: 60,
	})
	if err != nil || made.ID != "auto-9" || made.Enabled {
		t.Errorf("the automation = %+v, %v", made, err)
	}
	if err := client().EditAutomation(ctx, botLimit, "auto-9", "A new prompt.", "gadfly sweep --check", 90); err != nil {
		t.Error(err)
	}
	// An automation is made turned off. An edit passes the id, the prompt, the precheck and its time limit:
	// no schedule, and nothing that turns the automation on or off.
	wantCalls := [][]string{
		{"repo", "add", "--path", "/work/code-reviews", "--json"},
		{"automations", "create", "--bot", "Gadfly Reviewer", "--name", "the sweep", "--prompt", "Run `gadfly bot print sweep`.", "--trigger", "0 9-17 * * 1-5",
			"--precheck", "gadfly sweep --check", "--precheck-timeout", "60", "--disabled", "--json"},
		{"automations", "edit", "--id", "auto-9", "--prompt", "A new prompt.", "--precheck", "gadfly sweep --check", "--precheck-timeout", "90", "--json"},
	}
	if calls := d.Calls("orca"); !reflect.DeepEqual(calls, wantCalls) {
		t.Errorf("calls =\n%q\nwant\n%q", calls, wantCalls)
	}
}

func TestAnAnswerOfTheBotsCallsThatLacksItsFieldNamesTheField(t *testing.T) {
	ctx := context.Background()
	for field, call := range map[string]func(Client) error{
		"result.bots":          func(c Client) error { _, err := c.Bots(ctx, botLimit); return err },
		"result.repos":         func(c Client) error { _, err := c.Repos(ctx, botLimit); return err },
		"result.repo.id":       func(c Client) error { _, err := c.AddRepo(ctx, botLimit, "/work"); return err },
		"result.automations":   func(c Client) error { _, err := c.Automations(ctx, botLimit); return err },
		"result.automation.id": func(c Client) error { _, err := c.CreateAutomation(ctx, botLimit, NewAutomation{}); return err },
		"result.runs":          func(c Client) error { _, err := c.Runs(ctx, botLimit, "auto-1", 1); return err },
	} {
		d := standin.New(t)
		d.Add("orca", standin.Answer{Stdout: answered(`{}`)})
		if err := call(client()); err == nil || !strings.HasSuffix(err.Error(), "has no field "+field) {
			t.Errorf("err = %v, want it to name %s", err, field)
		}
	}
	// A result of another shape is an error that names the call.
	d := standin.New(t)
	d.Add("orca", standin.Answer{Stdout: answered(`{"bots":"none"}`)})
	if _, err := client().Bots(ctx, botLimit); err == nil || !strings.HasPrefix(err.Error(), "orca bot list failed: its answer cannot be read (") {
		t.Errorf("err = %v", err)
	}
}

func TestACallThatGaveNoResultSaysWhy(t *testing.T) {
	ctx := context.Background()
	refusal := func(code, message string) string {
		return `{"ok":false,"error":{"code":"` + code + `","message":"` + message + `"}}` + "\n"
	}
	for name, c := range map[string]struct {
		stdout           string
		reason           string
		missing, unknown bool
	}{
		// Orca's own refusal, in its words: the caller's failure, and no sign that Orca is not there.
		"a refusal": {refusal("invalid_argument", "no bot has that name"), "no bot has that name", false, false},
		// The runtime does not answer: there is no Orca to ask.
		"a stopped runtime": {refusal("runtime_unavailable", "the runtime is not running"), "the runtime is not running", true, false},
		// An Orca from before the command.
		"a command that Orca does not know": {refusal("invalid_argument", "Unknown command: bot list"), "Unknown command: bot list", false, true},
		// The same words under another code are a refusal like any other.
		"the words of an unknown command under another code": {refusal("internal", "Unknown command: bot list"), "Unknown command: bot list", false, false},
	} {
		d := standin.New(t)
		d.Add("orca", standin.Answer{Stdout: c.stdout, Status: 1})
		_, err := client().Bots(ctx, botLimit)
		if err == nil || err.Error() != "orca bot list failed: "+c.reason {
			t.Errorf("%s: err = %v", name, err)
		}
		if IsMissing(err) != c.missing || IsUnknown(err) != c.unknown {
			t.Errorf("%s: missing %v, unknown %v, want %v and %v", name, IsMissing(err), IsUnknown(err), c.missing, c.unknown)
		}
	}
	// No orca on PATH.
	standin.Only(t)
	_, err := client().Bots(ctx, botLimit)
	if err == nil || !IsMissing(err) || IsUnknown(err) {
		t.Errorf("with no orca on PATH: err = %v, missing %v", err, IsMissing(err))
	}
	// An error of another kind is neither.
	if IsMissing(missing("bot list", "result.bots")) || IsUnknown(nil) {
		t.Error("an error that is no failed call was taken for one")
	}
}
