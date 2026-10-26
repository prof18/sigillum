import type { ExtensionAPI } from "@earendil-works/pi-coding-agent";

const BIN = process.env.SIGILLUM_BIN ?? "@SIGILLUM_BIN@";
const TIMEOUT_MS = 15_000;

export default function (pi: ExtensionAPI) {
  const args = (event: string, ctx: { cwd: string; sessionManager: { getSessionId(): string } }) =>
    ["hook", event, "--agent", "pi", "--session-id", ctx.sessionManager.getSessionId(), "--cwd", ctx.cwd];

  pi.on("session_start", async (_event, ctx) => {
    await pi.exec(BIN, args("session-start", ctx), { timeout: TIMEOUT_MS }).catch(() => undefined);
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
