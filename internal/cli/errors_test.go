package cli

import (
	"bytes"
	"errors"
	"fmt"
	"testing"
)

func TestEachKindGivesItsStatusAndItsLines(t *testing.T) {
	for _, c := range []struct {
		name   string
		err    error
		status int
		lines  string
	}{
		{"no error", nil, 0, ""},
		{"a refusal", refused("orca-bots was installed by mise", "mise use -g github:secondshift-labs/orca-bots@latest"), 1, "error: orca-bots was installed by mise\nfix: mise use -g github:secondshift-labs/orca-bots@latest\n"},
		{"a refusal with no fix", refused("nothing to do", ""), 1, "error: nothing to do\n"},
		{"a usage error", usage("unknown name"), 2, "error: unknown name\n"},
		{"a fault", fault("gh failed", "gh auth status"), 3, "error: gh failed\nfix: gh auth status\n"},
		{"a wrapped fault", fmt.Errorf("doctor: %w", fault("gh failed", "")), 3, "error: gh failed\n"},
		{"an error with no message", &Error{Kind: Refused}, 1, ""},
		{"an error that cobra made", errors.New(`unknown flag: --nope`), 2, "error: unknown flag: --nope\n"},
	} {
		var out bytes.Buffer
		if got := report(&out, c.err); got != c.status {
			t.Errorf("%s: status = %d, want %d", c.name, got, c.status)
		}
		if got := out.String(); got != c.lines {
			t.Errorf("%s: lines = %q, want %q", c.name, got, c.lines)
		}
	}
}

func TestErrorIsItsMessage(t *testing.T) {
	if got := fault("it broke", "mend it").Error(); got != "it broke" {
		t.Errorf("Error() = %q", got)
	}
}
