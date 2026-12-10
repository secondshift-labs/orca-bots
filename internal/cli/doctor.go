package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/secondshift-labs/orca-bots/internal/bot"
	"github.com/secondshift-labs/orca-bots/internal/harness"
	"github.com/secondshift-labs/orca-bots/internal/orca"
	"github.com/secondshift-labs/orca-bots/internal/update"
)

// The outcomes of a row of doctor, as gadfly's doctor names them.
const (
	rowOK   = "ok"
	rowGap  = "gap"
	rowSkip = "skip"
	rowNote = "note"
)

// row is one line of doctor: its outcome, its id and what it checked, and for a gap the error and the fix.
type row struct {
	outcome, id, summary, detail, err, fix string
}

func newDoctor(deps Deps) *cobra.Command {
	var target string
	cmd := &cobra.Command{
		Use:   "doctor",
		Short: "Check what this machine is missing for each bot",
		Long: `Each line is ok, gap, skip or note, then the check and what it looked for.
A gap is followed by an error line and a fix line.
Orca's rows come first, then the plugin's, then each bot's own, under the bot's id.
Exits 0 with no gap, 1 with a gap, 2 for wrong arguments, and 3 for a fault.`,
		Args: cobra.NoArgs,
		RunE: run(func(cmd *cobra.Command, _ []string) error {
			specs := deps.bots()
			if target != "" {
				i := slices.IndexFunc(specs, func(s *bot.Spec) bool { return s.ID == target })
				if i < 0 {
					return usage("--for takes the id of a bot: " + strings.Join(botIDs(deps.bots()), ", ") + ", and got '" + target + "'")
				}
				specs = specs[i : i+1]
			}
			rows := deps.doctorRows(cmd.Context(), specs, target == "")
			out, flush := painted(deps.Stdout, deps.styleFor(deps.StdoutIsTerminal), paintDoctor)
			gaps, err := writeRows(out, rows)
			flush()
			if err != nil {
				return err
			}
			if gaps > 0 {
				// The gaps are printed already, each with its two lines.
				return &Error{Kind: Refused}
			}
			return nil
		}),
	}
	cmd.Flags().StringVar(&target, "for", "", "Run only Orca's checks and one bot's")
	names(cmd.Flags(), "for", "bot")
	return cmd
}

func botIDs(specs []*bot.Spec) []string {
	ids := make([]string, len(specs))
	for i, s := range specs {
		ids[i] = s.ID
	}
	return ids
}

// doctorRows runs the checks: Orca's, the plugin's when plugin is true, and each bot's. A row that depends on
// one with a gap is skipped.
func (d Deps) doctorRows(ctx context.Context, specs []*bot.Spec, plugin bool) []row {
	var rows []row
	add := func(r row) bool {
		rows = append(rows, r)
		return r.outcome == rowOK || r.outcome == rowNote
	}
	client := orca.Client{Run: d.Run}
	orcaOK := false
	if _, err := d.Run.LookPath("orca"); err != nil {
		add(row{outcome: rowGap, id: "orca", summary: "orca is on PATH", err: "orca is not on PATH", fix: "install Orca and put its CLI on PATH"})
	} else {
		add(row{outcome: rowOK, id: "orca", summary: "orca is on PATH"})
		orcaOK = add(d.orcaRuntime(ctx, client))
	}
	if !orcaOK {
		add(row{outcome: rowSkip, id: "orca-schema", summary: "Orca has the commands and flags that orca-bots uses", detail: "needs orca-runtime"})
	} else {
		add(d.orcaSchema(ctx, client, specs))
	}
	if plugin {
		add(d.pluginRow(ctx))
	}
	for _, s := range specs {
		if s.Doctor == nil {
			continue
		}
		for _, r := range s.Doctor(ctx, d.botEnv()) {
			outcome := rowOK
			if !r.OK {
				outcome = rowGap
			}
			add(row{outcome: outcome, id: s.ID + "/" + r.ID, summary: r.Summary, detail: r.Detail, err: r.Error, fix: r.Fix})
		}
	}
	return rows
}

