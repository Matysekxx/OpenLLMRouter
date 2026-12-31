#!/usr/bin/env python3
"""Measure a small, explicit budget of synthetic requests through OLR only."""
from __future__ import annotations

import argparse
import ipaddress
import http.client
import json
import math
import os
import re
import sys
import time
import urllib.error
import urllib.parse
import urllib.request
from typing import Any

MAX_REQUESTS = 20
MAX_RESPONSE_BYTES = 1 << 20
TOKEN_ENV_RE = re.compile(r"[A-Za-z_][A-Za-z0-9_]*\Z")
PROVIDER_RE = re.compile(r"[A-Za-z0-9][A-Za-z0-9_.-]{0,63}\Z")


def bounded_int(low: int, high: int):
    def parse(value: str) -> int:
        try:
            n = int(value)
        except ValueError as exc:
            raise argparse.ArgumentTypeError("expected an integer") from exc
        if not low <= n <= high:
            raise argparse.ArgumentTypeError(f"expected a value from {low} to {high}")
        return n
    return parse


def bounded_delay(value: str) -> float:
    try:
        n = float(value)
    except ValueError as exc:
        raise argparse.ArgumentTypeError("expected seconds") from exc
    if not math.isfinite(n) or not 0 <= n <= 60:
        raise argparse.ArgumentTypeError("interval must be between 0 and 60 seconds")
    return n


def loopback(host: str) -> bool:
    if host.lower() == "localhost":
        return True
    try:
        return ipaddress.ip_address(host).is_loopback
    except ValueError:
        return False


def endpoint(base: str) -> str:
    """Only router HTTP(S) base URLs, with no credentials, query, or redirect."""
    try:
        url = urllib.parse.urlsplit(base)
        host = url.hostname
        port = url.port
    except ValueError as exc:
        raise ValueError("invalid router URL") from exc
    if (url.scheme not in ("http", "https") or not host or url.username is not None
            or url.password is not None or url.query or url.fragment or "?" in base
            or "#" in base or (port is not None and not 1 <= port <= 65535)
            or any(c.isspace() or ord(c) < 32 for c in base)
            or url.scheme == "http" and not loopback(host)):
        raise ValueError("use an HTTPS router URL or HTTP on localhost, without embedded credentials/query/fragment")
    path = url.path.rstrip("/")
    if not path:
        path = "/v1"
    if (not path.endswith("/v1") or "%" in path or "\\" in path or "//" in path
            or any(p in (".", "..") for p in path.split("/"))):
        raise ValueError("router base URL must end in /v1 (or have an empty path)")
    return urllib.parse.urlunsplit((url.scheme, url.netloc, path + "/chat/completions", "", ""))


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        # Even a trusted router endpoint cannot redirect a bearer token.
        return None


def opener() -> urllib.request.OpenerDirector:
    # Ignore ambient proxy settings. Remote HTTPS and local HTTP are allowed;
    # neither token nor requests may be silently forwarded through a proxy.
    return urllib.request.build_opener(urllib.request.ProxyHandler({}), NoRedirect())


def one_request(client: urllib.request.OpenerDirector, url: str, model: str,
                token: str, max_tokens: int, timeout: int) -> dict[str, Any]:
    payload = {"model": model, "messages": [{"role": "user", "content": "Reply with OK."}],
               "stream": False, "max_tokens": max_tokens}
    req = urllib.request.Request(url, data=json.dumps(payload, separators=(",", ":")).encode(),
                                 headers={"Authorization": "Bearer " + token, "X-OLR-Max-Attempts": "1",
                                          "Content-Type": "application/json",
                                          "Accept": "application/json"},
                                 method="POST")
    start = time.perf_counter()
    result: dict[str, Any] = {"success": False}
    try:
        with client.open(req, timeout=timeout) as response:
            result["status"] = response.status
            provider = response.headers.get("X-OLR-Provider", "")
            if PROVIDER_RE.fullmatch(provider) and provider != token:
                result["provider"] = provider
            body = response.read(MAX_RESPONSE_BYTES + 1)
            if len(body) > MAX_RESPONSE_BYTES:
                result["error"] = "response_too_large"
            elif response.status != 200:
                result["error"] = "unexpected_http_status"
            else:
                try:
                    value = json.loads(body)
                    if (not isinstance(value, dict) or value.get("error") is not None
                            or not isinstance(value.get("choices"), list) or not value["choices"]):
                        raise ValueError("invalid completion")
                    result["success"] = True
                    usage = value.get("usage")
                    if isinstance(usage, dict):
                        tokens = usage.get("completion_tokens")
                        if type(tokens) is int and 0 <= tokens <= 1 << 30:
                            result["output_tokens"] = tokens
                except (ValueError, UnicodeError, RecursionError):
                    result["error"] = "invalid_completion_json"
    except urllib.error.HTTPError as error:
        # Never read/print upstream error text, headers, or redirected URLs.
        result.update(status=error.code, error="http_error")
        error.close()
    except (OSError, ValueError, http.client.HTTPException):
        # Exception messages may contain URL/credential information.
        result["error"] = "transport_error"
    result["latency_ms"] = round((time.perf_counter() - start) * 1000, 3)
    return result


