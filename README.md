# Open LLM Router (Go + Alpine.js)

A lightweight, single-binary **strict-free-only** LLM gateway written in pure Go (standard library only, zero external runtime dependencies) with an embedded **Alpine.js CSP** configuration dashboard.

Built to run comfortably on a **Raspberry Pi**, old Linux box, home server, or Windows desktop — and plug straight into **Codex**, **OpenCode**, or any OpenAI-compatible client.

## Features

- **Tiny footprint**: Single static binary (~10 MB), zero Node.js/Python/database required at runtime.
- **Cross-platform**: Builds natively for Linux `amd64` and Windows `amd64`.
- **100+ built-in free/free-tier LLM providers** (all chat/LLM providers from the original fork): Set an API key in `.env` and `auto_enable_with_key: true` automatically enables the provider and discovers **all** its free chat models:
  - **Pricing-aware / free-alias aggregators**: OpenRouter, Kilo (keyless opt-in), OrcaRouter, UnoRouter, xKiro, Routeway, BazaarLink, Token Harbor, Mixlayer, NagaAI, Numes, Blaze, APINex, BeatAPI.
  - **Major free-tier APIs**: Mistral, Groq, Cerebras, NVIDIA NIM, Google AI Studio (Gemini Flash / Flash-Lite / Gemma), Cohere, Cloudflare Workers AI, Zhipu / Z.ai, HuggingFace Router, Ollama Cloud, OVH AI Endpoints (keyless opt-in), AI Horde (keyless opt-in), LLM7, Pollinations.
  - **Additional OpenAI-compatible gateways**: Agnes, NavyAI, NaraRouter, SEA-LION, AMD Radeon Cloud, ModelScope CN / International, Volcengine Ark, LongCat, iFlytek Spark, cheapllm.shop, TokenReply, PowerTokens, AnyAPI, B.AI, FreeInference, FreeModel, ElectronHub, Experiential, Router9, Septor, CLOD, GonkaBroker, Lucidity, Airforce, DreamPrompting, Waterfall, MegaNova, VoidAI, Munito, Kado, Silvr, SimpleLLM, LLMTR, Gizmo, Inferbase, Kenari, KiosAPI, Typhoon, Plugsky, Speka, Nabh, Zro, NovAI, LLM.kiwi, Meldport, BlockRun, Nutrient, OpenCode Zen, Requesty, Dahl, SiliconFlow, Reka.
- **Adaptive routing & safe failover**: Tracks latency/TTFB/success rates, enforces local quotas and circuit breakers, and fails over only to equivalent free offerings before response commit.
- **OpenAI-compatible API**: `GET /v1/models`, `POST /v1/chat/completions`, and `POST /v1/responses` (including SSE streaming and opt-in stateless translation).
- **Embedded Alpine.js dashboard**: Open `http://127.0.0.1:8080/dashboard/` to inspect providers, discovered free models, routing stats, and preferences.

## Quick start

### Linux / Raspberry Pi

```sh
cp config.example.json config.json
chmod 600 config.json
export OLR_TOKEN="$(openssl rand -hex 32)"

# Export only the provider keys you have — each one auto-enables its provider:
export MISTRAL_API_KEY='...'
export OPENROUTER_API_KEY='...'
export ORCAROUTER_API_KEY='...'
export UNOROUTER_API_KEY='...'
export GROQ_API_KEY='...'

./dist/olr-linux-amd64 -config config.json -check-config
./dist/olr-linux-amd64 -config config.json
```

For Raspberry Pi 4/5 (64-bit), use `./dist/olr-linux-arm64`. For Raspberry Pi 2/3 (32-bit), use `./dist/olr-linux-armv7`.

### Windows (PowerShell)

```powershell
Copy-Item config.example.json config.json
$env:OLR_TOKEN = "your-random-secret-token-at-least-16-chars"
$env:MISTRAL_API_KEY = "..."
$env:OPENROUTER_API_KEY = "..."
.\dist\olr-windows-amd64.exe -config config.json -check-config
.\dist\olr-windows-amd64.exe -config config.json
```

Open `http://127.0.0.1:8080/dashboard/` and enter `OLR_TOKEN`.

### Keyless opt-in providers

`kilo`, `ovh`, and `aihorde` work without an API key and are `enabled: false` by default in `config.example.json`. Change `"enabled": true` to enable them (note: Kilo's anonymous free tier may log prompts for training).

### Cloudflare Workers AI

Cloudflare requires your account ID in the URL. Add it to `providers` in `config.json`:

```json
{
  "id": "cloudflare",
  "base_url": "https://api.cloudflare.com/client/v4/accounts/<ACCOUNT_ID>/ai/v1",
  "discovery": "auto",
  "auto_enable_with_key": true
}
```

### Docker (multi-arch: amd64, arm64, arm/v7)

```sh
cp config.docker.example.json config.json
cp .env.example .env
# Edit .env and set OLR_TOKEN + your provider API keys
docker compose up -d --build
```

## Connect Codex or OpenCode

Merge into `~/.codex/config.toml` using an exact canonical model ID from `GET /v1/models`:

```toml
model = "replace-with-canonical-model-id"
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

# Windows x64
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o dist/olr-windows-amd64.exe ./cmd/olr
# Linux x64
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o dist/olr-linux-amd64 ./cmd/olr
# Raspberry Pi 4/5 (arm64)
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags="-s -w" -o dist/olr-linux-arm64 ./cmd/olr
# Raspberry Pi 2/3 (armv7)
CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 go build -trimpath -ldflags="-s -w" -o dist/olr-linux-armv7 ./cmd/olr
```

## Documentation

- [Routing](docs/routing.md)
- [Deployment (Debian / systemd / Docker)](docs/deployment.md)
- [Tools (benchmark / backup)](docs/tools.md)
- [Provider audit](docs/provider-audit.md)
- [Roadmap](ROADMAP.md)

## License

MIT. Original FreeLLMAPI attribution is retained in `LICENSE` and `docs/UPSTREAM-LICENSE.txt`. Alpine.js CSP and Vue licenses are in `third_party/`.
