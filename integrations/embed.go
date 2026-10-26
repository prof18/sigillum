// Package integrations embeds the files sigillum installs into agents.
package integrations

import _ "embed"

// PiExtension is the Pi extension; install replaces @SIGILLUM_BIN@ with the
// binary's absolute path.
//
//go:embed pi/sigillum.ts
var PiExtension []byte
