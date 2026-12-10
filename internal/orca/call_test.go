package orca

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/secondshift-labs/orca-bots/internal/testutil/standin"
)

func TestCallReturnsTheResultOfACommandInTheTable(t *testing.T) {
	d := standin.New(t)
	d.Add("orca", standin.Answer{Stdout: `{"ok":true,"result":{"runs":[{"status":"ok"}],"truncated":false}}` + "\n"})
	got := client().Call(context.Background(), time.Minute, "automations runs", With("limit", "50"))
	if got.Error != "" || got.TimedOut || string(got.Result) != `{"runs":[{"status":"ok"}],"truncated":false}` {
		t.Errorf("answer = %+v", got)
	}
	// The flags go in the order that they were given, each value after its flag, and --json comes last.
	client().Call(context.Background(), time.Minute, "automations create", With("bot", "b1"), With("prompt", "--not a flag"), On("disabled"))
	want := [][]string{
		{"automations", "runs", "--limit", "50", "--json"},
		{"automations", "create", "--bot", "b1", "--prompt", "--not a flag", "--disabled", "--json"},
	}
	if calls := d.Calls("orca"); !reflect.DeepEqual(calls, want) {
		t.Errorf("calls = %q, want %q", calls, want)
	}
}

func TestCallReadsEachWayThatACallHasNoResult(t *testing.T) {
	for name, c := range map[string]struct {
		answer standin.Answer
		want   Answer
	}{
		// Orca prints JSON for a refusal and exits with a status other than 0.
		"a refusal with a message": {
			standin.Answer{Stdout: `{"ok":false,"error":{"code":"selector_not_found","message":"no bot here"}}`, Status: 1},
			Answer{Error: "no bot here", Code: "selector_not_found"}},
		"a refusal with no message is reported whole": {
			standin.Answer{Stdout: `{"ok":false,"error":"nope"}`, Status: 1},
			Answer{Error: `{"ok":false,"error":"nope"}`}},
		"a failure that printed no JSON": {
			standin.Answer{Stderr: "orca: runtime is not running\n", Status: 2},
			Answer{Error: "orca: runtime is not running"}},
		"a failure that printed nothing": {
			standin.Answer{Status: 3},
			Answer{Error: "orca repo list exited with status 3"}},
		"output that is not JSON": {
			standin.Answer{Stdout: "starting up...\n"},
			Answer{Error: "unparseable JSON ("}},
		"an answer with no ok is a result": {
			standin.Answer{Stdout: `{"result":{"repos":[]}}`},
			Answer{Result: []byte(`{"repos":[]}`)}},
	} {
		t.Run(name, func(t *testing.T) {
			d := standin.New(t)
			d.Add("orca", c.answer)
			got := client().Call(context.Background(), time.Minute, "repo list")
			if got.Code != c.want.Code || got.TimedOut || string(got.Result) != string(c.want.Result) || !strings.HasPrefix(got.Error, c.want.Error) || (c.want.Error == "") != (got.Error == "") {
				t.Errorf("answer = %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestCallStopsAtItsLimitAndSaysSo(t *testing.T) {
	d := standin.New(t)
	d.Add("orca", standin.Answer{Run: "sleep 5"})
	start := time.Now()
	got := client().Call(context.Background(), 200*time.Millisecond, "status")
	if !got.TimedOut || got.Result != nil || got.Error == "" {
		t.Errorf("answer = %+v", got)
	}
	if took := time.Since(start); took > 3*time.Second {
		t.Errorf("the call took %s past a limit of 200ms", took)
	}
}

func TestCallWithNoOrcaOnPathSaysSo(t *testing.T) {
	standin.Only(t)
	got := client().Call(context.Background(), time.Minute, "status")
	if got.Error == "" || got.TimedOut || got.Result != nil {
		t.Errorf("answer = %+v", got)
	}
}

func TestCallRefusesACommandOrAFlagThatTheTableDoesNotHold(t *testing.T) {
	d := standin.New(t)
	d.Add("orca", standin.Answer{Stdout: `{"ok":true,"result":{}}`})
	for want, call := range map[string]func() Answer{
		"orca-bots' table of Orca commands does not hold `orca automations delete`": func() Answer {
			return client().Call(context.Background(), time.Minute, "automations delete")
		},
		"orca-bots' table of Orca commands does not hold `orca automations edit --enabled`": func() Answer {
			return client().Call(context.Background(), time.Minute, "automations edit", With("id", "a1"), On("enabled"))
		},
	} {
		if got := call(); got.Error != want || got.Result != nil {
			t.Errorf("answer = %+v, want the error %q", got, want)
		}
	}
	// Orca was not asked: a call that the table lacks is one that `orca-bots doctor` could not have checked.
	if calls := d.Calls("orca"); len(calls) != 0 {
		t.Errorf("orca was called: %q", calls)
	}
}