def percentile(values: list[float], p: float) -> float | None:
    if not values:
        return None
    values = sorted(values)
    return values[max(0, math.ceil(len(values) * p) - 1)]


def parser() -> argparse.ArgumentParser:
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--base-url", default="http://127.0.0.1:8080/v1", help="router's own OpenAI-compatible base URL")
    p.add_argument("--model", required=True, help="exact canonical model ID from router")
    p.add_argument("--requests", type=bounded_int(1, MAX_REQUESTS), required=True,
                   help=f"explicit client-request budget (1-{MAX_REQUESTS})")
    p.add_argument("--max-output-tokens", type=bounded_int(1, 32), default=16,
                   help="small max_tokens limit for each synthetic request")
    p.add_argument("--timeout", type=bounded_int(1, 300), default=30, help="HTTP timeout seconds")
    p.add_argument("--interval", type=bounded_delay, default=1.0, help="seconds between sequential calls")
    p.add_argument("--token-env", default="OLR_TOKEN", help="environment variable containing router token")
    p.add_argument("--execute", action="store_true", help="actually issue the explicitly budgeted requests")
    return p


def run(argv: list[str] | None = None) -> int:
    p = parser()
    args = p.parse_args(argv)
    try:
        url = endpoint(args.base_url)
    except ValueError:
        p.error("invalid router base URL: require HTTPS or local HTTP, without credentials/query/fragment")
    if (not args.model.strip() or len(args.model) > 512
            or any(ord(c) < 32 or ord(c) == 127 for c in args.model)):
        p.error("model must be a nonempty canonical ID (maximum 512 characters)")
    if not TOKEN_ENV_RE.fullmatch(args.token_env):
        p.error("invalid token environment variable name")

    report: dict[str, Any] = {
        "mode": "execute" if args.execute else "dry-run",
        "model": args.model,
        "request_budget": args.requests,
        "max_output_tokens_each": args.max_output_tokens,
        "note": "Budget counts router requests, not per-provider attempts; router fallback may use multiple reservations.",
        "attempts": [],
    }
    if not args.execute:
        # No discovery, health check, token read, or request occurs on dry run.
        print(json.dumps(report, indent=2))
        return 0
    token = os.environ.get(args.token_env, "")
    if (len(token) < 16 or len(token) > 4096 or
            any(ord(c) <= 32 or ord(c) >= 127 for c in token)):
        p.error("set the token environment variable to a valid router bearer token")

    client = opener()
    try:
        for i in range(args.requests):
            if i:
                time.sleep(args.interval)
            result = one_request(client, url, args.model, token,
                                 args.max_output_tokens, args.timeout)
            result["attempt"] = i + 1
            report["attempts"].append(result)
            if not result["success"]:
                # Always stop on all errors, including 429/5xx. No retries.
                report["stopped_on_error"] = True
                break
    except KeyboardInterrupt:
        report["interrupted"] = True
    times = [r["latency_ms"] for r in report["attempts"] if r["success"]]
    report["successful_requests"] = len(times)
    report["observed_latency_p50_ms"] = percentile(times, .5)
    report["observed_latency_p95_ms"] = percentile(times, .95)
    print(json.dumps(report, indent=2))
    return 0 if len(times) == args.requests else 1


if __name__ == "__main__":
    sys.exit(run())
