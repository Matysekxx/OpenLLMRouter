#!/usr/bin/env python3
"""Offline tests for operational tools. Inference is never contacted."""
import contextlib
import http.server
import io
import json
import os
import pathlib
import tempfile
import threading
import unittest
from unittest.mock import patch

import backup
import benchmark


class BenchmarkTests(unittest.TestCase):
    def invoke(self, args):
        stdout, stderr = io.StringIO(), io.StringIO()
        with contextlib.redirect_stdout(stdout), contextlib.redirect_stderr(stderr):
            code = benchmark.run(args)
        return code, json.loads(stdout.getvalue()), stderr.getvalue()

    def test_dry_run_never_opens_network_or_reads_token(self):
        with patch.object(benchmark, "opener", side_effect=AssertionError("network attempted")):
            code, report, _ = self.invoke(["--model", "canonical", "--requests", "3"])
        self.assertEqual(code, 0)
        self.assertEqual(report["mode"], "dry-run")
        self.assertEqual(report["request_budget"], 3)
        self.assertEqual(report["attempts"], [])

    def test_explicit_bounds_and_safe_urls(self):
        for args in (["--model", "m"], ["--model", "m", "--requests", "0"],
                     ["--model", "m", "--requests", "21"],
                     ["--model", "m", "--requests", "1", "--base-url", "http://example.test/v1"],
                     ["--model", "m", "--requests", "1", "--base-url", "https://user:token@example.test/v1"],
                     ["--model", "m", "--requests", "1", "--base-url", "https://example.test/v1?token=secret"],
                     ["--model", "m", "--requests", "1", "--base-url", "https://example.test/v1/chat/completions"]):
            with self.subTest(args=args), contextlib.redirect_stderr(io.StringIO()):
                with self.assertRaises(SystemExit) as exc:
                    benchmark.run(args)
                self.assertEqual(exc.exception.code, 2)
        self.assertEqual(benchmark.endpoint("https://example.test/prefix/v1/"),
                         "https://example.test/prefix/v1/chat/completions")

    def mock_server(self, replies):
        seen = []

        class Handler(http.server.BaseHTTPRequestHandler):
            def log_message(self, *_):
                pass

            def do_POST(self):
                raw = self.rfile.read(int(self.headers["Content-Length"]))
                seen.append((self.path, self.headers["Authorization"], json.loads(raw)))
                response = replies[min(len(seen) - 1, len(replies) - 1)]
                status, headers, body = response
                self.send_response(status)
                for k, v in headers.items():
                    self.send_header(k, v)
                self.end_headers()
                self.wfile.write(body)

        server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Handler)
        thread = threading.Thread(target=server.serve_forever, daemon=True)
        thread.start()
        self.addCleanup(server.server_close)
        self.addCleanup(thread.join, 3)
        self.addCleanup(server.shutdown)
        return f"http://127.0.0.1:{server.server_port}/v1", seen

    def execute(self, replies, budget=3):
        base, seen = self.mock_server(replies)
        token = "test-router-token-1234567"
        with patch.dict(os.environ, {"OLR_TOKEN": token}):
            code, report, stderr = self.invoke(["--base-url", base, "--model", "m",
                "--requests", str(budget), "--interval", "0", "--execute"])
        self.assertNotIn(token, json.dumps(report) + stderr)
        for path, auth, body in seen:
            self.assertEqual(path, "/v1/chat/completions")
            self.assertEqual(auth, "Bearer " + token)
            self.assertEqual(body["model"], "m")
            self.assertEqual(body["messages"], [{"role": "user", "content": "Reply with OK."}])
            self.assertEqual(body["max_tokens"], 16)
            self.assertFalse(body["stream"])
        return code, report, seen

    @staticmethod
    def success():
        return (200, {"X-OLR-Provider": "mock"}, b'{"choices":[{"message":{"content":"OK"}}],"usage":{"completion_tokens":2}}')

    def test_successful_sequential_budget(self):
        code, report, seen = self.execute([self.success()], budget=3)
        self.assertEqual(code, 0)
        self.assertEqual(len(seen), 3)
        self.assertEqual(report["successful_requests"], 3)
        self.assertIsNotNone(report["observed_latency_p95_ms"])
        self.assertTrue(all(a["provider"] == "mock" for a in report["attempts"]))
        self.assertNotIn("Reply with", json.dumps(report))

    def test_stop_on_quota_and_upstream_errors_no_body_leak(self):
        for status in (429, 500, 503):
            with self.subTest(status=status):
                code, report, seen = self.execute([self.success(), (status, {}, b"UPSTREAM_SECRET")], budget=4)
                self.assertEqual(code, 1)
                self.assertEqual(len(seen), 2)
                self.assertEqual(report["attempts"][-1]["status"], status)
                self.assertTrue(report["stopped_on_error"])
                self.assertNotIn("UPSTREAM_SECRET", json.dumps(report))

    def test_redirect_is_never_followed(self):
        code, report, seen = self.execute([(307, {"Location": "/unexpected"}, b"secret")], budget=3)
        self.assertEqual(code, 1)
        self.assertEqual(len(seen), 1)
        self.assertEqual(report["attempts"][0]["status"], 307)

    def test_invalid_json_stops_budget(self):
        code, report, seen = self.execute([(200, {}, b'{"choices":[]}')], budget=4)
        self.assertEqual(code, 1)
        self.assertEqual(len(seen), 1)
        self.assertEqual(report["attempts"][0]["error"], "invalid_completion_json")


