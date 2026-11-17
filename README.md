# sigillum

sigillum makes coding agents (Claude Code, Codex, Pi) send visual proof of what they built. When a task changes something a user can see, the agent captures the real running app (a screenshot or a short mp4) and sends it to a Telegram topic for that project. You approve with a word or a 👍 reaction, or reply with feedback (text, an annotated photo, a voice note), and the reply reaches the same agent session.

Status: early development, macOS only.

## How it works

```text
agent finishes a task
  └─ stop hook (sigillum hook stop): files changed and no proof yet? → block with instructions
       └─ agent builds and runs the app
            └─ sigillum capture / record  (iOS simulator, Android device, web page, macOS window)
                 └─ sigillum review  → agent checks the capture against the task and for UI glitches; wrong? fix, rebuild, recapture
                 └─ sigillum send  → Telegram topic "<project>" (one topic per repository; worktrees share their main repository's topic)
                      └─ you reply: "ok", 👍, an annotated photo, a voice note
                           └─ Hermes plugin or sigillum listen → inbox (~/.local/state/sigillum/inbox)
                                └─ sigillum wait → APPROVED | FEEDBACK … | NO_FEEDBACK
                                └─ reply after the wait ended? the open session wakes with it (sigillum hook rewake), or sigillum wake resumes a closed one
```

The stop hook also asks, once, for the `sigillum wait` an agent skipped after sending proof. Claude Code runs the wait as a background command (`--background`, up to `background_wait_timeout`, at most 115 minutes); Codex and Pi wait in the foreground for `wait_timeout`. When you write to a Claude Code session in its chat while its background wait runs, the prompt hook (`sigillum hook prompt`) stops that wait: it prints `RESOLVED_IN_CHAT` and the proof gets a 👌 reaction in the topic. A reply that arrives when no wait is listening is not lost. While a Claude Code or Pi session is still open, `sigillum hook rewake` waits in the background for such replies and wakes that same chat with them: Claude Code runs it as an `asyncRewake` hook after each turn, and the Pi extension keeps one running per session. Otherwise the Hermes plugin or `sigillum listen` starts `sigillum wake`, which resumes the session that sent the proof (`claude --bg --resume`, `codex exec resume`, `pi -p --session`) with the reply as its next instruction. Wake never resumes a Claude Code session that is open in a chat with no rewake hook listening, since that would start a second copy of it: the reply waits until the chat's next turn ends. Set `[wake] disabled = true` to leave such replies for `sigillum inbox` instead.

If the change is not visible (a refactor, tests, docs), the agent runs `sigillum skip "<reason>"` instead, and the hook lets it finish. In a repository with no user interface at all (a CLI, a library, a server), the agent runs `sigillum skip --no-ui "<reason>"` once and the hooks stop asking there; `sigillum ui on` turns them back on.

## Install

With Homebrew:

```sh
brew install prof18/tap/sigillum
```

From source (Go 1.26 or later), then build the desktop capture helper from a checkout:

```sh
go install github.com/prof18/sigillum/cmd/sigillum@latest
script/build-helper.sh
```

## Requirements

- macOS 15 (Sequoia) or later.
- `ffmpeg` (video conversion and encoding).
- Google Chrome for web captures.
- Xcode's `simctl` for the iOS simulator and `adb` for Android devices, when you capture those.

## Configuration

Copy [`config.example.toml`](config.example.toml) to `~/.config/sigillum/config.toml` (or point `$SIGILLUM_CONFIG` at another file) and fill in your own ids. State lives in `~/.local/state/sigillum` (or `$SIGILLUM_STATE_DIR`).

Pick a backend:

