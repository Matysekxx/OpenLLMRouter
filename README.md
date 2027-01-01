# Open LLM Router

A fast, self-hosted **free-only** LLM gateway written in pure Go (zero external runtime dependencies) with an embedded **Alpine.js CSP** dashboard.

Connect your free API keys once and get a unified OpenAI-compatible endpoint (`GET /v1/models`, `POST /v1/chat/completions`, `POST /v1/responses`, `GET /v1/codex/models`) with multi-provider grouping, automatic failover, custom Auto Modes, and isolated one-command launchers for **Codex**, **OpenCode**, and **Aider**.

## Quick start (3 steps)

### 1. Initialize

**Windows (PowerShell):**
```powershell
.\dist\olr-windows-amd64.exe init
```

**Linux x64:**
```sh
./dist/olr-linux-amd64 init
```

`olr init` creates `config.json` (with keyless `kilo` and `ovh` pre-enabled), generates a secure `OLR_TOKEN` in `.env`, and installs `olr` into `~/.local/bin` (added to User `PATH` on Windows). Open a new terminal after installing.

### 2. Start the router

```sh
olr
```

Open `http://127.0.0.1:8080/dashboard/`, unlock with your `OLR_TOKEN` (from `.env`), and add any free provider keys you want.

### 3. Launch your client (isolated — never touches default configs)

```sh
olr codex -desktop   # Codex Desktop in isolated ~/.codex-olr profile
olr codex            # Codex CLI in isolated ~/.codex-olr profile
olr opencode         # OpenCode in isolated ~/.opencode-olr profile
olr aider            # Aider routed directly via CLI flags
```

Close the window and open Codex/OpenCode normally to return to your default setup.

## CLI commands

| Command | Description |
|---|---|
| `olr init` | Create `config.json`, generate `OLR_TOKEN` in `.env`, and install `olr` into PATH |
| `olr` / `olr serve` | Start the Open LLM Router server (reads `OLR_TOKEN` from env or `.env`) |
| `olr status` | Check router health and active model / Auto Mode counts |
| `olr codex` | Launch Codex CLI in isolated `~/.codex-olr` (`-desktop` for Desktop app, `-setup` for permanent `~/.codex`) |
| `olr opencode` | Launch OpenCode in isolated `~/.opencode-olr` (`-setup` writes `./opencode.json`) |
| `olr aider` | Launch Aider against the router without modifying Aider's config |
| `olr version` | Print version and target platform |
| `olr help` | Show CLI usage and examples |

Run `olr <command> -h` for flags (`-url`, `-token`, `-model`, `-allow-http`, etc.).

## Highlights

- **Single static binary (~11 MB)** for Windows `amd64` and Linux `amd64` — no Node.js, Python, or external database required.
- **Strictly-free chat providers**: 80+ built-in free-tier, free-alias, and keyless chat LLM providers covering the `freellmapi.co/models` free chat roster (including OpenRouter, Kilo, OrcaRouter, UnoRouter, xKiro, Routeway, BazaarLink, Waterfall, Puter, Moondream, Mistral, Groq, Cerebras, Google AI Studio, NVIDIA NIM, Cohere, Zhipu, HuggingFace, Ollama Cloud, OVH, AI Horde, LLM7, ElectronHub, Airforce, Inferbase, and more).
- **Multi-provider model grouping**: Equivalent models across providers share one canonical ID with automatic failover and per-model provider preference.
- **Built-in & custom Auto Modes**: `auto`, `auto:best`, `auto:coding`, `auto:reasoning`, `auto:fast`, `auto:vision`, plus user-defined `auto:<slug>`.
- **Any OpenAI-compatible tool**: Works with Cursor, Cline, Roo Code, Continue, Open WebUI, LibreChat, and standard OpenAI SDKs using `Base URL: http://127.0.0.1:8080/v1` and `OLR_TOKEN`.
- **Security defaults**: Loopback binding, bearer auth, strict CSP dashboard (zero inline JS/CSS), no prompt/response logging or persistence.

## Docker

```sh
cp config.docker.example.json config.json
cp .env.example .env
# Set OLR_TOKEN in .env
docker compose up -d --build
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
