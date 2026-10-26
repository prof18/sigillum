# sigillum

sigillum makes coding agents (Claude Code, Codex, Pi) send visual proof of what they built. When a task changes something a user can see, the agent captures the real running app (a screenshot or a short mp4) and sends it to a Telegram topic for that project. You approve with a word or a 👍 reaction, or reply with feedback (text, an annotated photo, a voice note), and the reply reaches the same agent session.

Status: early development.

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