- **hermes** (default): you already run a [Hermes](https://github.com/NousResearch/hermes-agent) gateway with a Telegram bot. sigillum sends through the Bot API with that bot's token, read from the macOS Keychain:

  ```sh
  security add-generic-password -s sigillum-hermes-bot -a sigillum -w
  ```

  Set `hermes.chat_id` to your private chat with the bot, `hermes.token_keychain = "sigillum-hermes-bot"`, then run `sigillum install hermes` and restart the gateway. The `sigillum-inbox` plugin takes every reply in a proof topic, so Hermes never answers there; everything else reaches Hermes as before. Reactions count only in a private chat whose id is in `allowed_user_ids`.
- **telegram**: a bot of your own, used only by sigillum (two clients cannot poll one bot). Put the token in `$SIGILLUM_TELEGRAM_TOKEN`, a Keychain item (`telegram.token_keychain`) or a mode-600 file (`telegram.token_file`), set `telegram.chat_id`, and run `sigillum install listener`, then the `launchctl bootstrap` line it prints, to keep `sigillum listen` running as a LaunchAgent. launchd does not see your shell's environment, so the listener needs the token in the Keychain or a token file. `stt_command` can transcribe voice notes.
- **exec**: any command, called once per file with the file, caption and project. Send only; `sigillum wait` prints `NO_REPLY_CHANNEL`.

Topics: sigillum creates one topic per project with `createForumTopic`. Use a group with topics enabled where the bot is an admin allowed to manage topics, or a private chat with a bot that has topics enabled in @BotFather. Only replies from `allowed_user_ids` count.

## Agents

```sh
sigillum install claude    # Claude Code plugin (skill + hooks), user scope
sigillum install codex     # hooks in ~/.codex/hooks.json + skill in ~/.agents/skills
sigillum install pi        # Pi extension + skill in ~/.agents/skills
sigillum install hermes    # the sigillum-inbox Hermes plugin (hermes backend)
sigillum install listener  # the sigillum listen LaunchAgent (telegram backend)
```

Each agent gets the `sigillum` skill, which tells it when proof is needed and how to capture, send and wait. Add a repository root to `disabled_projects` to turn the hooks off there.

## Desktop capture

macOS windows and displays are captured by a small helper app, `SigillumCapture.app`, which uses ScreenCaptureKit. The helper holds the Screen Recording permission itself, so it does not matter which terminal or agent runs sigillum.

1. Build it from a checkout with `script/build-helper.sh` (it writes `helper/build/SigillumCapture.app`), or use the copy a release installs.
2. Grant it Screen Recording once: System Settings → Privacy & Security → Screen & System Audio Recording, click **+**, and add `SigillumCapture.app`. macOS may refuse the first capture without showing a prompt or listing the app (`The user declined TCCs for application, window, display capture`), so add it with **+** rather than waiting for one.
3. Capture:

   ```sh
   sigillum capture desktop --bundle-id com.apple.finder
   sigillum record start desktop --window-title "My App"
   sigillum record stop desktop
   ```

   `--bundle-id` picks the app's largest on-screen window, `--window-title` the first on-screen window whose title contains the text, and `--display main` the whole main display. Captures use the display's real pixel size.

sigillum looks for the helper in this order: `helper_app` in the config, `../libexec/SigillumCapture.app` next to the sigillum binary, `/Applications/SigillumCapture.app`, `$SIGILLUM_HELPER_APP`, then `helper/build/SigillumCapture.app` under the working directory.

Desktop capture needs an unlocked login session. When the screen is locked, ScreenCaptureKit is expected to return a black image; sigillum rejects screenshots that are almost entirely black. If the Mac cannot stay unlocked, render the UI offscreen instead (for example a web build captured with `sigillum capture web`).

Ad-hoc signed development builds are expected to need the Screen Recording grant again after every rebuild, because macOS ties the grant to the code signature. Notarized release builds keep it across updates. Neither behaviour has been verified yet.

## Commands

- `sigillum capture <ios|android|web|desktop>` takes a screenshot; `sigillum capture suggest` prints the captures that worked before in this repository.
- `sigillum record start <platform>` and `sigillum record stop <platform>` record a video of any length: it runs until `record stop`, or for `--seconds` when given. Android chains `screenrecord` segments past its own three-minute limit. Telegram still refuses uploads over 50 MB.
- `sigillum review <files…>` shows the agent its own capture before sending: it lists screenshots and cuts recordings into frames under the captures directory, then prints what to check (the change the task asked for, clipped text, padding, alignment, glitches). The agent fixes and captures again until the capture is right.
- `sigillum send <files…> --summary "…"` sends screenshots or recordings to the project's topic with a four-line caption (summary, project · branch · commit, build time and agent, proof id). When `--agent` is set, every file must come from `sigillum capture` or `sigillum record`; `--external "<tool>"` allows a real capture of the running app taken by another tool (for example `adb exec-out screencap` or `xcrun simctl io booted screenshot`) and the caption says which tool took it; `--offscreen "<why>"` allows an offscreen render and labels the caption. The two flags cannot be combined. Agents must also have run `sigillum review` on every file as it is now (a recapture needs a new review), and must pass `--platforms` with every platform the change affects, and `send` refuses unless the files include a capture of each one; files from `sigillum capture`/`record` carry their platform, any other file is labelled as `<platform>=<file>`. The platforms appear on the caption's build line. `--project <name>` sends to that project's topic instead of the repository's, so replies there come back to the sending session.
- `sigillum wait [PROOF_ID]` waits for the reply to the latest proof and prints `APPROVED`, a `FEEDBACK` block (text, transcripts, `media:` paths) or `NO_FEEDBACK`; `--background` waits up to `background_wait_timeout`. `--cancel` stops a running wait for the proof (it then prints `RESOLVED_IN_CHAT`), because the user answered in the agent's chat.
- `sigillum wake <PROOF_ID>` resumes the agent session that sent a proof with the replies no wait picked up (started by the reply writers; output in `~/.local/state/sigillum/wake`). It leaves the replies to the session's `sigillum hook rewake` when one is listening. When the session is a Claude Code background session that has finished its turn, wake stops it first (its conversation is kept), so the resume continues that session instead of starting a copy. Replies an agent receives through `wait` or `wake` get a 👀 reaction, so you can see they were picked up.
- `sigillum inbox` prints unread replies to every proof of this repository (`--peek` keeps them unread).
- `sigillum skip "<reason>"` marks the current changes as not visible to users; `--no-ui` also marks the whole repository as having no user interface.
- `sigillum ui` shows whether this repository counts as having a UI; `sigillum ui off "<reason>"` and `sigillum ui on` change it.
- `sigillum hook <session-start|stop|prompt> --agent <claude|codex|pi>` runs the agent hooks (installed for you; `prompt` is Claude Code's UserPromptSubmit hook).
- `sigillum hook rewake --agent <claude|pi>` waits, while its agent runs, for late replies to the session's proofs and exits 2 with them on stderr, which wakes the open session (Claude Code's `asyncRewake` hook on SessionStart and Stop; started by the Pi extension).
- `sigillum install <claude|codex|pi|hermes|listener>` and `sigillum uninstall <…>` wire sigillum in and out.
- `sigillum listen` polls Telegram for replies (telegram backend).
- `sigillum version` prints the version.

## Privacy

- sigillum stores proof records, replies (with their photos and voice notes), capture memory and a capped log under `~/.local/state/sigillum`. Read replies are deleted after 30 days; unread replies are kept.
- Nothing leaves the machine except what you send: media and captions to Telegram (or to your exec command), and Telegram file downloads for replies.
- Bot tokens are read from the environment, the Keychain or a mode-600 file at the moment they are needed. sigillum never writes or logs them.

## Uninstall

```sh
sigillum uninstall claude
sigillum uninstall codex
sigillum uninstall pi
sigillum uninstall hermes
sigillum uninstall listener   # then run the launchctl bootout line it prints
brew uninstall sigillum
rm -rf ~/.config/sigillum ~/.local/state/sigillum
```

## License

MIT, see [LICENSE](LICENSE).
