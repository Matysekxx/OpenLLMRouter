#!/usr/bin/env python3
"""Start a disposable local router and smoke test it; default is offline.
--live-kilo explicitly opts into one anonymous synthetic free request. The
provider may log that synthetic prompt. No user keys or state are used.
"""
import argparse
import datetime
import http.server
import json
import os
import pathlib
import secrets
import socket
import subprocess
import tempfile
import threading
import time
import urllib.error
import urllib.request


class Mock(http.server.BaseHTTPRequestHandler):
    def log_message(self, *_):
        pass

    def do_POST(self):
        if self.path != "/v1/chat/completions":
            self.send_error(404)
            return
        data = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        assert data["model"] == "fixture-model"
        payload = json.dumps({"object": "chat.completion", "choices": [
            {"message": {"role": "assistant", "content": "OK"}, "finish_reason": "stop"}],
            "usage": {"prompt_tokens": 1, "completion_tokens": 1}}).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(payload)))
        self.end_headers()
        self.wfile.write(payload)


def free_port():
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        return sock.getsockname()[1]


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", default="dist/olr-linux-amd64")
    parser.add_argument("--live-kilo", action="store_true",
                        help="one anonymous synthetic inference call; provider may log it")
    args = parser.parse_args()
    binary = pathlib.Path(args.binary).resolve()
    if not binary.is_file():
        parser.error("binary not found; build the Go service first")

    mock = None
    if args.live_kilo:
        providers = [{"id": "kilo", "base_url": "https://ai-gateway.kilo.ai/api/v1",
                      "enabled": True, "discovery": "kilo"}]
    else:
        mock = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Mock)
        threading.Thread(target=mock.serve_forever, daemon=True).start()
        expires = (datetime.datetime.now(datetime.timezone.utc) + datetime.timedelta(hours=1)).isoformat()
        providers = [{"id": "mock", "base_url": f"http://127.0.0.1:{mock.server_port}/v1",
                      "enabled": True, "discovery": "manual", "allow_http": True,
                      "rules": [{"id": "fixture-model", "canonical": "fixture-smoke",
                                 "evidence": "offline local synthetic fixture",
                                 "tier": "verified_free", "free_until": expires,
                                 "capabilities": {"context": 8192}}]}]
    try:
        with tempfile.TemporaryDirectory(prefix="olr-smoke-") as temp:
            path = pathlib.Path(temp)
            port = free_port()
            config = {"listen": f"127.0.0.1:{port}", "data_dir": str(path / "state"),
                      "request_timeout_seconds": 30, "providers": providers,
                      "max_concurrent": 4, "max_attempts": 2}
            config_path = path / "config.json"
            config_path.write_text(json.dumps(config), encoding="utf-8")
            token = secrets.token_urlsafe(32)
            env = dict(os.environ, OLR_TOKEN=token)
            with open(path / "server.log", "w", encoding="utf-8") as log:
                proc = subprocess.Popen([str(binary), "-config", str(config_path)],
                                        env=env, stdout=log, stderr=log)
                try:
                    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
                    def call(route, payload=None, auth=True, timeout=40):
                        h = {"Authorization": "Bearer " + token} if auth else {}
                        data = None
                        if payload is not None:
                            h.update({"Content-Type": "application/json", "X-OLR-Max-Attempts": "1"})
                            data = json.dumps(payload).encode()
                        req = urllib.request.Request(f"http://127.0.0.1:{port}" + route, headers=h, data=data)
                        try:
                            with opener.open(req, timeout=timeout) as response:
                                return response.status, response.read()
                        except urllib.error.HTTPError as error:
                            return error.code, error.read()
                    for _ in range(120):
                        if proc.poll() is not None:
                            raise RuntimeError("router stopped during launch")
                        try:
                            if call("/healthz", auth=False, timeout=1)[0] == 200:
                                break
                        except OSError:
                            pass
                        time.sleep(.25)
                    assert call("/healthz", auth=False)[0] == 200
                    assert call("/v1/models", auth=False)[0] == 401
                    assert call("/dashboard/", auth=False)[0] == 200
                    ready = False
                    for _ in range(100):
                        if call("/readyz", auth=False)[0] == 200:
                            ready = True
                            break
                        time.sleep(.5)
                    assert ready, "router never became ready"
                    _, raw = call("/admin/state")
                    state = json.loads(raw)
                    available = {m["id"] for m in state["available_models"]}
                    eligible = [o for o in state["snapshot"]["offerings"]
                                if o["canonical_id"] in available
                                and o["tier"] == "verified_free"
                                and o["capabilities"].get("context", 0) >= 1024]
                    assert eligible, "no verified-free offering with sufficient known context"
                    offer = eligible[0]
                    if args.live_kilo:
                        assert offer["provider_id"] == "kilo"
                    t0 = time.monotonic()
                    status, raw = call("/v1/chat/completions", {
                        "model": offer["canonical_id"], "messages": [
                            {"role": "user", "content": "Reply only with OK."}],
                        "max_tokens": 8, "stream": False})
                    print("health/dashboard/auth/readiness: PASS")
                    print("offering:", offer["model_id"])
                    print("inference status:", status, "seconds:", round(time.monotonic() - t0, 3))
                    if status != 200:
                        code = json.loads(raw).get("error", {}).get("code", "unknown")
                        raise RuntimeError("inference failed: " + str(code))
                    assert json.loads(raw).get("choices"), "invalid chat completion"
                    proc_status = pathlib.Path(f"/proc/{proc.pid}/status")
                    if proc_status.is_file():
                        print(*(line for line in proc_status.read_text().splitlines()
                                if line.startswith(("VmRSS:", "Threads:"))), sep="\n")
                    print("smoke: PASS")
                finally:
                    proc.terminate()
                    proc.wait(timeout=15)
    finally:
        if mock is not None:
            mock.shutdown()


if __name__ == "__main__":
    main()
