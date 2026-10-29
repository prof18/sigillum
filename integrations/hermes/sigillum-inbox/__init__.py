"""Hermes plugin: stores replies in sigillum proof topics in sigillum's inbox.

A message that answers a proof (a reply to one of its messages, or any message
in a known proof topic) is copied to STATE_DIR/inbox/<proof-id>/ and dropped
from Hermes's normal handling, so Hermes never chats in proof topics. Writers
store raw content only; `sigillum wait` and `sigillum inbox` classify it.
"""

from __future__ import annotations

import json
import logging
import os
import re
import shutil
import tempfile
import threading
import time
import tomllib
import subprocess
from datetime import datetime, timezone

log = logging.getLogger("sigillum-inbox")

SKIP = {"action": "skip", "reason": "sigillum"}
NOT_ALLOWED = {"action": "skip", "reason": "sigillum: sender not allowed"}
MEDIA_EXTS = {".jpg", ".jpeg", ".png", ".webp", ".mp4", ".ogg", ".oga", ".m4a", ".mp3"}
AUDIO_EXTS = {".ogg", ".oga", ".m4a", ".mp3"}
NOT_TRANSCRIBED = "[voice note, not transcribed]"

# `sigillum install hermes` fills in the binary's absolute path.
SIGILLUM_BIN = os.environ.get("SIGILLUM_BIN") or "@SIGILLUM_BIN@"

# Tests replace these; None resolves Hermes's transcribers on first use.
TRANSCRIBE = None
FALLBACK = None

_TIME_RE = re.compile(r"^(\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d)(\.\d+)?(Z|[+-]\d\d:\d\d)$")


def config_path() -> str:
    return os.environ.get("SIGILLUM_CONFIG") or os.path.expanduser("~/.config/sigillum/config.toml")


def state_dir() -> str:
    return os.environ.get("SIGILLUM_STATE_DIR") or os.path.expanduser("~/.local/state/sigillum")


def load_config() -> dict:
    try:
        with open(config_path(), "rb") as f:
            return tomllib.load(f)
    except FileNotFoundError:
        return {}


def parse_time(value) -> datetime:
    """Parse Go's RFC 3339 output (up to nanoseconds, Z or an offset)."""
    m = _TIME_RE.match(value or "")
    if not m:
        return datetime.min.replace(tzinfo=timezone.utc)
    frac = (m.group(2) or "")[:7]
    zone = "+00:00" if m.group(3) == "Z" else m.group(3)
    return datetime.fromisoformat(m.group(1) + frac + zone)


def load_proofs(state: str) -> list[dict]:
    """Every readable proof record, newest first."""
    d = os.path.join(state, "proofs")
    try:
        names = os.listdir(d)
    except FileNotFoundError:
        return []
    out = []
    for name in names:
        if not name.endswith(".json"):
            continue
        try:
            with open(os.path.join(d, name), encoding="utf-8") as f:
                rec = json.load(f)
        except (OSError, ValueError):
            continue
        if isinstance(rec, dict) and rec.get("id"):
            out.append(rec)
    out.sort(key=lambda r: parse_time(r.get("sent_at")), reverse=True)
    return out


def read_threads(state: str) -> dict:
    try:
        with open(os.path.join(state, "threads.json"), encoding="utf-8") as f:
            return json.load(f)
    except FileNotFoundError:
        return {}


def write_atomic(path: str, data: bytes) -> None:
    fd, tmp = tempfile.mkstemp(dir=os.path.dirname(path), suffix=".tmp")
    try:
        with os.fdopen(fd, "wb") as f:
            f.write(data)
        os.replace(tmp, path)
    except BaseException:
        try:
            os.unlink(tmp)
        except OSError:
            pass
        raise


def learn_thread(state: str, thread: str, project: str) -> None:
    threads = read_threads(state)
    if threads.get(thread) == project:
        return
    threads[thread] = project
    os.makedirs(state, mode=0o700, exist_ok=True)
    data = json.dumps(threads, indent=2, sort_keys=True, ensure_ascii=False) + "\n"
    write_atomic(os.path.join(state, "threads.json"), data.encode())


