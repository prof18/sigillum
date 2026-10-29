// Package sigillum embeds the files sigillum installs into agents.
package sigillum

import _ "embed"

// PiBinPlaceholder is replaced in PiExtension and HermesPluginInit with the
// binary's absolute path.
const PiBinPlaceholder = "@SIGILLUM_BIN@"

// Skill is the sigillum skill for every agent.
//
//go:embed skills/sigillum/SKILL.md
var Skill []byte

// PiExtension is the Pi extension that runs the hooks.
//
//go:embed integrations/pi/sigillum.ts
var PiExtension []byte

// HermesPluginYAML is the manifest of the sigillum-inbox Hermes plugin.
//
//go:embed integrations/hermes/sigillum-inbox/plugin.yaml
var HermesPluginYAML []byte

// HermesPluginInit is the code of the sigillum-inbox Hermes plugin.
//
//go:embed integrations/hermes/sigillum-inbox/__init__.py
var HermesPluginInit []byte
