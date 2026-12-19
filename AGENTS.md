# sigillum

## What this is

sigillum is a macOS Go CLI with a Swift desktop capture helper. It makes coding agents send screenshots or short recordings of user-visible changes to a per-project Telegram topic, and routes the user's replies back to the agent. Proofs can also go to the Plannotator Inbox, which brings the answer to the agent itself.

## Gate

- The gate is `script/check.sh`. It builds the module, runs the Go tests with `go test -race` and runs golangci-lint. It also runs the Python tests of the Hermes plugin and the Swift tests of the helper, and it scans for secrets with gitleaks.
- Run the gate before every commit. Do not commit while it fails.

## Public repository

- Every committed file is written as if public. No real chat ids, user ids, tokens, phone numbers, names of private projects, or absolute paths into anyone's home directory in code, tests, docs or fixtures.
- Tests and docs use the fake values `111111111` (chat id), `222222222` (user id) and `000000:TEST-TOKEN` (bot token). Real values live only in the user's `~/.config/sigillum/config.toml`.

## No real machine in tests

- Every Go test must set `HOME` to `t.TempDir()` through `paths.New`. It must run commands through a fake `execx.Runner` and send HTTP requests only to an `httptest.Server`.
- Tests can run only these real binaries:
  - `git`, in temporary repositories.
  - `/bin/sh`.
  - The test binary itself.
  - `/usr/bin/plutil`.
  - The `go` toolchain. Tests use it to build this module's own binary into a temporary directory.
  - Chrome, in the single web capture test, which skips when Chrome is absent.
  - `ffmpeg` and `ffprobe`, in the single concat-encoding test, which skips when they are absent.

## Replies

- Replies live in `STATE_DIR/inbox/<proof-id>/<received-at-nanos>.json` (the format is `inbox.Entry`). Writers (the Hermes plugin, the telegram listener) store raw content only, write `.tmp` and rename; readers classify approval vs feedback with `inbox.Classify`.
- After storing a reply, writers start `sigillum wake <proof-id>` detached. It waits until the replies are quiet and, when no `sigillum wait` holds `STATE_DIR/waits/<proof-id>.lock`, resumes the agent session that sent the proof with them.
- The plannotator backend stores no replies: Plannotator brings the person's answer to the agent session that sent the proof.

## Package map

```
cmd/sigillum/        main: builds cli.Deps and calls cli.Execute
internal/cli/        cobra command tree
internal/config/     TOML load, defaults, validation
internal/paths/      every on-disk location, derived from HOME and env
internal/execx/      Runner interface around os/exec (fakeable)
internal/logfile/    capped rotating log writer and Event lines
internal/lockfile/   flock-based cross-process locks
internal/project/    repo root, name, branch, sha, dirty; Telegram topic names
internal/media/      file checks against Telegram limits, mov conversion
internal/caption/    the four-line proof caption
internal/proof/      proof ids and records
internal/transport/  Sender: Bot API (hermes and telegram backends), plannotator, exec and local
internal/capture/    screenshots and recordings: ios, android, web, desktop (helper app), detached recorder
helper/              SwiftPM package for SigillumCapture.app (ScreenCaptureKit)
internal/memory/     per-repo memory of the captures that worked
internal/gitfp/      working-tree fingerprint (git tree id through a temp index)
internal/session/    enforcement state: session baselines and blocks, repo clears
internal/inbox/      reply entries per proof, approval/feedback classification, matching, pruning
internal/telegramlisten/  `sigillum listen`: Bot API long-poll for the telegram backend
internal/hook/       stop decision, block reason, hook stdin parsing
internal/install/    install/uninstall for claude (plugin), codex (hooks.json), pi (extension)
assets.go            root package: embeds the skill and the Pi extension
skills/sigillum/     the skill every agent gets
integrations/pi/     the Pi extension (@SIGILLUM_BIN@ filled in at install)
integrations/hermes/sigillum-inbox/  Hermes plugin (Python stdlib): proof-topic replies and reactions → inbox
.claude-plugin/ hooks/  the repo is a Claude Code plugin marketplace
```
