package integrations

import (
	"bytes"
	"testing"
)

func TestPiExtensionEmbedded(t *testing.T) {
	for _, want := range []string{"agent_before_settle", `customType: "sigillum"`, "@SIGILLUM_BIN@"} {
		if !bytes.Contains(PiExtension, []byte(want)) {
			t.Errorf("embedded Pi extension lacks %q", want)
		}
	}
}