class BackupTests(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = pathlib.Path(temp.name)
        self.data = self.root / "state"
        self.data.mkdir()
        self.bundle = self.root / "backup"
        self.restored = self.root / "staged"
        self.catalog = {"version": 1, "provider_fingerprints": {"provider": "a" * 64},
                        "snapshot": {"offerings": [{"provider_id": "p", "model_id": "m"}],
                                     "providers": []}}
        self.routing = {"version": 1, "history": [], "health": {}, "usage": {}, "reservations": 3}
        (self.data / "catalog.json").write_text(json.dumps(self.catalog))
        (self.data / "routing-state.json").write_text(json.dumps(self.routing))
        (self.data / "preferences.json").write_text(json.dumps({"m": {"provider_id": "p", "model_id": "m"}}))
        (self.data / "config.json").write_text('{"api_key":"PRIVATE_SECRET"}')
        (self.data / ".env").write_text("API_KEY=PRIVATE_SECRET")

    def test_copy_only_known_state_private_modes_and_restore(self):
        manifest = backup.backup(self.data, self.bundle)
        self.assertEqual(set(p.name for p in self.bundle.iterdir()), {"catalog.json", "routing-state.json", "preferences.json", "manifest.json"})
        self.assertEqual(len(manifest["files"]), 3)
        self.assertEqual(self.bundle.stat().st_mode & 0o777, 0o700)
        for file in self.bundle.iterdir():
            self.assertEqual(file.stat().st_mode & 0o777, 0o600)
            self.assertNotIn(b"PRIVATE_SECRET", file.read_bytes())
        backup.stage_restore(self.bundle, self.restored)
        self.assertEqual(set(p.name for p in self.restored.iterdir()), set(backup.STATE_LIMITS))
        for filename in backup.STATE_LIMITS:
            self.assertEqual((self.restored / filename).read_bytes(), (self.data / filename).read_bytes())

    def test_no_overwrites_and_no_automatic_activation(self):
        backup.backup(self.data, self.bundle)
        with self.assertRaises(backup.BackupError):
            backup.backup(self.data, self.bundle)
        existing = (self.data / "routing-state.json").read_bytes()
        with self.assertRaises(backup.BackupError):
            backup.stage_restore(self.bundle, self.data)
        self.assertEqual((self.data / "routing-state.json").read_bytes(), existing)

    def test_tampering_refused(self):
        backup.backup(self.data, self.bundle)
        (self.bundle / "routing-state.json").write_text("{}")
        with self.assertRaises(backup.BackupError):
            backup.stage_restore(self.bundle, self.restored)
        self.assertFalse(self.restored.exists())

    def test_symlinks_refused(self):
        (self.data / "catalog.json").unlink()
        (self.data / "catalog.json").symlink_to(self.data / "config.json")
        with self.assertRaises(backup.BackupError):
            backup.backup(self.data, self.bundle)
        self.assertFalse(self.bundle.exists())

    def test_secret_fields_and_wrong_schema_refused(self):
        self.catalog["snapshot"]["offerings"][0]["api_key"] = "PRIVATE_SECRET"
        (self.data / "catalog.json").write_text(json.dumps(self.catalog))
        with self.assertRaises(backup.BackupError) as exc:
            backup.backup(self.data, self.bundle)
        self.assertNotIn("PRIVATE_SECRET", str(exc.exception))
        self.assertFalse(self.bundle.exists())

    def test_untrusted_manifest_filename_refused(self):
        manifest = backup.backup(self.data, self.bundle)
        manifest["files"][0]["name"] = "../config.json"
        (self.bundle / backup.MANIFEST).write_text(json.dumps(manifest))
        with self.assertRaises(backup.BackupError):
            backup.verified_bundle(self.bundle)

    def test_untrusted_manifest_timestamp_not_printed(self):
        manifest = backup.backup(self.data, self.bundle)
        manifest["created_utc"] = "PRIVATE_SECRET"
        (self.bundle / backup.MANIFEST).write_text(json.dumps(manifest))
        stdout, stderr = io.StringIO(), io.StringIO()
        with contextlib.redirect_stdout(stdout), contextlib.redirect_stderr(stderr):
            code = backup.run(["verify", "--backup-dir", str(self.bundle)])
        self.assertEqual(code, 1)
        self.assertNotIn("PRIVATE_SECRET", stdout.getvalue() + stderr.getvalue())

    def test_missing_state_reported(self):
        (self.data / "routing-state.json").unlink()
        manifest = backup.backup(self.data, self.bundle)
        self.assertEqual(manifest["missing"], ["routing-state.json"])
        verified, payloads = backup.verified_bundle(self.bundle)
        self.assertEqual(verified, manifest)
        self.assertEqual(set(payloads), {"catalog.json", "preferences.json"})

    def test_cli_requires_explicit_stop_confirmation(self):
        with contextlib.redirect_stderr(io.StringIO()):
            with self.assertRaises(SystemExit):
                backup.run(["backup", "--data-dir", str(self.data), "--output", str(self.bundle)])
        self.assertFalse(self.bundle.exists())


if __name__ == "__main__":
    unittest.main()
