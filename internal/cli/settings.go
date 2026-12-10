package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/secondshift-labs/orca-bots/internal/bot"
	"github.com/secondshift-labs/orca-bots/internal/settings"
)

// settingsFormats are the forms that the settings print in, the default first.
var settingsFormats = []string{"text", "json"}

// table is every key that orca-bots reads: the update's, and each bot's under the bot's id.
func (d Deps) table() settings.Table {
	t := slices.Clone(settings.Update)
	for _, s := range d.bots() {
		t = append(t, s.Keys()...)
	}
	return t
}

// defaults gives each bot's keys the defaults that the bot reads elsewhere, such as a gadfly flavor's. A key
// of the update has none.
func (d Deps) defaults() settings.Defaults {
	byBot := map[string]settings.Defaults{}
	for _, s := range d.bots() {
		if s.Defaults == nil {
			continue
		}
		// The settings are shown all the same, and the line says why the bot's keys show no default of its own.
		give, err := s.Defaults(context.Background(), d.botEnv())
		var unreadable *bot.DefaultsUnreadable
		switch {
		case errors.As(err, &unreadable) && unreadable.Fix != "":
			d.warn("%s: %s; %s", s.ID, unreadable.Msg, unreadable.Fix)
			continue
		case err != nil:
			d.warn("%s: %s", s.ID, err)
			continue
		}
		byBot[s.ID] = give
	}
	return func(path string) (any, string, bool) {
		group, _, _ := strings.Cut(path, ".")
		if give, ok := byBot[group]; ok {
			return give(path)
		}
		return nil, "", false
	}
}

func newSettings(deps Deps) *cobra.Command {
	var format string
	cmd := &cobra.Command{
		Use:   "settings",
		Short: "Show each setting, its value and where the value came from",
		Long: `A value comes from the settings file, then a default that a bot reads elsewhere, then the built-in value.
The gadfly-review bot reads its defaults from the flavor that gadfly uses, through gadfly settings.
The file is settings.json in the orca-bots folder under XDG_CONFIG_HOME, or under ~/.config.`,
		Args: cobra.NoArgs,
		RunE: run(func(*cobra.Command, []string) error {
			if !slices.Contains(settingsFormats, format) {
				return usage("--format takes text or json, and got '" + format + "'")
			}
			s, err := deps.loadSettings()
			if err != nil {
				return settingsError(err)
			}
			table := deps.table()
			values := make([]settings.Value, len(table))
			for i, key := range table {
				if values[i], err = s.Resolve(key.Path); err != nil {
					return settingsError(err)
				}
			}
			if format == "json" {
				return writeSettingsJSON(deps.Stdout, values)
			}
			out, flush := painted(deps.Stdout, deps.styleFor(deps.StdoutIsTerminal), paintSettings)
			defer flush()
			return writeSettingsLines(out, values)
		}),
	}
	cmd.Flags().StringVar(&format, "format", settingsFormats[0], "Print text to read, or JSON for another program")
	names(cmd.Flags(), "format", "text|json")
	cmd.AddCommand(newSettingsSet(deps), newSettingsUnset(deps))
	return cmd
}

func newSettingsSet(deps Deps) *cobra.Command {
	return &cobra.Command{
		Use:   "set <key> [value...]",
		Short: "Set one key in the settings file",
		Long: `A list key takes one argument for each item, and none for an empty list.
It refuses a key that is not a setting, and a value that fails the key's check.`,
		Example:           "orca-bots settings set gadfly-review.name 'Gadfly Reviewer'",
		Args:              cobra.MinimumNArgs(1),
		ValidArgsFunction: deps.settingKeys,
		RunE: run(func(_ *cobra.Command, args []string) error {
			value, err := settings.Set(deps.settingsEnv(), deps.table(), args[0], args[1:])
			if err != nil {
				return settingsError(err)
			}
			_, err = fmt.Fprintf(deps.Stdout, "%s = %s\n", args[0], settings.Format(value))
			return err
		}),
	}
}

