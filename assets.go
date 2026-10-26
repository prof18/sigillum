// Package sigillum embeds the files sigillum installs into agents.
package sigillum

import _ "embed"

// PiBinPlaceholder is replaced in PiExtension with the binary's absolute path.
const PiBinPlaceholder = "@SIGILLUM_BIN@"

// Skill is the sigillum skill for every agent.
//
//go:embed skills/sigillum/SKILL.md
var Skill []byte

// PiExtension is the Pi extension that runs the hooks.
//
//go:embed integrations/pi/sigillum.ts
var PiExtension []byte
