package gadflyreview

import (
	"context"
	"strings"
	"time"

	"github.com/secondshift-labs/orca-bots/internal/bot"
	"github.com/secondshift-labs/orca-bots/internal/proc"
)

// gadflyInstall is the command that installs gadfly, which a gap names.
const gadflyInstall = "curl -fsSL https://secondshift-labs.github.io/gadfly/install.sh | sh"

// batchSkill is gadfly's skill whose sweep the bot runs. `gadfly doctor --for` it checks what that sweep needs.
const batchSkill = "gadfly-review-batch"

// doctor checks what the bot needs of gadfly: the gadfly command, and what gadfly's own doctor says that the
// sweep of the batch skill needs. Orca is checked by orca-bots doctor itself.
func doctor(ctx context.Context, env bot.Env) []bot.Row {
	const (
		onPath = "gadfly is on PATH and runs"
		needs  = "gadfly has what the sweep of " + batchSkill + " needs"
	)
	res, err := env.Run.Capture(ctx, proc.Cmd{Name: "gadfly", Args: []string{"--version"}})
	if err != nil || res.Status != 0 {
		return []bot.Row{{ID: "gadfly", Summary: onPath, Error: "the gadfly command is not on PATH, or does not run: the bot's steps and prechecks call it",
			Fix: gadflyInstall}}
	}
	rows := []bot.Row{{ID: "gadfly", Summary: onPath, OK: true, Detail: strings.TrimSpace(string(res.Stdout))}}
	res, err = env.Run.Capture(ctx, proc.Cmd{Name: "gadfly", Args: []string{"doctor", "--for", batchSkill}, Limit: 2 * time.Minute})
	switch {
	case err != nil:
		rows = append(rows, bot.Row{ID: "gadfly-doctor", Summary: needs, Error: "`gadfly doctor --for " + batchSkill + "` did not answer: " + err.Error(), Fix: "run `gadfly doctor --for " + batchSkill + "`"})
	case res.Status == 0:
		rows = append(rows, bot.Row{ID: "gadfly-doctor", Summary: needs, OK: true})
	default:
		var gaps []string
		for _, line := range strings.Split(string(res.Stdout), "\n") {
			if strings.HasPrefix(line, "gap ") {
				gaps = append(gaps, strings.TrimSpace(strings.TrimPrefix(line, "gap ")))
			}
		}
		msg := "`gadfly doctor --for " + batchSkill + "` found what the sweep lacks"
		if len(gaps) > 0 {
			msg += ": " + strings.Join(gaps, "; ")
		}
		rows = append(rows, bot.Row{ID: "gadfly-doctor", Summary: needs, Error: msg, Fix: "run `gadfly doctor --for " + batchSkill + "`, and mend what it says"})
	}
	return rows
}
