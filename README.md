# sigillum

sigillum makes coding agents (Claude Code, Codex and Pi) show visual proof of what they built. When a task changes something a user can see, the agent captures the real running app as a screenshot or a short mp4. It checks the capture itself, then shows it to you.

By default, the agent shows the proof in its chat, and your next message is the answer. To review from your phone instead, connect a Telegram bot: each project gets its own topic. There you approve with a word or a 👍 reaction, or you reply with text, an annotated photo or a voice note. sigillum routes the reply back to the agent session that sent the proof. If you use the [Plannotator](https://github.com/backnotprop/plannotator) Inbox, proof can wait for you there instead, next to every other question your agents ask.

sigillum is still in early development, and it runs only on macOS.

## Quick start

To see proof in the agent's chat, you need no config file:

1. Install sigillum and `ffmpeg` (see [Install](#install)).
2. Connect each agent you use with its install command: `sigillum install claude`, `sigillum install codex` or `sigillum install pi`.
3. If you build macOS apps, grant the capture helper the Screen Recording permission (see [Desktop capture](#desktop-capture)).
4. Send a test proof (see [Try it](#try-it)).

To review proof on your phone, do the steps above first, then:

1. Create a Telegram bot and find your chat id and user id (see [Set up Telegram](#set-up-telegram)).
2. Copy [`config.example.toml`](config.example.toml) to `~/.config/sigillum/config.toml`, set `backend = "hermes"` or `backend = "telegram"` in the copy, then fill in your ids (see [Configuration](#configuration)). The example sets `backend = "local"`, so a copy that keeps that line still shows proof in the chat.
3. If you use the hermes backend, run `sigillum install hermes` and restart the Hermes gateway (see [hermes backend](#hermes-backend)). If you use the telegram backend, run `sigillum install listener`, then run the `launchctl bootstrap` line it prints (see [telegram backend](#telegram-backend)).

To review proof in the Plannotator Inbox, set `backend = "plannotator"` instead (see [plannotator backend](#plannotator-backend)).

From then on, the agent hooks ask for proof whenever an agent finishes a task that changed files.

## Requirements

- You need macOS 15 (Sequoia) or later.
- sigillum uses `ffmpeg` to convert and encode videos.
- Web captures use Google Chrome.
- To capture iOS, sigillum needs the `simctl` tool that comes with Xcode. To capture Android, it needs the `adb` tool. You can skip the tool for a platform you do not capture.
- To build sigillum from source, you need Go 1.26 or later. To build the desktop capture helper, you need Xcode.

## Install

Install with Homebrew. The formula also installs `ffmpeg` and the signed desktop capture helper:

```sh
brew install prof18/tap/sigillum
```

To build from source, install the CLI with Go, then build the helper from a checkout of this repository:

```sh
go install github.com/prof18/sigillum/cmd/sigillum@latest
script/build-helper.sh
```

The build script writes `helper/build/SigillumCapture.app`. Move the app to `/Applications`, or set `helper_app` in the config to its path, so sigillum finds it from any directory.

After you upgrade sigillum, refresh what each agent loaded: run `claude plugin update sigillum`, or rerun `sigillum install codex` or `sigillum install pi`, then start a new agent session. The agents keep their copy of the skill until then.

## Set up Telegram

sigillum sends proof to Telegram through a bot that you create. The bot posts each repository's proof in its own topic, and a worktree uses the topic of its main repository.

1. Create a bot with [@BotFather](https://t.me/BotFather) and copy its token. With the hermes backend, use the bot your Hermes gateway already runs.
2. Choose where proof goes:
   - In a private chat with the bot, turn on topics for the bot in @BotFather. Your chat id is then your user id.
   - In a group, turn on topics and make the bot an admin that can manage topics.
3. Send the bot or the group any message, then read the ids from the Bot API:

   ```sh
   curl -s "https://api.telegram.org/bot<TOKEN>/getUpdates"
   ```

   In the response, the `message.chat.id` field holds the chat id and the `message.from.id` field holds your user id. A group chat id starts with `-100`.

The Bot API returns a conflict error for `getUpdates` while another client polls the same bot. If the Hermes gateway or `sigillum listen` is running, stop it for this step.

## Configuration

sigillum reads `~/.config/sigillum/config.toml`, or the file that `$SIGILLUM_CONFIG` names. [`config.example.toml`](config.example.toml) documents every key. Keep your real ids only in your own copy.

sigillum keeps its state in `~/.local/state/sigillum`, or in `$SIGILLUM_STATE_DIR`. The state holds proof records, replies, captures and logs. sigillum writes the ids of the topics it creates to the `[topics]` table of the config file.

Choose a backend. With the hermes and telegram backends, set `allowed_user_ids` to your Telegram user id. sigillum ignores replies and reactions from anyone else.

### local backend (default)

With this backend, proof stays on the Mac. `sigillum send` and `sigillum wait` print `SHOW_IN_CHAT` with the caption and the file paths, and the agent recaps the proof in its chat. Your next message is the answer. To also open each file in its default app when it is sent, set `open = true` under the `[local]` table:

```toml
[local]
open = true
```

### hermes backend

Use this backend if you already run a [Hermes](https://github.com/NousResearch/hermes-agent) gateway with a Telegram bot. sigillum sends through the Bot API with that bot's token and reads replies through a Hermes plugin.

1. Set `backend = "hermes"` in the config.
2. Store the bot token in the macOS Keychain. The command prompts for the token:

   ```sh
   security add-generic-password -s sigillum-hermes-bot -a sigillum -w
   ```

3. Set `hermes.chat_id` to your chat with the bot and `hermes.token_keychain = "sigillum-hermes-bot"`.
4. Run `sigillum install hermes` and restart the Hermes gateway.

The `sigillum-inbox` plugin takes every reply in a proof topic, so Hermes never answers there. Messages outside proof topics reach Hermes as before. Reactions count only in a private chat whose id is in `allowed_user_ids`.

### telegram backend

Use this backend with a bot that only sigillum uses. Two clients cannot poll one bot, so the bot must not belong to Hermes or another tool.

1. Set `backend = "telegram"` in the config.
2. Put the token in one of these places: the `$SIGILLUM_TELEGRAM_TOKEN` variable, a Keychain item named by `telegram.token_keychain`, or a mode-600 file named by `telegram.token_file`.
3. Set `telegram.chat_id`.
4. Run `sigillum install listener`, then run the `launchctl bootstrap` line it prints. The LaunchAgent keeps `sigillum listen` running.

launchd does not see your shell's environment. The listener therefore needs the token in the Keychain or in a token file. Set `stt_command` to a speech-to-text command if you want transcripts of your voice notes.

### exec backend

This backend runs a command of your choice once per file and passes the file, caption and project. It can only send. `sigillum wait` prints `NO_REPLY_CHANNEL`, and the agent finishes without waiting.

### plannotator backend

Use this backend to review proof in the [Plannotator](https://github.com/backnotprop/plannotator) Inbox.

1. Install Plannotator 0.29.45 or later.
2. Connect each agent to the Inbox, as `plannotator inbox --help` says: the Claude Code plugin, the Pi extension, or Codex through the stdio server.
3. Turn the Inbox on once with `plannotator inbox --open`.
4. Set `backend = "plannotator"` in the config.

Each proof is a new Inbox thread, with the caption as the message and the screenshots and recordings attached below it. You approve with the Approve button, a 👍 or ✅ reaction, or an approval word; anything else, such as Send Feedback with a marked-up screenshot, is feedback. Plannotator brings your answer to the agent session that sent the proof, so `sigillum send` and `sigillum wait` print `REPLY_IN_INBOX`, the agent ends its turn instead of waiting, and no listener runs. `claude -p`, `codex exec` and sessions without the Plannotator integration are never woken: they read the thread later, as the skill says. The setting `[plannotator] bin` names the Plannotator CLI.

## Connect your agents

```sh
sigillum install claude    # Claude Code plugin (skill + hooks), user scope
sigillum install codex     # hooks in ~/.codex/hooks.json + skill in ~/.agents/skills
sigillum install pi        # Pi extension + skill in ~/.agents/skills
```

Each agent gets the `sigillum` skill, which tells it when proof is needed and how to capture, review, send and wait. The hooks are on in every git repository. To turn them off in one repository, add its root to `disabled_projects`.

## Try it

Run these commands inside any git repository. They capture a web page, send it as proof for that repository and wait for your reply:

```sh
shot=$(sigillum capture web --url https://example.com)
sigillum send "$shot" --summary "sigillum test"
sigillum wait
```

With the local backend, `sigillum send` prints `SHOW_IN_CHAT` with the path of the capture, and `sigillum wait` prints the same block at once. With the hermes and telegram backends, the photo arrives in a new topic named after the repository. Reply `ok` in the topic, and `sigillum wait` prints `APPROVED`. With the plannotator backend, `sigillum send` prints `REPLY_IN_INBOX`, and the answer arrives from the Inbox.

## How it works

```text
agent finishes a task
  └─ stop hook (sigillum hook stop): files changed and no proof yet? → block with instructions
       └─ agent builds and runs the app
            └─ sigillum capture / record  (iOS simulator, Android device, web page, macOS window)
                 └─ sigillum review  → agent checks the capture against the task and for UI glitches; wrong? fix, rebuild, recapture
                 └─ sigillum send
                      ├─ local backend: prints SHOW_IN_CHAT → the agent recaps the proof in its chat
                      │    └─ your next message in the chat is the answer
                      └─ hermes or telegram backend: Telegram topic "<project>" (one per repository; worktrees share their main repository's topic)
                           └─ you reply: "ok", 👍, an annotated photo, a voice note
                                └─ Hermes plugin or sigillum listen → inbox (~/.local/state/sigillum/inbox)
                                     └─ sigillum wait → APPROVED | FEEDBACK … | NO_FEEDBACK
                                     └─ reply after the wait ended? the open session wakes with it (sigillum hook rewake), or sigillum wake resumes a closed one
```

With the plannotator backend, the proof becomes an Inbox thread instead, and Plannotator, not sigillum, brings your answer to the agent.

When an agent tries to finish a task that changed files, the stop hook blocks it until it sends proof or skips. If the change is not visible (a refactor, tests or docs), the agent runs `sigillum skip "<reason>"`, and the hook lets it finish.

In a repository with no user interface (a CLI, a library or a server), the agent runs `sigillum skip --no-ui "<reason>"` once. The hooks then stop asking in that repository. `sigillum ui on` turns them back on.

A tool that launches agent sessions and checks their work itself can set `SIGILLUM_DEFER_PROOF=1` in a session's environment. The stop hook then never blocks that session, and the launcher asks the agent for proof when the work is ready. Only the value `1` turns this on. `sigillum send`, `sigillum skip` and `sigillum wait` work as usual.

### Waiting for your reply

With the hermes and telegram backends, after the agent sends proof, it runs `sigillum wait`. If it skips the wait, the stop hook asks for it once. Claude Code runs the wait as a background command with `--background`, for up to `background_wait_timeout` (at most 115 minutes). Codex and Pi wait in the foreground for `wait_timeout`.

You can also answer in the Claude Code chat while the background wait runs. The prompt hook (`sigillum hook prompt`) then stops the wait, which prints `RESOLVED_IN_CHAT`, and the proof gets a 👌 reaction in the topic.

With the local backend, `send` prints `SHOW_IN_CHAT` instead, and the agent recaps the proof in its chat without a wait. Your next message is the answer.

With the plannotator backend, `send` and `sigillum wait` print `REPLY_IN_INBOX`, and the agent ends its turn without a wait. Plannotator brings your answer into the session.

### Replies after the wait ended

With the hermes and telegram backends, sigillum keeps a reply that arrives when no wait is listening. While a Claude Code or Pi session is still open, `sigillum hook rewake` waits in the background and wakes that chat with the reply. Claude Code runs it as an `asyncRewake` hook after each turn, and the Pi extension keeps one running per session.

If the session is closed, the Hermes plugin or the listener starts `sigillum wake`. This command resumes the session that sent the proof and gives it the reply as its next instruction. It runs `claude --bg --resume`, `codex exec resume` or `pi -p --session`, depending on the agent.

Wake never resumes a Claude Code session that is open in a chat without a listening rewake hook, because that would start a second copy of the session. The reply waits until the chat's next turn ends. Set `[wake] disabled = true` to leave late replies for `sigillum inbox` instead.

## Desktop capture

sigillum captures macOS windows and displays through `SigillumCapture.app`, a small helper app built on ScreenCaptureKit. The helper holds the Screen Recording permission itself, so sigillum can capture from any terminal or agent.

1. Install the helper. Homebrew installs it together with sigillum. In a checkout, run `script/build-helper.sh`, which builds `helper/build/SigillumCapture.app`.
2. Grant it Screen Recording once. Open System Settings → Privacy & Security → Screen & System Audio Recording, click **+** and add `SigillumCapture.app`. macOS can refuse the first capture without a prompt and without listing the app (`The user declined TCCs for application, window, display capture`). Add the app with **+** instead of waiting for a prompt.
3. Capture:

   ```sh
   sigillum capture desktop --bundle-id com.apple.finder
   sigillum record start desktop --window-title "My App"
   sigillum record stop desktop
   ```

You choose the window or display with one of three flags. Each capture keeps the real pixel size of the display it comes from.

| Flag | Captures |
|---|---|
| `--bundle-id <id>` | the largest on-screen window of that app |
| `--window-title <text>` | the first on-screen window whose title contains the text |
| `--display main` | the whole main display |

sigillum searches five places for the helper and uses the first one it finds:

1. It checks the path in `helper_app` in the config.
2. It checks `../libexec/SigillumCapture.app` next to the sigillum binary, where Homebrew installs the helper.
3. It checks `/Applications/SigillumCapture.app`.
4. It checks the path in `$SIGILLUM_HELPER_APP`.
5. It checks `helper/build/SigillumCapture.app` under the working directory.

Desktop capture needs an unlocked login session. On a locked screen, ScreenCaptureKit is expected to return a black image, and sigillum rejects screenshots that are almost entirely black. If the Mac cannot stay unlocked, render the UI offscreen instead, for example as a web build captured with `sigillum capture web`.

Ad-hoc signed development builds are expected to need the Screen Recording grant again after every rebuild, because macOS ties the grant to the code signature. Notarized release builds are expected to keep it across updates. Neither behaviour has been verified yet.

## Commands

Agents run most of these commands themselves. You run `install`, `uninstall`, `inbox` and `ui` yourself, and the commands in [Try it](#try-it) when you test sigillum.

- The `sigillum capture <ios|android|web|desktop>` command takes a screenshot. The `sigillum capture suggest` command prints the captures that worked before in this repository.
- The `sigillum record` commands record a video. The agent starts the recording with `sigillum record start <platform>` and stops it with `sigillum record stop <platform>`, or it passes `--seconds` to stop after that many seconds. The video can have any length, but `sigillum send` refuses files over 50 MB, Telegram's upload limit, on every backend. On Android, sigillum joins several `screenrecord` segments, because that tool stops after three minutes.
- The `sigillum review <files…>` command shows the agent its own capture before it sends it. The command lists screenshots and cuts recordings into frames under the captures directory. Then it prints what to check: the requested change, clipped text, padding, alignment and glitches.
- The `sigillum send <files…> --summary "…"` command sends screenshots or recordings to the project's topic. With the local backend, it keeps the files and prints `SHOW_IN_CHAT` instead. With the plannotator backend, it prints `REPLY_IN_INBOX`, and the answer arrives from the Inbox. The caption has four lines: the summary, project · branch · commit, the build time and agent, and the proof id. The rules for agents follow this list.
- The `sigillum wait [PROOF_ID]` command waits for the reply to the latest proof. It prints `APPROVED`, a `FEEDBACK` block (text, transcripts and `media:` paths) or `NO_FEEDBACK`. For a proof kept by the local backend, it prints `SHOW_IN_CHAT`; for a plannotator proof, `REPLY_IN_INBOX`. With `--background`, it waits up to `background_wait_timeout`. With `--cancel`, it stops a running wait because the user answered in the agent's chat, and that wait prints `RESOLVED_IN_CHAT`.
- The `sigillum wake <PROOF_ID>` command resumes the agent session that sent a proof with the replies that no wait picked up. The reply writers start it, and it logs to `~/.local/state/sigillum/wake`. Details follow this list.
- The `sigillum inbox` command prints the unread replies to every proof of this repository. With `--peek`, it keeps the replies unread.
- The `sigillum skip "<reason>"` command marks the current changes as not visible to users. With `--no-ui`, it also marks the whole repository as having no user interface.
- The `sigillum ui` command shows whether this repository counts as having a UI. The `sigillum ui off "<reason>"` and `sigillum ui on` commands change that setting.
- The `sigillum hook <session-start|stop|prompt> --agent <claude|codex|pi>` command runs the agent hooks. The install command sets them up, and the `prompt` hook is the UserPromptSubmit hook of Claude Code.
- The `sigillum hook rewake --agent <claude|pi>` command waits for late replies to the proofs of a session while its agent runs. When a reply arrives, the command prints it on stderr and exits with status 2, and the agent wakes the open session with it. Claude Code runs this command as an `asyncRewake` hook on SessionStart and Stop, and the Pi extension starts it.
- The `sigillum install <claude|codex|pi|hermes|listener>` command connects sigillum to an agent, to Hermes or to the listener LaunchAgent. The `sigillum uninstall <…>` command removes it.
- The `sigillum listen` command polls Telegram for replies when you use the telegram backend.
- The `sigillum version` command prints the version.

When an agent runs `send` with `--agent`, the command checks the files:

- Every file must come from `sigillum capture` or `sigillum record`. The `--external "<tool>"` flag allows a real capture of the running app from another tool, such as `adb exec-out screencap` or `xcrun simctl io booted screenshot`. The caption then names that tool.
- The `--offscreen "<why>"` flag allows an offscreen render, and the caption labels it. You cannot combine `--offscreen` with `--external`.
- The agent must have run `sigillum review` on every file in its current state. A new capture needs a new review.
- The agent must pass `--platforms` with every platform the change affects, and the files must include a capture of each one. Files from `sigillum capture` and `sigillum record` carry their platform. Label any other file as `<platform>=<file>`. The caption's build line lists the platforms.

The `--project <name>` flag sends to the topic of that project instead of the repository's topic, and replies there come back to the sending session.

With the plannotator backend, `--reply-to <thread id>` posts the proof as a reply in an existing Inbox thread (for example the thread where the agent sent its plan) instead of opening a new one.

The wake command leaves the replies to the session's `sigillum hook rewake` when one is listening. If the session is a Claude Code background session that has finished its turn, wake stops it first and keeps its conversation. The resume then continues that session instead of starting a copy. Replies that reach an agent through `wait` or `wake` get a 👀 reaction, so you can see that the agent picked them up.

## Troubleshooting

- If the agent runs over SSH or from a background launchd session, the `security` tool cannot read the Keychain item and exits with status 36. Put the token in a mode-600 file and set `hermes.token_file` or `telegram.token_file` to its path.
- If desktop captures fail with `declined TCCs`, add `SigillumCapture.app` by hand under Screen & System Audio Recording, as described in [Desktop capture](#desktop-capture).
- If sigillum rejects a desktop screenshot as black, the screen is probably locked. Unlock it, or capture an offscreen render.
- If topics are not created, check that the bot has topics turned on (private chat) or that it is an admin that can manage topics (group).
- If sigillum stopped posting to Telegram after an update, your config has no `backend` line, and the default is now `local`. Add `backend = "hermes"` or `backend = "telegram"`. Replies that arrived in the meantime are in `sigillum inbox`.
- If replies never arrive with the telegram backend, check that `sigillum listen` runs and that no other client polls the same bot.
- With the plannotator backend, `sigillum send` passes on Plannotator's error codes:
  - `inbox_not_running`: run `plannotator inbox --open` once.
  - `inbox_off`: the Inbox was turned off in that agent session; turn it back on there.
  - `inbox_no_answer`: the Inbox did not answer within its timeout, and the message may already be there. Before sending again, run `plannotator inbox call read_thread '{"asked_by":"anyone","project_path":"<repository root>"}'` and look for a thread with the same subject.
  - `session_ambiguous`: the agent's shell carries two agent identities; unset the variable the error names.

## Privacy

- sigillum stores proof records, replies with their photos and voice notes, capture memory and a capped log under `~/.local/state/sigillum`. It deletes read replies after 30 days and keeps unread replies.
- With the hermes and telegram backends, sigillum sends media and captions only to Telegram. With the exec backend, it sends them only to your command. sigillum also downloads the Telegram files attached to your replies. Nothing else leaves the machine.
- With the plannotator backend, sigillum hands the captions and file paths to the Plannotator CLI on this Mac. The Inbox keeps a copy of every attached capture in Plannotator's data folder, and you can publish the Inbox window on your tailnet.
- With the local backend, sigillum uploads nothing: the files stay on this Mac, and the agent gets only the caption and file paths for its recap. On every backend, the agent opens the capture to review it, so its model provider can see it.
- sigillum reads bot tokens from the environment, the Keychain or a mode-600 file at the moment it needs them. It never writes or logs them.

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

sigillum is released under the MIT license. See [LICENSE](LICENSE).