def match(state: str, topics: dict, chat_id: str, reply_to: str, thread: str):
    """Same rule as Go's inbox.Match: reply to a proof message, else the newest
    proof in this chat of the project whose topic the message is in, else None.
    Returns (proof, matched_by_reply); learning the thread is the caller's job,
    once the sender is known to be allowed."""
    proofs = load_proofs(state)
    if reply_to:
        for rec in proofs:
            if str(rec.get("chat_id")) == chat_id and reply_to in [str(i) for i in rec.get("message_ids") or []]:
                return rec, True
    if not thread:
        return None, False
    project = ""
    for rec in proofs:
        if str(rec.get("chat_id")) == chat_id and str(rec.get("thread_id") or "") == thread:
            project = rec.get("project", "")
            break
    if not project:
        for name, value in (topics or {}).items():
            if str(value) == thread:
                project = name
                break
    if not project:
        project = read_threads(state).get(thread, "")
    if not project:
        return None, False
    for rec in proofs:
        if rec.get("project") == project and str(rec.get("chat_id")) == chat_id:
            return rec, False
    return None, False


def transcribe(path: str) -> str:
    """Transcribe exactly as Hermes's gateway does for its own voice messages:
    the configured STT with source "gateway", then local STT if that fails."""
    fn, fallback = TRANSCRIBE, FALLBACK
    if fn is None:
        from tools.transcription_tools import transcribe_audio as fn
    try:
        result = fn(path, None, "gateway")
        if not (result or {}).get("success"):
            if fallback is None and TRANSCRIBE is None:
                from tools.transcription_tools import transcribe_audio_local_fallback as fallback
            if fallback is not None:
                result = fallback(path)
    except Exception:
        log.exception("sigillum-inbox: transcription failed")
        return NOT_TRANSCRIBED
    transcript = (result or {}).get("transcript") or ""
    if (result or {}).get("success") and transcript.strip():
        return "[voice] " + transcript.strip()
    return NOT_TRANSCRIBED


def write_entry(inbox: str, entry: dict, nanos: int) -> None:
    """Write <nanos>.json via a .tmp file; link() never overwrites an entry."""
    data = (json.dumps(entry, indent=2, ensure_ascii=False) + "\n").encode()
    fd, tmp = tempfile.mkstemp(dir=inbox, suffix=".tmp")
    try:
        with os.fdopen(fd, "wb") as f:
            f.write(data)
        while True:
            try:
                os.link(tmp, os.path.join(inbox, f"{nanos}.json"))
                return
            except FileExistsError:
                nanos += 1
    finally:
        os.unlink(tmp)


def wake(proof_id: str) -> None:
    """Start `sigillum wake` detached: it resumes the agent that sent the proof
    when no `sigillum wait` is listening for the reply."""
    if SIGILLUM_BIN.startswith("@"):
        return
    try:
        subprocess.Popen(
            [SIGILLUM_BIN, "wake", proof_id],
            stdin=subprocess.DEVNULL,
            stdout=subprocess.DEVNULL,
            stderr=subprocess.DEVNULL,
            start_new_session=True,
        )
    except OSError:
        log.exception("sigillum-inbox: could not start sigillum wake")


_pending: list[threading.Thread] = []


def spawn(fn) -> None:
    """Run fn off Hermes's event loop: hooks are called synchronously there."""
    t = threading.Thread(target=fn, name="sigillum-inbox")
    _pending[:] = [p for p in _pending if p.is_alive()]
    _pending.append(t)
    t.start()


def drain() -> None:
    """Wait for background transcriptions (tests)."""
    for t in list(_pending):
        t.join()


