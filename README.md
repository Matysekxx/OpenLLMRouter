# Open LLM Router

A lightweight, self-hosted **free-only** LLM gateway written in pure Go (zero external runtime dependencies) with an embedded **Alpine.js CSP** dashboard.

Connect your free API keys once, and get a unified OpenAI-compatible endpoint (`GET /v1/models`, `POST /v1/chat/completions`, `POST /v1/responses`, `GET /v1/codex/models`) with multi-provider grouping, smart failover, and customizable Auto Modes for **Codex CLI**, **OpenCode**, and any OpenAI-compatible tool.

## Highlights

- **Single static binary (~10 MB)** for Linux `amd64` and Windows `amd64` — no Node.js, Python, or external database required.
- **Strictly-free providers only**: ~78 built-in free-tier, free-alias, and keyless chat LLM providers. Add keys in the dashboard (`data/runtime.json`, mode `0600`) or via environment variables.
- **Multi-provider model grouping**: Equivalent models across providers are grouped under one canonical ID with automatic failover and per-model provider preference.
- **Built-in & custom Auto Modes**: Route with `auto`, `auto:best`, `auto:coding`, `auto:reasoning`, `auto:fast`, `auto:vision`, or create your own `auto:<slug>` with custom filters, providers, keywords, and pinned models.
- **Native Codex & OpenCode catalogs**: Serves `GET /v1/codex/models` (or downloadable `olr-models.json`) and generates full `opencode.json` configurations.
- **Strict security defaults**: Loopback binding by default, bearer token auth, CSP-hardened dashboard, and no prompt/response persistence.

## Quick start

### Windows (PowerShell)

```powershell
Copy-Item config.example.json config.json
$env:OLR_TOKEN = "replace-with-a-strong-random-token"
.\dist\olr-windows-amd64.exe -config config.json
```

### Linux x64

```sh
cp config.example.json config.json
export OLR_TOKEN="$(openssl rand -hex 32)"
./dist/olr-linux-amd64 -config config.json
```

### Docker

```sh
cp config.docker.example.json config.json
cp .env.example .env
# Set OLR_TOKEN in .env
docker compose up -d --build
```

Open `http://127.0.0.1:8080/dashboard/` and unlock with `OLR_TOKEN`.

## Connect Codex (isolated launch or permanent setup)

Launch **Codex CLI** or **Codex Desktop** in an isolated `CODEX_HOME` (`~/.codex-olr`) with the live free catalog and direct API key auto-configured. Your default `~/.codex` profile (OpenAI / Astra) is **never modified** — closing the window and opening Codex normally brings back your default setup.

```powershell
# Windows (PowerShell) — token can come from OLR_TOKEN, -token, or .env
.\dist\olr-windows-amd64.exe codex -token <your-token>
.\dist\olr-windows-amd64.exe codex -desktop -token <your-token>
# Optional: pick a specific model or pass extra flags to codex after --
.\dist\olr-windows-amd64.exe codex -model auto:coding -- --full-auto
```

```sh
# Linux x64
./dist/olr-linux-amd64 codex -token <your-token>
```

If you prefer writing the Open LLM Router profile permanently into `~/.codex/config.toml` (backs up existing config to `config.toml.bak`):

```powershell
.\dist\olr-windows-amd64.exe codex -setup -token <your-token>
```

Manual `~/.codex/config.toml` snippet:

```toml
model = "auto"
model_provider = "olr"
model_catalog_json = "~/.codex-olr/olr-models.json"
web_search = "disabled"

[model_providers.olr]
name = "Open LLM Router"
base_url = "http://127.0.0.1:8080/v1"
wire_api = "responses"
experimental_bearer_token = "<your-token>"
requires_openai_auth = false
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

## Documentation

- [Routing](docs/routing.md)
- [Deployment](docs/deployment.md)
- [Tools (benchmark & backup)](docs/tools.md)
- [Provider audit](docs/provider-audit.md)

## License

MIT. Original FreeLLMAPI attribution is retained in `LICENSE` and `docs/UPSTREAM-LICENSE.txt`. Alpine.js CSP and Vue licenses are in `third_party/`.
