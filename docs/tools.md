# Optional operational tools (Linux / Python 3)

The runtime itself is Go-only. These scripts require Python 3.10+ and its
standard library; they are optional host tools and do not install dependencies.
No script automatically contacts a provider directly or restarts your existing service. The smoke helper launches only a disposable router; its optional live Kilo probe is explicit.

## Small quota-budgeted inference benchmark

First copy the exact canonical model ID from your authenticated
`GET /v1/models` response or the local dashboard. Use an OLR address, not a
provider's API address. The following is a dry run and sends **zero requests**:

```sh
python3 scripts/benchmark.py \
  --base-url http://127.0.0.1:8080/v1 \
  --model 'your-canonical-model-id' --requests 5
```

Only once you have chosen an approved free quota budget, ensure the router
access token is already present in `OLR_TOKEN` (or use `--token-env` to name
another environment variable), and run:

```sh
python3 scripts/benchmark.py \
  --base-url http://127.0.0.1:8080/v1 \
  --model 'your-canonical-model-id' --requests 5 --execute
```

* `--requests` is required and limited to 1–20 client requests. This is a
  **client-request budget**. This implementation sends `X-OLR-Max-Attempts: 1` to the compatible Go router, preventing multi-provider fallback for each benchmark request; configure provider/group local quota separately. The tool itself makes no retry and stops on **any** error (including 429 and 5xx). Do not point it at unrelated routers which may ignore this header.
* Requests are sequential with a one-second pause by default; adjust
  `--interval` from 0 to 60 seconds. Each request uses the fixed synthetic
  prompt "Reply with OK.", with `max_tokens` limited to 1–32 (default 16).
  An upstream that does not support this parameter may reject the benchmark;
  the script will stop rather than repeatedly try it.
* Never pass a token on the command line. The tool reads only the named
  environment variable, requires HTTPS for non-loopback hosts, disables
  redirects and ambient proxies, and never prints bearer tokens, prompts,
  response bodies or raw upstream error messages.
* Results are JSON with observed full router round-trip latency p50/p95
  (nearest-rank), success count and per-attempt status/latency. Where the
  router exposes the actual endpoint identifier and output-token usage,
  those are included. Results include router overhead and may include
  internally attempted endpoints, not controlled model-only throughput.
  No real inference has been run by the automated tests.

For remote use, prefer an SSH tunnel to a localhost-bound OLR service or
HTTPS reverse proxy. The scripts do not configure TLS or reverse proxies.

## Back up state

Only `catalog.json`, `routing-state.json` and `preferences.json` from the configured DataDir
are copied. No config, dotenv files, API keys, or other directory entries
are read/copied. Catalog state may include operator-provided evidence text,
model IDs, provider IDs and local usage observations: keep backups private
and do not place secrets in evidence fields.

For a **coherent snapshot**, stop the router first (use your actual service
manager or `docker compose stop olr`). The flag below is an operator
confirmation; the script cannot independently detect whether a process is
running. Choose a new output directory whose parent exists:

```sh
python3 scripts/backup.py backup \
  --data-dir ./data \
  --output ./backup-2026-12-31 \
  --router-stopped
```

After successful backup, resume the original service if appropriate.
Output directory permissions are 0700, state/manifest files 0600. The tool
validates supported version-1 JSON structure, rejects symlinks and obvious
credential/config fields, and writes a manifest with SHA-256 checksums plus
the list of missing files. An initially empty service may lack one state
file; this is reported, not silently fabricated. Keep a separate copy of
your config and credentials by your normal secure credential/config backup
procedure; these tools deliberately exclude both.

To verify a backup without restoring anything:

```sh
python3 scripts/backup.py verify --backup-dir ./backup-2026-12-31
```

### Stage recovery without touching active state

```sh
python3 scripts/backup.py stage-restore \
  --backup-dir ./backup-2026-12-31 \
  --output ./data-restored
```

This checks checksums and copies exactly validated state bytes to a **new
directory only**. It refuses to overwrite an existing path. It does **not**
activate the restore or amend your configuration.

Before any activation:

1. Stop the actual router instance and retain the current state intact as a
   rollback backup. Don't run two instances against one DataDir.
2. An older routing-state backup can undercount actual quota use if requests
   happened after the backup, or restore an obsolete provider cooldown. Do not
   resume free inference using stale quota counts until you have reconciled
   the current limits with authoritative provider information or waited for
   the relevant provider quota resets/cooldowns and router's local UTC daily
   reset. Prefer the newest trusted routing-state when available.
3. Ensure the staged directory and state files are owner-readable/writable
   by the router service account. Review and restore the corresponding
   provider configuration separately. Preserve the current state's original
   owner and permissions. Update DataDir (or rename/move current state aside
   then move the verified staged directory into its place) **manually**.
4. Start on a local/private endpoint only; synchronize and review the free
   catalog before enabling client traffic. Cached verification is still
   subject to the router's freshness and config-fingerprint checks.

For Docker Compose, state is in its named volume. Stop the container first;
use your normal authorized volume backup process to expose its state files
to this host-side script. The runtime image intentionally does not contain
Python. Verify the volume's ownership and permissions before manually
installing staged state; the default service runs as UID/GID 65532.

The scripts never overwrite active files, modify a service or send live
inference during a backup. The checksum is an integrity check, not a digital
signature: only restore a backup from a trusted source.

## Offline tests

```sh
PYTHONDONTWRITEBYTECODE=1 python3 -m unittest discover -s scripts -p 'test_*.py' -v
```

The benchmark tests use a local mock HTTP server to verify the explicit budget,
auth header, redirect rejection, response redaction, and stop-on-error behavior.
Backup tests use temporary directories, schema validation and checksum
tampering, and verify that config and credentials are not copied.

## Native executable smoke test

After an AMD64 build, `python3 scripts/smoke_gateway.py` starts the binary
in an isolated temporary directory on loopback. Default uses a local mock,
checks health, readiness, dashboard, auth and an actual HTTP completion
through the gateway, then stops the process. It saves no live secrets or
state. Optional `--live-kilo` explicitly allows exactly one documented
anonymous verified-free Kilo inference with a synthetic prompt and
`max_tokens: 8`; no BYOK/account credentials, no fallback. Kilo may log it.
Do not enable it in ordinary CI. The script does not use or transmit any
user prompt or project file.
