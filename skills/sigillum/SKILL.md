---
name: sigillum
description: Show the user visual proof of user-visible changes, in the chat, on their phone or in the Plannotator Inbox, and read their feedback. Use when finishing a task that changed files, when a sigillum hook asks for proof, and at the start of work in a repository to read pending feedback.
---

# sigillum

When a task changes something a user of the app can see, show the user the real running app: a screenshot or a short recording. Depending on the setup, the proof goes to the project's Telegram topic or to the Plannotator Inbox and their reply comes back to you, or you show it in this chat and their next message is the answer.

## 1. Start of work

- Run `sigillum inbox` in the repository.
- Treat unread feedback as instructions from the user for this repository.
- When sigillum's config (`~/.config/sigillum/config.toml`) has `backend = "plannotator"`, check for answers no session received: run `plannotator inbox call read_thread '{"asked_by":"anyone","project_path":"<main checkout of this repository>"}'` (without `project_path` it lists the folder the session started in); for each row with `unread: true` whose subject starts with this repository's name and `: `, run `plannotator inbox call read_thread '{"thread_id":"<id>"}'` and act on the user's newest message as section 8 says for `REPLY_IN_INBOX`.

## 2. Visible or not

- A change is visible when a user would notice it in the running app: screens, layout, copy, flows, animation, and data or API changes that change what the app shows.
- A change is not visible when it touches only refactors, tests, docs, tooling, build config, or backend work with no effect on the UI.
- When unsure, treat it as visible.

## 3. Capture

- Build fresh from the current tree first.
- Run the real app. Never render a single component or view from code, and never send your own screenshots: `sigillum send` only accepts files made by `sigillum capture` or `sigillum record`, with two exceptions: a real capture of the whole running app taken by another tool (for example `adb exec-out screencap`, `xcrun simctl io booted screenshot`), sent with `--external "<tool>"` so the caption says which tool took it, and the desktop rule below.
- Choose the device yourself. If the project or its agent instructions name a tool for booting or leasing devices, use it.
- Run `sigillum capture suggest` to reuse what worked last time.
- When capturing, pass `--launch "<build and run command>"` and `--app-id <bundle id or package>`, so the next session can reuse them.
- For a static change, run `sigillum capture <platform> …` to take a screenshot. The platform is ios, android, web or desktop.
- For a flow or an animation, run `sigillum record start <platform> …`, drive the flow, then run `sigillum record stop <platform>`. There is no length limit, but `sigillum send` refuses files over 50 MB.
- Capture the whole screen, window or page.
- Every platform the change affects needs its own capture. A change on several platforms (shared code, or edits for Android, iOS, desktop, web or anything else the project runs on) needs one capture per platform, all in the same send: proof from one platform does not stand in for the others. If one platform cannot be captured, say which and why in `--summary`.
- Keep capture files out of the repository: use the default output paths. A capture saved inside the repository changes the working tree and triggers the hook again.

## 4. Data

- Prefer the project's demo or seed data.
- Real data is fine when none exists, unless it shows secrets, tokens, private messages or other people's personal data. Then skip, with that reason.

## 5. Desktop

- Use `sigillum capture desktop --bundle-id <bundle id>`. It needs an unlocked screen.
- Only if it fails because the screen is locked: render the whole window offscreen at 2x scale (Compose `ImageComposeScene`, SwiftUI `ImageRenderer`), then send it with `--offscreen "<why the real app could not be captured>"`; the caption then says it is an offscreen render. Never combine `--offscreen` with `--external`.

## 6. Review before sending

Use the capture to check your own work before the user sees it.

- Run `sigillum review FILES` on everything you are about to send. Screenshots are listed as they are; recordings are cut into frames (about one a second). Open every image it prints and look at it yourself.
- Check the capture against what the user asked for. It must show the right screen, the requested change and the behaviour and data you expect. A recording must cover every step of the flow.
- Check the capture for anything off in the UI:
  - Look for clipped, truncated or overlapping text, and for misaligned elements.
  - Look for uneven or misplaced padding and margins, and for wrong colours, contrast or theme.
  - Look for broken, stretched or missing images and icons, and for glitches, flicker or layout jumps between frames.
  - Look for content hidden under the status bar, notch, navigation bar or keyboard.
  - Look for stale screens, error pages or spinners where content should be.
- If anything is wrong or looks off, do not send. Fix the code, rebuild, capture again and review again. Repeat until the capture shows the change done right. Fix visual problems your change caused or exposed even when the task did not mention them; for an unrelated problem that was already there, mention it in `--summary` instead of fixing it.
- The send command refuses a file that `sigillum review` has not shown you. It also refuses a file you captured again after its review.

