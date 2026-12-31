# Rewrite Preparation & Pruning Inventory (Rust / Go)

Goal: keep **Open LLM Router** focused as a lightweight **LLM gateway server**
(used by agents like Codex, OpenCode, and Claude Code) paired with its
**configuration frontend (`client/`)**, and trim optional bloat before any
future rewrite in Rust or Go.

## Core to keep / port

| Subsystem | Current location | Why it stays |
| --- | --- | --- |
| HTTP gateway | `server/src/routes/proxy.ts`, `responses.ts`, `anthropic.ts`, `docs.ts` | `/v1/chat/completions`, `/v1/responses` (Codex), `/v1/messages`, `/v1/models` |
| SQLite store & migrations | `server/src/db/` | Keys, models, catalog inventory, routing settings, usage logs |
| Provider adapters | `server/src/providers/` (`OpenAICompatProvider`, native Google/Anthropic/Cohere/Cloudflare) | Standardized `ProviderDescriptor`, `validateKey()`, `modelsUrl` |
| Dynamic free-model discovery | `server/src/services/catalog-parser.ts`, `local-catalog.ts`, `builtin-model-discovery.ts`, `specialist-catalog.ts` | Safe zero-cost detection, pagination, pricing conflict rejection |
| Smart Routing Engine | `server/src/services/router.ts`, `lib/fallback-loop.ts`, `ratelimit.ts` | Strict `free-only`, cooldowns, `Retry-After`, `RouteSelectionReason`, request time budgets |
| Configuration frontend | `client/` | Dashboard for keys, provider inventory, fallback chains, settings |

## Removed routes (pruned for server-focused architecture)

- **MCP server (`/mcp`)** — removed (`server/src/routes/mcp.ts`); agent harnesses supply their own MCP/skills.
- **Gemini native proxy (`/v1beta`)** — removed (`server/src/routes/gemini.ts`); `GoogleProvider` remains active for `/v1/*`.
- **Ollama emulation (`ollamaRouter`)** — removed (`server/src/routes/ollama.ts`); `ollama` Cloud provider remains active for `/v1/*`.
- **Decision / classifier API (`/api/decisions`)** — removed (`server/src/routes/decisions.ts`).
- **Moderation (`/v1/moderations`)** — removed (`server/src/routes/moderation.ts`).

*Kept by decision:* Built-in **Playground & conversations** (`/api/conversations`) for testing, **`GoogleProvider`**, and **`ollama` Cloud provider**.

## Candidates still to prune before rewrite (awaiting confirmation)

None of these are required for an LLM gateway server + configuration UI:

1. **`desktop/` (Electron app)** — separate heavy build target and release pipeline. *Note:* `Dockerfile:63` currently copies `desktop/package.json` solely for the display version; remove that copy if `desktop/` is deleted.
2. **Media generation (`/api/media`)** — image, video, audio, TTS, and STT routes (`services/media*.ts`, `stackbilt`, `toshiv`, `varosity`, `speechify`, `rime`, `freetts`, `speechflow`, `sttai`, `replicavox`, `typecast`, `cartesia`, `hfspaces`, `apify`, `cloudinary`).
3. **Web search (`/api/search`)** — 11 search engine integrations (`tavily`, `exa`, `firecrawl`, `linkup`, `parallel`, `keenable`, `outcrawl`, `tinyfish`, `serpapi`, `serpsearch`, `brave`).
4. **Decision / classifier backend services & providers** — `halx`, `aisense`, `classifierdev`, `tanod`, `nyckel`, `apiverve`, `routing-decision.ts`, `services/decision.ts`.
5. **`cli/` interactive wizard** — keep only if users run `openllmrouter` locally to configure Codex/Claude.

## Recommended rewrite sequence

1. Freeze the JSON API contract for `/v1/*` and `/api/*` used by `client/`.
2. Prune confirmed optional subsystems above to shrink the surface area by ~50%.
3. Port core server (gateway + SQLite + discovery + routing) to a single Rust or Go binary serving the existing `client/dist/` bundle.
