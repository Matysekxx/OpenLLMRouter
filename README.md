# Open LLM Router (Go + Alpine.js)

A lightweight, single-binary, **strictly-free-only** LLM gateway written in pure Go with an embedded **Alpine.js CSP** dashboard.

No paid subscriptions, no paid-only providers, no Node.js/Python/database at runtime. Self-host it on any Linux/Windows server, add your free API keys (or enable no-key providers) right from the dashboard, and point **Codex**, **OpenCode**, or any OpenAI-compatible client at `model = "auto"`.

## What's included

- **Strictly-free providers only** (~78 curated free / no-card / free-alias / keyless providers from FreeLLMAPI — zero paid-only, card-required, or retired APIs).
- **Self-updating local catalog**: Queries each enabled provider's `/models` endpoint directly and admits only free chat models.
- **Smart auto-routing (`auto`, `auto:best`, `auto:fast`)**:
  - `auto`: Follows your dashboard strategy (**Best & Newest**, **Fast & Light**, or **Pinned Only**), tries your pinned models first, and seamlessly fails over across providers when one hits a 429 or goes down.
  - `auto:best`: Picks the strongest/newest free model available (DeepSeek V4/R1, Qwen 3/4 large, Mistral Large/Devstral, Llama 4/3.3 70B, Gemini Flash, GLM 5, Kimi K2, etc.).
  - `auto:fast`: Picks the lowest-latency lightweight free model available.
- **Clean Alpine.js dashboard** (`http://127.0.0.1:8080/dashboard/`):
  - **Providers**: Search/filter by category, click **Get free key ↗**, paste keys directly in the UI (saved locally in private `data/runtime.json` with mode `0600`) or load from `.env`, toggle providers ON/OFF live without restarting.
  - **Models & Routing**: Choose auto-router mode, pin your favorite free models to the top, or exclude models from `auto`.
  - **Connect & Test**: One-click copy snippets for Codex, OpenCode, and `curl` + built-in live chat test.
  - **Activity**: KPI cards, active provider status, recent routed requests, and JSON export.

## Quick start

### Windows (PowerShell)

```powershell
Copy-Item config.example.json config.json
$env:OLR_TOKEN = "your-random-secret-token-min-16-chars"
.\dist\olr-windows-amd64.exe -config config.json
```

### Linux x64

```sh
cp config.example.json config.json
export OLR_TOKEN="$(openssl rand -hex 32)"
./dist/olr-linux-amd64 -config config.json
```

Open `http://127.0.0.1:8080/dashboard/`, unlock with `OLR_TOKEN`, and enable any free provider you like.

### Connect Codex (`~/.codex/config.toml`)

```toml
model = "auto"
model_provider = "olr"

[model_providers.olr]
name = "Open LLM Router"
base_url = "http://127.0.0.1:8080/v1"
env_key = "OLR_TOKEN"
wire_api = "responses"
```

## Build from source

Requires Go 1.22+:

```sh
gofmt -w cmd internal
go vet ./...
go test ./...

CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o dist/olr-windows-amd64.exe ./cmd/olr
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o dist/olr-linux-amd64 ./cmd/olr
```

## License

MIT. Original FreeLLMAPI attribution is retained in `LICENSE` and `docs/UPSTREAM-LICENSE.txt`. Alpine.js CSP and Vue licenses are in `third_party/`.