## 7. Send

- Only after the review passed, run `sigillum send FILES --platforms <every affected platform, comma-separated> --summary "<what changed, one line>" --agent <claude|codex|pi> --session <id> --built-at <time the build finished>`.
- If `send` prints `SHOW_IN_CHAT`, the proof stays on this Mac: skip the wait and do what section 8 says for `SHOW_IN_CHAT`.
- If `send` prints `REPLY_IN_INBOX`, skip the wait and do what section 8 says for `REPLY_IN_INBOX`.
- `send` refuses when a platform in `--platforms` has no capture. It knows the platform of files from `sigillum capture` and `sigillum record`; label any other file as `<platform>=<file>` (for example `desktop=/path/shot.png` with `--external`).
- Take `--agent` and `--session` from the hook message when you have one.
- When you already have a Plannotator Inbox thread for this work (your instructions say so, or you sent the plan there), add `--reply-to <its thread id>` so the proof is a reply in that thread instead of a new thread. It works only with the plannotator backend.

## 8. Wait

- Run `sigillum wait` right after every send that printed neither `SHOW_IN_CHAT` nor `REPLY_IN_INBOX`. Do not finish the task before the wait returns.
- In Claude Code, run `sigillum wait --background` as a background command with a timeout of 7200000 ms. In Codex and Pi, run `sigillum wait` in the foreground and give the shell tool a timeout of at least 31 minutes when you set one.
- `APPROVED`: done.
- `FEEDBACK`: apply it as the user's next instruction (open the listed media files to see annotations), then send new proof.
- `NO_FEEDBACK` or `NO_REPLY_CHANNEL`: finish normally. A reply that comes later resumes your session with it.
- `RESOLVED_IN_CHAT`: the user wrote to you in the chat, so the wait stopped. Their chat message is the answer; act on it. If you answer the proof in chat without that hook (for example after asking the user there), run `sigillum wait --cancel`.
- `SHOW_IN_CHAT`: end your turn with a short recap: what changed (the summary), the project, branch and platforms from the caption, and every `file:` path in full, as a clickable link where the chat supports links. Ask the user to approve it or say what to change. Their next message is the answer: an approval means done, anything else is feedback to apply before sending new proof.
- `REPLY_IN_INBOX`: the proof went to the Plannotator Inbox, in the thread named on the `thread` line that follows it in `send`'s output. Do not run `sigillum wait`. End your turn with one line saying the proof waits in the Inbox. Plannotator brings the user's answer into this session as a message that starts with `Plannotator Inbox:`; its `[Thread …]` or `[thread …]` line names the thread.
- When that answer is in a thread the proof opened: an Approve verdict (`I approved <file>.`), a 👍 or ✅ reaction (`The person reacted 👍 … Take it as a go.`), or a reply that is only an approval word (placet, ok, lgtm, va bene, perfetto) means done. Archive the thread with the Inbox tool's `resolve_message`, or with `plannotator inbox call resolve_message '{"message_id":"<thread id>"}'`.
- Anything else (Send Feedback, which starts `I reviewed <file> and I am asking for changes`, annotations, marked-up images, video comments, other words) is feedback: apply it, then send new proof, which opens a new thread. Archive the old thread after the new send.
- When you sent the proof with `--reply-to`, the thread is yours, not the proof's: an approval means the proof is done but never archive the thread for it, and send new proof after feedback with the same `--reply-to`.
- If the user answers the proof in this chat instead, act on it and archive the thread the same way, unless you sent it with `--reply-to`.
- If you resume work and no answer came, list the threads as section 1 says and act on unread threads whose subject starts with this repository's name and `: `. Runs that Plannotator cannot wake (`claude -p`, `codex exec`, a closed session) get the answer this way.

## 9. Skip

- Run `sigillum skip "<reason>"` when the change is not visible, or when capture is impossible and fixing that is outside the task.
- When the repository has no user interface at all (a CLI, a library, a server, infrastructure, a docs or notes repository), run `sigillum skip --no-ui "<reason>"` instead: sigillum then stops asking for proof in this repository. Do not use it for an app whose current change merely happens to be invisible.
- If a repository marked with `--no-ui` later gets a user interface, run `sigillum ui on` so the hooks ask for proof again.
- When `SIGILLUM_DEFER_PROOF=1` is set in your environment, the stop hook does not ask you for proof: whoever started your session decides when it is due. Send proof as soon as they ask for it, and do not run `sigillum skip` only because the hook stayed silent.
