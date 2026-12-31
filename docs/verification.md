# Verification report — Go candidate

Date: 2026-12-31, Europe/Prague. Local Linux Debian 13 (trixie), x86-64.
The actual modified Open LLM Router repository and its remote were not
present in the selected workspace or authorized GitHub results. Work is in
a new local repository; the old uploaded FreeLLMAPI ZIP was audited.
No private credentials, user prompt or live legacy database was imported.

## Build and tests

The runtime originally did not contain a Go toolchain; the documented
official Go 1.24.12 AMD64 archive was downloaded and SHA-256 verified against
Go's release metadata. SHA-256 of the toolchain archive:
`bddf8e653c82429aea7aec2520774e79925d4bb929fe20e67ecc00dd5af44c50`.
The release is a single static Linux amd64 executable (no Go/Node/SQLite
installation required on the target).

Integrated verification of backend/UI code at commit
`ff94c4b2d18f4261a4a2964d1b15d79229ff5d95` (subsequent commits changed
backup tooling and documentation only):

| Check | Result |
|---|---|
| `go version` | go1.24.12 linux/amd64 |
| `test -z "$(gofmt -l cmd internal)"` | PASS |
| `go vet ./...` | PASS |
| `go test -cover -count=1 ./...` | PASS |
| `go test -race -count=1 ./...` | PASS |
| `PYTHONDONTWRITEBYTECODE=1 python3 -m unittest discover -s scripts -p 'test_*.py'` | 15 tests PASS; rerun after preferences backup change: 15 PASS |
| `sha256sum -c third_party/alpine.sha256`, `node --check internal/web/assets/app.js` | PASS |
| `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o dist/olr-linux-amd64 ./cmd/olr` | PASS |
| Executable `file` | ELF 64-bit x86-64, static, stripped |
| Executable size | 9,105,592 bytes (8.68 MiB) |
| Example configs `-check-config` | native and Docker examples PASS |
| `python3 scripts/smoke_gateway.py --binary dist/olr-linux-amd64` | PASS; actual process and HTTP routes, mock inference HTTP 200; 10,120 kB RSS, 9 threads observed |
| Browser | Actual Chromium/Playwright smoke against mock admin/API fixture PASS (auth, nav, catalog, preference, playground, CSS/narrow viewport, memory-only token, no JS/CSP console errors) |
| Docker build/container | NOT RUN: no Docker daemon/executable in this environment; Dockerfile/Compose/CI prepared |
| Real target server | NOT RUN: no access to user's Debian machine; memory numbers are local observations, not target hardware benchmarks |
| Codex CLI | Installed codex-cli 0.172.0-alpha.2; attempted isolated read-only execution with local mock only, blocked during session creation: bwrap NETLINK_ROUTE socket operation not permitted. No CLI request reached mock. Did not weaken sandbox. |
| OpenCode | Config documented; real client not run |
| Git remote | None; no push or public release |

Go statement coverage reported in final code test:
catalog 73.6%, core 62.9%, routing 86.9%, server 67.9%, web 88.1%.
`cmd/olr` has no package unit tests; its functionality was exercised by
the executable smoke. Coverage is a measure of exercised code, not proof
of absence of bugs.

The tests cover malformed/paid/expired and stale catalog rows, partial
sync/pagination, denial of provider-specific billing extensions, canonical
model-only failover, auth, concurrency limits, local quotas, circuit
breaker, Retry-After, stream protocol and no fallback once committed,
Responses text/tool translation and native affinity, preference persistence,
and bounded benchmark attempts. Mock tests do not establish upstream model
behavior. Python tests additionally exercise backup schema checks, private
file permissions, checksums, rejection of symlinks/tampering, and no
automatic restore activation.

## Live public catalog verification

`OLR_LIVE_CATALOG=1 go test -v ./internal/catalog -run TestPublicCatalogs -count=1`
was run twice after integration, most recently in 3.88s. It sends GET
requests to official public model-list endpoints only, without credentials.

| Provider | Catalog entries returned | Pinned verified-free policy offers | Test status |
|---|---:|---:|---|
| Kilo | 482 | 8 | PASS |
| OpenRouter | 489 | 12 | PASS |
| OrcaRouter | 220 | 2 | PASS |

Other rows remain visible/classified in dashboard; rolling/virtual models
without provable checkpoint identity, trial offers, unknown and paid rows
aren't eligible for pinned strict-free routing. These are point-in-time
observations; account eligibility and pricing may change. The full old
registry inventory and official source links are in provider-audit.md;
the 124 registrations have been inventoried, not all independently ported
or authenticated.

## One actual anonymous free inference

An isolated router process enabled only the anonymous Kilo free adapter
(no BYOK, no provider account credentials, client token random and ephemeral).
No private user prompt/source was sent. The adapter fetched 482 rows and
admitted 8. Health, dashboard, bearer rejection and readiness returned
expected statuses. One synthetic "Reply only with OK." request, maximum
8 output tokens, used selected pinned offer `liquid/lfm-3-1.7b:free`
and returned **HTTP 200 with a valid chat-completion choices array** in
0.473 s. Router process RSS after catalog sync was 17,352 kB (~16.9 MiB),
14 threads. This was a low-cost smoke test with a small model, **not** a
speed comparison or proof of quality/other model functionality. No user
credentials or paid inference were used. Kilo documents logging free prompts;
its example stays disabled until the operator explicitly opts in.
A reproducible optional equivalent is `python3 scripts/smoke_gateway.py --live-kilo`
after build (one synthetic call, exact free classification and no fallback).

Orca public catalog contained the two ordinary free aliases:
`deepseek/deepseek-v4.1-flash-1214-free` and
`z-ai/glm-5.3-flash-free`. Actual authorized inference and advanced
capabilities for these aliases have **not** been verified; the public list
does not publish context/tool metadata. The local small-chat cap in the
disabled Orca example is not a proven model context size.

## Repeat locally

```sh
export PATH="/path/to/go/bin:$PATH"
test -z "$(gofmt -l cmd internal)"
go vet ./...
go test -cover -count=1 ./...
go test -race -count=1 ./...
PYTHONDONTWRITEBYTECODE=1 python3 -m unittest discover -s scripts -p 'test_*.py'
sha256sum -c third_party/alpine.sha256
mkdir -p dist
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o dist/olr-linux-amd64 ./cmd/olr
./dist/olr-linux-amd64 -config config.example.json -check-config
./dist/olr-linux-amd64 -config config.docker.example.json -check-config
python3 scripts/smoke_gateway.py --binary dist/olr-linux-amd64
# Optional public catalog check (no inference):
OLR_LIVE_CATALOG=1 go test -v ./internal/catalog -run TestPublicCatalogs -count=1
```

See the packaged checksums and Git bundle. To finish v1.0, use the actual
user repository, the authorized target server, and free-account API keys
to perform real inference/client tests, extend provider coverage, confirm
unported account-specific capabilities and migration, and build the Docker
image. Do not equate public catalog listing with a verified API key or
successful agent session. Do not regard this release candidate as a
security-certified or complete stable public release.
