import importlib.util
import json
import os
import stat
import sys
import tempfile
import threading
import unittest
from pathlib import Path
from types import SimpleNamespace
from unittest import mock

HERE = Path(__file__).resolve().parent
spec = importlib.util.spec_from_file_location("sigillum_inbox", HERE / "__init__.py")
plugin = importlib.util.module_from_spec(spec)
sys.modules["sigillum_inbox"] = plugin
spec.loader.exec_module(plugin)

CHAT = "111111111"
USER = "222222222"
CONFIG = f"""backend = "hermes"
allowed_user_ids = [{USER}]
[hermes]
chat_id = "{CHAT}"
[topics]
third = "60"
"""


def event(text="", thread="40", reply_to=None, user=USER, chat=CHAT, platform="telegram", media=(), types=()):
    return SimpleNamespace(
        text=text,
        user_id=None,  # the Telegram adapter fills only source.user_id
        message_id="990",
        reply_to_message_id=reply_to,
        media_urls=list(media),
        media_types=list(types),
        source=SimpleNamespace(
            platform=SimpleNamespace(value=platform),
            chat_id=chat,
            user_id=user,
            thread_id=thread,
        ),
    )


class Base(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.woken = []
        popen = mock.patch.object(plugin.subprocess, "Popen", side_effect=lambda args, **kw: self.woken.append((args, kw)))
        popen.start()
        self.addCleanup(popen.stop)
        bin_patch = mock.patch.object(plugin, "SIGILLUM_BIN", "/opt/sigillum")
        bin_patch.start()
        self.addCleanup(bin_patch.stop)
        root = Path(self.tmp.name)
        self.config = root / "config.toml"
        self.config.write_text(CONFIG)
        self.state = root / "state"
        env = {"SIGILLUM_CONFIG": str(self.config), "SIGILLUM_STATE_DIR": str(self.state)}
        old = {k: os.environ.get(k) for k in env}
        os.environ.update(env)
        self.addCleanup(lambda: [os.environ.pop(k, None) if v is None else os.environ.__setitem__(k, v) for k, v in old.items()])
        self.addCleanup(setattr, plugin, "TRANSCRIBE", None)
        plugin._warned_reaction_chat = False
        self.proof("a-old", "myapp", "40", ["10", "11"], "2026-10-26T09:15:00.123456789+01:00")
        self.proof("a-new", "myapp", "40", ["20"], "2026-10-26T10:15:00Z")
        self.proof("b", "other", "", ["30"], "2026-10-26T10:15:00Z")
        self.proof("c", "third", "", ["50"], "2026-10-26T10:15:00Z")
        # A newer proof of the same project in another chat (backend changed).
        self.proof("a-elsewhere", "myapp", "5", ["20"], "2026-10-26T11:15:00Z", chat="999")

    def proof(self, pid, project, thread, ids, sent, chat=CHAT):
        d = self.state / "proofs"
        d.mkdir(parents=True, exist_ok=True)
        rec = {"id": pid, "project": project, "chat_id": chat, "thread_id": thread, "message_ids": ids, "sent_at": sent}
        (d / f"{pid}.json").write_text(json.dumps(rec))

    def entries(self, pid):
        d = self.state / "inbox" / pid
        if not d.exists():
            return []
        return [json.loads(p.read_text()) for p in sorted(d.glob("*.json"))]

    def media_file(self, name, data=b"x"):
        path = Path(self.tmp.name) / name
        path.write_bytes(data)
        return str(path)


class PluginTest(Base):
    def test_non_telegram_is_ignored(self):
        self.assertIsNone(plugin.on_dispatch(event=event(reply_to="20", platform="discord")))

    def test_other_chat_is_ignored(self):
        self.assertIsNone(plugin.on_dispatch(event=event(reply_to="20", chat="999")))

    def test_reply_to_proof_message(self):
        result = plugin.on_dispatch(event=event(text="too dark", reply_to="11"))
        self.assertEqual(result, {"action": "skip", "reason": "sigillum"})
        [entry] = self.entries("a-old")
        self.assertEqual(entry["text"], "too dark")
        self.assertEqual(entry["from_user_id"], USER)
        self.assertEqual(entry["message_id"], "990")
        self.assertIsNone(entry["read_at"])
        self.assertTrue(entry["received_at"])
        self.assertEqual(list((self.state / "inbox" / "a-old").glob("*.tmp")), [])
        [(args, kw)] = self.woken
        self.assertEqual(args, ["/opt/sigillum", "wake", "a-old"])
        self.assertTrue(kw["start_new_session"])

    def test_no_wake_before_install(self):
        with mock.patch.object(plugin, "SIGILLUM_BIN", "@SIGILLUM_BIN@"):
            plugin.on_dispatch(event=event(text="too dark", reply_to="11"))
        self.assertEqual(len(self.entries("a-old")), 1)
        self.assertEqual(self.woken, [])

    def test_wake_start_failure_still_stores(self):
        with mock.patch.object(plugin.subprocess, "Popen", side_effect=OSError("no such file")):
            with self.assertLogs("sigillum-inbox", "ERROR"):
                plugin.on_dispatch(event=event(text="too dark", reply_to="11"))
        self.assertEqual(len(self.entries("a-old")), 1)

    def test_plain_message_in_proof_topic_goes_to_newest_proof(self):
        self.assertEqual(plugin.on_dispatch(event=event(text="ok")), {"action": "skip", "reason": "sigillum"})
        self.assertEqual([e["text"] for e in self.entries("a-new")], ["ok"])
        self.assertEqual(self.entries("a-old"), [])

    def test_topic_from_config(self):
        self.assertIsNotNone(plugin.on_dispatch(event=event(text="hi", thread="60")))
        self.assertEqual(len(self.entries("c")), 1)

    def test_unknown_thread_is_left_to_hermes(self):
        self.assertIsNone(plugin.on_dispatch(event=event(text="hello", thread="77")))
        self.assertFalse((self.state / "inbox").exists())

    def test_reply_learns_thread(self):
        plugin.on_dispatch(event=event(text="x", reply_to="30", thread="70"))
        self.assertEqual(json.loads((self.state / "threads.json").read_text()), {"70": "other"})
        self.assertIsNotNone(plugin.on_dispatch(event=event(text="y", thread="70")))
        self.assertEqual([e["text"] for e in self.entries("b")], ["x", "y"])

    def test_sender_not_allowed(self):
        result = plugin.on_dispatch(event=event(text="ok", reply_to="20", user="333"))
        self.assertEqual(result, {"action": "skip", "reason": "sigillum: sender not allowed"})
        self.assertFalse((self.state / "inbox").exists())

    def test_media_copied_under_generated_names(self):
        photo = self.media_file("Photo.JPG")
        odd = self.media_file("payload.exe")
        plugin.on_dispatch(event=event(text="circled", reply_to="20", media=[photo, odd], types=["image/jpeg", "application/octet-stream"]))
        [entry] = self.entries("a-new")
        inbox = self.state / "inbox" / "a-new"
        self.assertEqual(len(entry["media"]), 2)
        for path in entry["media"]:
            self.assertEqual(Path(path).parent, inbox)
            self.assertTrue(Path(path).is_file())
        self.assertTrue(entry["media"][0].endswith("-0.jpg"))
        self.assertTrue(entry["media"][1].endswith("-1.bin"))

    def voice(self, transcribe, name="voice.ogg", kind="audio/ogg"):
        plugin.TRANSCRIBE = transcribe
        audio = self.media_file(name)
        plugin.on_dispatch(event=event(reply_to="20", media=[audio], types=[kind]))
        plugin.drain()
        [entry] = self.entries("a-new")
        self.assertTrue(entry["media"][0].endswith("-0" + os.path.splitext(name)[1]))
        return entry["text"]

    def test_audio_mp3_keeps_its_extension(self):
        # Hermes caches Telegram audio as .mp3; its transcriber rejects .bin.
        self.assertEqual(self.voice(lambda _p, *_a: {"success": True, "transcript": "hi"}, "audio.mp3", "audio/mp3"), "[voice] hi")

    def test_transcription_does_not_block_the_hook(self):
        # pre_gateway_dispatch runs on Hermes's event loop; a slow STT call
        # must not hold it.
        release = threading.Event()

        def slow(_p, *_a):
            self.assertTrue(release.wait(5))
            return {"success": True, "transcript": "late"}

        plugin.TRANSCRIBE = slow
        audio = self.media_file("voice.ogg")
        result = plugin.on_dispatch(event=event(reply_to="20", media=[audio], types=["audio/ogg"]))
        self.assertEqual(result, {"action": "skip", "reason": "sigillum"})
        self.assertEqual(self.entries("a-new"), [])
        release.set()
        plugin.drain()
        self.assertEqual([e["text"] for e in self.entries("a-new")], ["[voice] late"])

    def test_disallowed_sender_does_not_teach_threads(self):
        plugin.on_dispatch(event=event(text="x", reply_to="30", thread="70", user="333"))
        self.assertFalse((self.state / "threads.json").exists())

    def test_voice_transcribed(self):
        seen = []

        def ok(path, *_a):
            seen.append(path)
            return {"success": True, "transcript": "move it left"}

        self.assertEqual(self.voice(ok), "[voice] move it left")
        self.assertEqual(Path(seen[0]).parent, self.state / "inbox" / "a-new")
        # Woken once the transcript is stored, not before.
        self.assertEqual([a for a, _ in self.woken], [["/opt/sigillum", "wake", "a-new"]])

    def test_voice_pending_marker_while_transcribing(self):
        inbox = self.state / "inbox" / "a-new"
        during = []

        def check(_path, *_a):
            during.append(sorted(p.name for p in inbox.glob("*.pending")))
            return {"success": True, "transcript": "ok then"}

        self.assertEqual(self.voice(check), "[voice] ok then")
        self.assertEqual(len(during[0]), 1, "no .pending marker while transcribing")
        self.assertEqual(list(inbox.glob("*.pending")), [], "marker left behind")

    def test_voice_marker_removed_when_store_fails(self):
        inbox = self.state / "inbox" / "a-new"

        def boom(_path, *_a):
            raise RuntimeError("no provider")

        with self.assertLogs("sigillum-inbox", "ERROR"):
            self.voice(boom)
        self.assertEqual(list(inbox.glob("*.pending")), [])

    def test_voice_uses_gateway_settings_and_local_fallback(self):
        calls = []

        def configured(path, model, source):
            calls.append(("configured", model, source))
            return {"success": False, "transcript": "", "error": "provider down"}

        def local(path):
            calls.append(("local",))
            return {"success": True, "transcript": "sposta a sinistra"}

        plugin.FALLBACK = local
        self.addCleanup(setattr, plugin, "FALLBACK", None)
        self.assertEqual(self.voice(configured), "[voice] sposta a sinistra")
        self.assertEqual(calls, [("configured", None, "gateway"), ("local",)])

    def test_voice_failure_result(self):
        self.assertEqual(self.voice(lambda _p, *_a: {"success": False, "transcript": ""}), "[voice note, not transcribed]")

    def test_voice_transcriber_raises(self):
        def boom(_p, *_a):
            raise RuntimeError("no provider")

        with self.assertLogs("sigillum-inbox", "ERROR"):
            self.assertEqual(self.voice(boom), "[voice note, not transcribed]")

    def test_error_before_match_returns_none(self):
        self.config.write_text("not = [valid")
        with self.assertLogs("sigillum-inbox", "ERROR"):
            self.assertIsNone(plugin.on_dispatch(event=event(text="ok", reply_to="20")))
        with self.assertLogs("sigillum-inbox", "ERROR"):
            self.assertIsNone(plugin.on_dispatch(event=None))

    def test_error_after_match_still_skips(self):
        inbox = self.state / "inbox" / "a-new"
        inbox.mkdir(parents=True)
        inbox.chmod(stat.S_IRUSR | stat.S_IXUSR)
        self.addCleanup(inbox.chmod, stat.S_IRWXU)
        with self.assertLogs("sigillum-inbox", "ERROR"):
            result = plugin.on_dispatch(event=event(text="ok", reply_to="20"))
        self.assertEqual(result, {"action": "skip", "reason": "sigillum"})

    def test_register(self):
        hooks = {}
        plugin.register(SimpleNamespace(register_hook=lambda name, fn: hooks.__setitem__(name, fn)))
        self.assertIs(hooks["pre_gateway_dispatch"], plugin.on_dispatch)
        self.assertIs(hooks["gateway_platform_event"], plugin.on_platform_event)


class ReactionTest(Base):
    def react(self, chat=USER, message="20", emojis=("👍",), platform="telegram", event_type="reaction"):
        payload = {"emojis": list(emojis), "custom_emoji_ids": [], "chat_id": chat, "message_id": message}
        plugin.on_platform_event(platform=platform, event_type=event_type, payload=payload)

    def private_chat(self, chat):
        self.config.write_text(CONFIG.replace(f'chat_id = "{CHAT}"', f'chat_id = "{chat}"'))
        for p in (self.state / "proofs").glob("*.json"):
            rec = json.loads(p.read_text())
            if rec["chat_id"] == CHAT:
                rec["chat_id"] = chat
                p.write_text(json.dumps(rec))

    def test_reaction_on_proof_in_private_chat(self):
        self.private_chat(USER)
        self.react(emojis=("✅", "👍"))
        [entry] = self.entries("a-new")
        self.assertEqual(entry["reaction"], "✅")
        self.assertEqual(entry["from_user_id"], USER)
        self.assertEqual(entry["message_id"], "20")
        self.assertEqual(entry["media"], [])
        self.assertEqual([a for a, _ in self.woken], [["/opt/sigillum", "wake", "a-new"]])

    def test_private_chat_not_allowed(self):
        self.private_chat("333333333")
        with self.assertLogs("sigillum-inbox", "WARNING"):
            self.react(chat="333333333")
        self.assertFalse((self.state / "inbox").exists())

    def test_group_chat_ignored(self):
        self.private_chat("-100111111111")
        with self.assertLogs("sigillum-inbox", "WARNING"):
            self.react(chat="-100111111111")
        self.assertFalse((self.state / "inbox").exists())

    def test_ignored_reactions(self):
        self.private_chat(USER)
        self.react(message="999")
        self.react(emojis=())
        self.react(chat="444")
        self.react(event_type="edit")
        self.react(platform="discord")
        self.assertFalse((self.state / "inbox").exists())


if __name__ == "__main__":
    unittest.main()