func newSettingsUnset(deps Deps) *cobra.Command {
	return &cobra.Command{
		Use:   "unset <key>",
		Short: "Remove one key from the settings file",
		Long: `Exits 0 when the key was not set.
It also removes a key that this orca-bots does not know, such as one that a newer orca-bots wrote.`,
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: deps.settingKeys,
		RunE: run(func(_ *cobra.Command, args []string) error {
			table := deps.table()
			removed, err := settings.Unset(deps.settingsEnv(), table, args[0])
			if err != nil {
				return settingsError(err)
			}
			_, known := table.Find(args[0])
			switch {
			case removed:
				_, err = fmt.Fprintf(deps.Stdout, "removed %s\n", args[0])
			case known:
				_, err = fmt.Fprintf(deps.Stdout, "%s was not set\n", args[0])
			default:
				// A mistyped key leaves the key that was meant in the file, so the answer says what it is.
				_, err = fmt.Fprintf(deps.Stdout, "%s was not set, and is not a setting\n", args[0])
			}
			return err
		}),
	}
}

// loadSettings reads every key, with each bot's defaults under the file, and warns on stderr about each key of
// the file that the table lacks. Such a key is ignored, so that an older orca-bots can read a file that a newer
// one wrote.
func (d Deps) loadSettings() (*settings.Settings, error) {
	s, err := settings.Load(d.settingsEnv(), d.table())
	if err != nil {
		return nil, err
	}
	for _, key := range s.Unknown() {
		d.warn("the settings file %s holds the key %s, which this orca-bots does not know", s.Path(), key)
	}
	return s.Under(d.defaults()), nil
}

// settingsError gives a kind to an error of the settings package: a refusal exits 1, words that do not fit
// the key exit 2, and anything else, which includes a value that fails its check when it is read, is a fault.
func settingsError(err error) error {
	if err == nil {
		return nil
	}
	var refused *settings.Refused
	if errors.As(err, &refused) {
		return &Error{Kind: Refused, Msg: refused.Msg, Fix: refused.Fix}
	}
	var bad *settings.BadUse
	if errors.As(err, &bad) {
		return usage(bad.Msg)
	}
	var invalid *settings.Invalid
	if errors.As(err, &invalid) {
		return fault(invalid.Error(), "orca-bots settings set "+invalid.Path+" <value>, or orca-bots settings unset "+invalid.Path)
	}
	return err
}

// writeSettingsLines prints one line for each key: the key, its value and its source, in columns.
func writeSettingsLines(w io.Writer, values []settings.Value) error {
	// The source lines up after the values of ordinary length. A long value, such as a path, runs past it.
	const longValue = 50
	keyWidth, valueWidth := 0, 0
	texts := make([]string, len(values))
	for i, v := range values {
		texts[i] = settings.Format(v.V)
		keyWidth = max(keyWidth, len(v.Path))
		if len(texts[i]) <= longValue {
			valueWidth = max(valueWidth, len(texts[i]))
		}
	}
	for i, v := range values {
		if _, err := fmt.Fprintf(w, "%-*s  %-*s  %s\n", keyWidth, v.Path, valueWidth, texts[i], v.Source); err != nil {
			return err
		}
	}
	return nil
}

// writeSettingsJSON prints one object in which each key's path maps to its value and its source. The keys keep
// the table's order, which the standard encoder would not.
func writeSettingsJSON(w io.Writer, values []settings.Value) error {
	var out bytes.Buffer
	out.WriteString("{\n")
	for i, v := range values {
		value, err := json.Marshal(jsonValue(v.V))
		if err != nil {
			return err
		}
		fmt.Fprintf(&out, "  %s: {\"value\": %s, \"source\": %s}", strconv.Quote(v.Path), value, strconv.Quote(v.Source))
		if i < len(values)-1 {
			out.WriteByte(',')
		}
		out.WriteByte('\n')
	}
	out.WriteString("}\n")
	_, err := w.Write(out.Bytes())
	return err
}

// jsonValue turns a key with no value into null, whatever its kind.
func jsonValue(v any) any {
	if t, ok := v.([]string); ok && t == nil {
		return nil
	}
	return v
}
