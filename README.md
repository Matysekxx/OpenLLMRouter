# OpenLLMRouter

Open-source, local-first multi-provider LLM router and gateway. Manage provider credentials encrypted at rest, discover live free-tier model catalogs, unify identical checkpoints across providers with automatic failover, and expose OpenAI, Anthropic, Gemini, Ollama, and Codex-compatible endpoints locally.

See the [project roadmap](ROADMAP.md) for planned releases and progress.

## Features

- **Unified API gateway**: Single local `/v1` endpoint supporting OpenAI Chat Completions, Responses API, Anthropic Messages API, Gemini, Ollama, Embeddings, and MCP.
- **[Dynamic model catalog](docs/en/architecture/05-catalog-sync.md)** lists all registered providers and shows paid, unverified and retired models separately. Automatic routing imports eligible free chat models from connected providers (NVIDIA NIM, Google AI Studio free Flash/Gemma tiers, OpenRouter `:free`, UnoRouter `:free`, OrcaRouter `-free`, Token Harbor `:free`, AI Horde, and more) while filtering out paid and non-chat specialist models.
- **Broad provider support**: Native adapters (Anthropic Messages API, Google AI Studio, Cohere, Cloudflare Workers AI, AI Horde, and more), major hosted OpenAI-compatible providers (NVIDIA NIM, OpenRouter, Groq, Cerebras, Mistral, OpenAI, DeepSeek, xAI, Together AI, Fireworks AI, DeepInfra, Perplexity, Scaleway, Hyperbolic, and others), plus custom/self-hosted presets (Ollama, LM Studio, vLLM, LocalAI, llama.cpp, Jan, LiteLLM Proxy, Open WebUI).
- **Named endpoints & failover**: Group routes by checkpoint with per-provider 7-day metrics, create custom `auto:<name>` pools, and control Codex picker visibility independently.
- **Local-first & private**: Provider API keys are encrypted at rest (AES-256-GCM) in local SQLite. No telemetry, no remote update channel, no external catalog feed.

## Quick start

Requires Node.js >= 20.18 (Node 26 recommended; see `.nvmrc`):

```sh
npm ci
npm run dev
```

For production builds:

```sh
npm run build
npm run start -w server
```

For Docker, copy the minimal settings below. See [.env.advanced.example](.env.advanced.example) for optional settings.

```sh
cp .env.example .env
# Edit .env and set ENCRYPTION_KEY (64 hex chars)
docker compose up --build -d
```

The server listens on `http://127.0.0.1:3001` by default. Keep it bound to localhost or behind HTTPS + authentication on a trusted network.

## Codex CLI launcher

Obtain your unified router API key from the dashboard, then run Codex against OpenLLMRouter without touching your default Codex config:

```powershell
$env:OPENLLMROUTER_URL = 'http://127.0.0.1:3001'
$env:OPENLLMROUTER_API_KEY = '<your router API key>'
.\openllmrouter-codex.cmd
```

```sh
export OPENLLMROUTER_URL=http://127.0.0.1:3001
export OPENLLMROUTER_API_KEY='<your router API key>'
sh ./openllmrouter-codex
```

## Development & tests

```sh
npm run test:local-catalog
npm run build
npm run lint
npm test
npm run test:migrations
```

## License

[MIT](LICENSE)
