package capture

import (
	"context"

	"github.com/prof18/sigillum/internal/execx"
)

// IOSScreenshot writes a PNG of the whole simulator screen to out.
func IOSScreenshot(ctx context.Context, r execx.Runner, udid, out string) error {
	_, stderr, err := r.Run(ctx, nil, "", "xcrun", "simctl", "io", udid, "screenshot", "--type=png", out)
	if err != nil {
		return toolError("xcrun", err, stderr)
	}
	return checkPNG(out)
}