func (d Deps) orcaRuntime(ctx context.Context, client orca.Client) row {
	r := row{id: "orca-runtime", summary: "Orca's runtime is reachable"}
	status, err := client.Status(ctx)
	// Orca refuses the call while its runtime is not ready, which is the gap that this row exists to show.
	var refusal *orca.Refusal
	switch {
	case errors.As(err, &refusal):
		r.outcome, r.err, r.fix = rowGap, "Orca's runtime did not answer: "+refusal.Message, "orca open"
	case err != nil:
		r.outcome, r.err, r.fix = rowGap, err.Error(), "orca open"
	case !status.Reachable:
		state := status.State
		if state == "" {
			state = "not reachable"
		}
		r.outcome, r.err, r.fix = rowGap, "Orca's runtime is "+state, "orca open"
	default:
		r.outcome = rowOK
	}
	return r
}

// orcaSchema compares what this Orca says it has with what orca-bots calls, and with what each bot's steps
// tell the bot to call.
func (d Deps) orcaSchema(ctx context.Context, client orca.Client, specs []*bot.Spec) row {
	r := row{id: "orca-schema", summary: "Orca has the commands and flags that orca-bots uses"}
	schema, err := client.AgentContext(ctx)
	if err != nil {
		r.outcome, r.err, r.fix = rowGap, "`orca agent-context --json` did not answer: "+err.Error(), "update Orca"
		return r
	}
	uses := slices.Clone(orca.Uses)
	for _, s := range specs {
		uses = append(uses, s.StepUses...)
	}
	if missing := orca.Compare(schema, uses); len(missing) > 0 {
		r.outcome, r.err, r.fix = rowGap, "this Orca does not have "+strings.Join(missing, ", "), "update Orca, and update orca-bots where Orca is current"
		return r
	}
	r.outcome = rowOK
	return r
}

// pluginRow checks that the plugin in each harness on PATH is at this binary's version.
func (d Deps) pluginRow(ctx context.Context) row {
	r := row{id: "plugin-version", summary: "the orca-bots plugin in each harness is at this binary's version"}
	if !update.IsRelease(d.version()) {
		r.outcome, r.detail = rowSkip, "this build is not a release"
		return r
	}
	const fix = "orca-bots update --plugins"
	var at, differ []string
	for _, h := range harness.All {
		if _, err := d.Run.LookPath(h.Name); err != nil {
			continue
		}
		version, err := h.PluginVersion(ctx, d.Run)
		if err != nil {
			r.outcome, r.err, r.fix = rowGap, err.Error(), fix
			return r
		}
		switch version {
		case "":
			// The harness does not have the plugin, so it is passed over.
		case d.version():
			at = append(at, h.Name)
		default:
			differ = append(differ, h.Name+" has "+version)
		}
	}
	switch {
	case len(differ) > 0:
		r.outcome, r.err, r.fix = rowGap, "the orca-bots plugin is not at "+d.version()+": "+strings.Join(differ, ", "), fix
	case len(at) == 0:
		r.outcome, r.err, r.fix = rowGap, "no harness on PATH has the orca-bots plugin", fix
	default:
		r.outcome, r.detail = rowOK, strings.Join(at, ", ")
	}
	return r
}

// writeRows prints one line for each row, and a gap's two lines below it. It returns how many rows had a gap.
func writeRows(w io.Writer, rows []row) (int, error) {
	width := 0
	for _, r := range rows {
		width = max(width, len(r.id))
	}
	gaps := 0
	for _, r := range rows {
		summary := r.summary
		if r.detail != "" {
			summary += " (" + r.detail + ")"
		}
		if _, err := fmt.Fprintf(w, "%-4s  %-*s  %s\n", r.outcome, width, r.id, summary); err != nil {
			return gaps, err
		}
		if r.outcome == rowGap {
			gaps++
			if _, err := fmt.Fprintf(w, "error: %s\nfix: %s\n", r.err, r.fix); err != nil {
				return gaps, err
			}
		}
	}
	return gaps, nil
}