def store(state: str, proof: dict, event, source) -> None:
    nanos = time.time_ns()
    inbox = os.path.join(state, "inbox", proof["id"])
    os.makedirs(inbox, mode=0o700, exist_ok=True)
    texts = [event.text] if (event.text or "").strip() else []
    media = []
    audio = []
    types = list(getattr(event, "media_types", None) or [])
    for n, src in enumerate(getattr(event, "media_urls", None) or []):
        ext = os.path.splitext(src)[1].lower()
        if ext not in MEDIA_EXTS:
            ext = ".bin"
        dest = os.path.join(inbox, f"{nanos}-{n}{ext}")
        shutil.copyfile(src, dest)
        media.append(dest)
        kind = types[n] if n < len(types) else ""
        if str(kind).startswith("audio/") or (not kind and ext in AUDIO_EXTS):
            audio.append(dest)
    entry = {
        "proof_id": proof["id"],
        "text": "\n".join(texts),
        "reaction": "",
        "media": media,
        "from_user_id": str(source.user_id),
        "message_id": str(getattr(event, "message_id", None) or getattr(source, "message_id", None) or ""),
        "received_at": datetime.now(timezone.utc).isoformat(),
        "read_at": None,
    }
    if not audio:
        write_entry(inbox, entry, nanos)
        wake(proof["id"])
        return

    # Tell `sigillum wait` a reply is on its way while the voice note is
    # transcribed, so it does not return with only the earlier messages.
    marker = os.path.join(inbox, f"{nanos}.pending")
    with open(marker, "w", encoding="utf-8"):
        pass

    def finish():
        try:
            entry["text"] = "\n".join(texts + [transcribe(p) for p in audio])
            write_entry(inbox, entry, nanos)
        except Exception:
            log.exception("sigillum-inbox: could not store a voice reply")
        finally:
            try:
                os.unlink(marker)
            except FileNotFoundError:
                pass
            except OSError:
                log.exception("sigillum-inbox: could not remove %s", marker)
            wake(proof["id"])

    spawn(finish)


def on_dispatch(event=None, **_kwargs):
    matched = False
    try:
        source = event.source
        platform = getattr(source.platform, "value", source.platform)
        if platform != "telegram":
            return None
        cfg = load_config()
        chat_id = str((cfg.get("hermes") or {}).get("chat_id") or "")
        if not chat_id or str(source.chat_id) != chat_id:
            return None
        state = state_dir()
        reply_to = str(getattr(event, "reply_to_message_id", None) or "")
        thread = str(getattr(source, "thread_id", None) or "")
        proof, by_reply = match(state, cfg.get("topics") or {}, chat_id, reply_to, thread)
        if proof is None:
            return None
        matched = True
        allowed = {str(u) for u in cfg.get("allowed_user_ids") or []}
        if str(source.user_id) not in allowed:
            return NOT_ALLOWED
        if by_reply and not proof.get("thread_id") and thread:
            learn_thread(state, thread, proof.get("project", ""))
        store(state, proof, event, source)
    except Exception:
        log.exception("sigillum-inbox: could not handle a Telegram message")
        if not matched:
            return None
    return SKIP


_warned_reaction_chat = False


def on_platform_event(platform=None, event_type=None, payload=None, **_kwargs):
    """Store a reaction on a proof message as an inbox entry.

    Hermes's reaction payload carries no user id, so a reaction counts only in
    a private chat with an allowed user: there the only possible reactor
    besides the bot is that user."""
    global _warned_reaction_chat
    try:
        if platform != "telegram" or event_type != "reaction" or not isinstance(payload, dict):
            return
        cfg = load_config()
        chat_id = str((cfg.get("hermes") or {}).get("chat_id") or "")
        if not chat_id or str(payload.get("chat_id")) != chat_id:
            return
        allowed = {str(u) for u in cfg.get("allowed_user_ids") or []}
        if not chat_id.isdigit() or chat_id not in allowed:
            if not _warned_reaction_chat:
                log.warning("sigillum-inbox: hermes reactions need a private chat with an allowed user; ignoring reactions in %s", chat_id)
                _warned_reaction_chat = True
            return
        emojis = payload.get("emojis") or []
        message_id = str(payload.get("message_id") or "")
        if not emojis or not message_id:
            return
        state = state_dir()
        for rec in load_proofs(state):
            if str(rec.get("chat_id")) == chat_id and message_id in [str(i) for i in rec.get("message_ids") or []]:
                nanos = time.time_ns()
                inbox = os.path.join(state, "inbox", rec["id"])
                os.makedirs(inbox, mode=0o700, exist_ok=True)
                write_entry(inbox, {
                    "proof_id": rec["id"],
                    "text": "",
                    "reaction": str(emojis[0]),
                    "media": [],
                    "from_user_id": chat_id,
                    "message_id": message_id,
                    "received_at": datetime.now(timezone.utc).isoformat(),
                    "read_at": None,
                }, nanos)
                wake(rec["id"])
                return
    except Exception:
        log.exception("sigillum-inbox: could not handle a Telegram reaction")


def register(ctx):
    ctx.register_hook("pre_gateway_dispatch", on_dispatch)
    ctx.register_hook("gateway_platform_event", on_platform_event)
