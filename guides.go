// Package orcabots holds the files of this repository that the orca-bots binary carries inside it.
//
// Go embeds a file only from the folder of a Go file or from below it, so the one Go file that embeds the
// guides of the core skills is here, at the root. A bot's own guide is in the bot's package, and that package
// embeds it. The code that reads them all is in internal/skills.
package orcabots

import (
	"embed"
	"encoding/json"
)

// Guides holds the guide of each core skill, at skill-guides/<name>.md. `orca-bots skills get` prints one, so
// that an agent reads the guide of the binary that it runs.
//
//go:embed skill-guides/*.md
var Guides embed.FS

// manifest is package.json as it was when the binary was built.
//
//go:embed package.json
var manifest []byte

// PluginVersion returns the version of the plugin that the binary was built beside. It has no text when the
// file gives none.
func PluginVersion() string {
	var m struct {
		Version string `json:"version"`
	}
	_ = json.Unmarshal(manifest, &m)
	return m.Version
}
