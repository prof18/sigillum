import { spawn, type ChildProcess } from "node:child_process";
import type { ExtensionAPI } from "@earendil-works/pi-coding-agent";

const BIN = process.env.SIGILLUM_BIN ?? "@SIGILLUM_BIN@";
const TIMEOUT_MS = 15_000;
// `sigillum hook rewake` exits with this after printing the replies to stderr.
const REWAKE_EXIT = 2;
const REWAKE_PREFIX = "sigillum: the user replied";
const MAX_PROMPT = 64 * 1024;

type Ctx = { cwd: string; sessionManager: { getSessionId(): string } };

export default function (pi: ExtensionAPI) {
  const args = (event: string, ctx: Ctx) =>
    ["hook", event, "--agent", "pi", "--session-id", ctx.sessionManager.getSessionId(), "--cwd", ctx.cwd];

  // One `sigillum hook rewake` per session waits for replies that come after
  // the agent stopped waiting, and the session gets them as a new turn.
  let listener: ChildProcess | undefined;
  const stopListening = () => {
    if (listener && listener.exitCode === null) listener.kill("SIGTERM");
    listener = undefined;
  };
  const listen = (ctx: Ctx) => {
    if (listener) return;
    const proc = spawn(BIN, ["hook", "rewake", "--agent", "pi", "--session-id", ctx.sessionManager.getSessionId()], {
      cwd: ctx.cwd,
      stdio: ["ignore", "ignore", "pipe"],
    });
    listener = proc;
    let prompt = "";
    proc.stderr?.setEncoding("utf8");
    proc.stderr?.on("data", (chunk: string) => {
      if (prompt.length < MAX_PROMPT) prompt += chunk;
    });
    proc.on("error", () => {
      if (listener === proc) listener = undefined;
    });
    proc.on("exit", (code) => {
      if (listener !== proc) return;
      listener = undefined;
      if (code !== REWAKE_EXIT || !prompt.startsWith(REWAKE_PREFIX)) return;
      pi.sendMessage(
        { customType: "sigillum", content: prompt.trim(), display: true },
        { triggerTurn: true, deliverAs: "steer" },
      );
    });
  };

  pi.on("session_start", async (_event, ctx) => {
    stopListening();
    process.removeListener("exit", stopListening);
    process.once("exit", stopListening);
    await pi.exec(BIN, args("session-start", ctx), { timeout: TIMEOUT_MS }).catch(() => undefined);
    listen(ctx);
  });

  pi.on("agent_end", async (_event, ctx) => {
    listen(ctx);
  });

  pi.on("session_shutdown", async () => {
    stopListening();
    process.removeListener("exit", stopListening);
  });

  pi.on("agent_before_settle", async (_event, ctx) => {
    const result = await pi.exec(BIN, args("stop", ctx), { timeout: TIMEOUT_MS }).catch(() => undefined);
    if (!result || result.code !== 0) return undefined;
    let out: { decision?: string; reason?: string };
    try { out = JSON.parse(result.stdout); } catch { return undefined; }
    if (out.decision !== "block" || !out.reason) return undefined;
    return {
      continue: true,
      entries: [{ type: "custom_message", customType: "sigillum", content: out.reason, display: true }],
    };
  });
}
