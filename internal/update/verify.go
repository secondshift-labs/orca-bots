package update

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/secondshift-labs/orca-bots/internal/ghcli"
	"github.com/secondshift-labs/orca-bots/internal/proc"
)

// teamIdentifier finds each team that `codesign -dv` shows for a binary. A team id is ten letters and digits.
var teamIdentifier = regexp.MustCompile(`(?m)^TeamIdentifier=([A-Z0-9]{10})$`)

// requirement is the code requirement that only a binary signed with a Developer ID of one team meets: the
// chain ends at Apple's root, the certificate above the leaf is the Developer ID one, the leaf is a Developer
// ID Application certificate, and the leaf's subject names the team. team MUST be a team id, which holds no
// quote.
func requirement(team string) string {
	return `anchor apple generic and certificate 1[field.1.2.840.113635.100.6.2.6] exists` +
		` and certificate leaf[field.1.2.840.113635.100.6.1.13] exists and certificate leaf[subject.OU] = "` + team + `"`
}

// signedBy reports whether a binary carries a signature that is valid and that a Developer ID of the team
// made. codesign checks the signature here. What `codesign -dv` shows is not checked by anything: an ad-hoc
// signature can carry any text, a team's name among it.
func signedBy(ctx context.Context, run proc.Runner, path, team string) (bool, error) {
	res, err := run.Capture(ctx, proc.Cmd{Name: "codesign", Args: []string{"--verify", "--strict", "-R=" + requirement(team), path}})
	if err != nil {
		return false, err
	}
	return res.Status == 0, nil
}

// signer returns the Developer ID team that signed a binary, or no text for a binary that no Developer ID
// signed. Each team that codesign shows is only a claim, so it counts only when the binary meets that team's
// requirement.
func signer(ctx context.Context, run proc.Runner, path string) (string, error) {
	res, err := run.Capture(ctx, proc.Cmd{Name: "codesign", Args: []string{"-dv", "--verbose=4", path}})
	if err != nil {
		return "", err
	}
	// codesign prints its answer on stderr, and exits 1 for a file that is not signed at all.
	text := string(res.Stderr) + string(res.Stdout)
	if res.Status != 0 {
		if strings.Contains(text, "not signed") {
			return "", nil
		}
		return "", fmt.Errorf("`codesign -dv --verbose=4 %s` exited with status %d", path, res.Status)
	}
	var claimed []string
	for _, m := range teamIdentifier.FindAllStringSubmatch(text, -1) {
		if !slices.Contains(claimed, m[1]) {
			claimed = append(claimed, m[1])
		}
	}
	for _, team := range claimed {
		ok, err := signedBy(ctx, run, path, team)
		if err != nil {
			return "", err
		}
		if ok {
			return team, nil
		}
	}
	return "", nil
}

// sameSigner holds the second check: on macOS, the new binary carries a valid signature of the Developer ID
// team that signed the one that runs. A running binary that no Developer ID signed asks nothing of the new
// one, and a line says so.
func sameSigner(ctx context.Context, e Env, fresh, running string) error {
	if e.GOOS != "darwin" {
		return nil
	}
	team, err := signer(ctx, e.Run, running)
	if err != nil {
		return err
	}
	if team == "" {
		e.say("this orca-bots carries no Developer ID signature, so the signer of the new binary is not checked")
		return nil
	}
	ok, err := signedBy(ctx, e.Run, fresh, team)
	if err != nil {
		return err
	}
	if !ok {
		return &Refusal{Msg: "the new binary carries no valid signature of the Developer ID team " + team + ", which signed this orca-bots",
			Fix: "do not install that release, and report it at https://" + Repo + "/issues"}
	}
	return nil
}

// attestation holds the third check. A release whose archive has an attestation MUST pass it, on every
// machine, and the lowest version that passed is recorded. From then on this machine installs only a release
// that has one. The pin can still go back to a release from before that version, and to no other release
// without one. The setting can ask for an attestation from the start, and the pin goes past that too.
//
// A question that GitHub did not answer counts as no attestation. That installs a release only on a machine
// that asks for none.
func attestation(ctx context.Context, e Env, gh ghcli.Client, st *State, mode string, pinned bool, tag, archive, digest string) error {
	version := versionOf(tag)
	has, asked := gh.Attested(ctx, Repo, digest)
	if asked == nil && has {
		if err := gh.AttestationVerify(ctx, Repo, archive); err != nil {
			return &Refusal{Msg: "the attestation of " + tag + " did not pass: " + err.Error(),
				Fix: "do not install that release, and report it at https://" + Repo + "/issues"}
		}
		if st.AttestedFrom == "" || newer(st.AttestedFrom, version) {
			st.AttestedFrom = version
		}
		return nil
	}

	why := ""
	switch {
	case st.AttestedFrom != "" && (!pinned || !newer(st.AttestedFrom, version)):
		why = "this machine has installed a release that had one (" + st.AttestedFrom + ")"
	case mode == "required" && !pinned:
		why = "the setting update.attestation is required"
	}
	switch {
	case why == "" && asked != nil:
		e.say("could not ask GitHub whether %s has an attestation, so it counts as having none: %v", tag, asked)
	case why == "":
		e.say("%s has no attestation", tag)
	case asked != nil:
		return &Refusal{Msg: "could not ask GitHub whether " + tag + " has an attestation, and " + why + ": " + asked.Error(),
			Fix: "check `gh auth status` and the network, and run `orca-bots update` again"}
	case st.AttestedFrom != "":
		// A release with none, after releases that had one, is what a release that somebody tampered with
		// looks like. No setting is offered as a way past it.
		return &Refusal{Msg: tag + " has no attestation, and " + why,
			Fix: "do not install that release, and report it at https://" + Repo + "/issues"}
	default:
		return &Refusal{Msg: tag + " has no attestation, and " + why, Fix: "orca-bots settings set update.attestation when-present"}
	}
	return nil
}
