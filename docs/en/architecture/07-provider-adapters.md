# Provider adapters

All upstream integrations in Open LLM Router extend `BaseProvider`
(`server/src/providers/base.ts`) and are registered in
`server/src/providers/index.ts`.

## Standardized descriptor

Every adapter exposes `describe(): ProviderDescriptor`:

| Field | Type | Meaning |
| --- | --- | --- |
| `platform` | `Platform` | Unique provider identifier used across DB tables and routes. |
| `name` | `string` | Human-readable display name shown in the dashboard. |
| `apiBaseUrl` | `string \| null` | Stable API base URL, or `null` when key-dependent or unavailable. |
| `keyless` | `boolean` | True when the provider accepts anonymous requests with the `no-key` sentinel. |
| `supportsChat` | `boolean` | True if the adapter can serve chat completions. |
| `supportsKeyValidation` | `boolean` | False if automated key checks would spend quota or are forbidden. |
| `supportsKeyPolling` | `boolean` | False to avoid periodic re-probes against billed endpoints. |
| `hasQuotaProbe` | `boolean` | True when `fetchQuota()` queries a real balance/quota endpoint. |
| `keyCheckUnavailableReason` | `KeyCheckUnavailableReason \| null` | Why keys are not probed (`'quota'`, `'forbidden'`, or `null`). |

Use `getProviderDescriptor(provider)` from `server/src/providers/index.ts` to
include `supportsModelListing: boolean`, which checks both
`isModelCatalogSource(provider)` and `specialistUrls.has(provider.platform)`.

## OpenAI-compatible providers

Most hosted gateways and local servers use `OpenAICompatProvider`
(`server/src/providers/openai-compat.ts`). To add an OpenAI-compatible
provider **without changing source code**, configure it in the dashboard as a
Custom endpoint (`POST /api/keys/custom`) with its base URL and API key.
Custom endpoints share the same discovery, proxy, URL-guard, and health
infrastructure as built-in providers.

## Model discovery contracts

- **Standard adapters (`ModelCatalogSource`)**: implement `modelsUrl` and
  `fetchModelCatalog(apiKey, quotaContext?, pageToken?)`, and optionally
  `nextModelCatalogPage(payload, pageToken?)` for paginated responses.
- **Specialist catalog sources (`server/src/services/specialist-catalog.ts`)**:
  used for non-OpenAI or non-chat services whose listing endpoint uses a custom
  envelope, authentication header, or resource type (`puter`, `varosity`,
  `freeai`, `replicavox`, `sttai`, `pinecone`, `typecast`, `cartesia`,
  `nyckel`). Entries are persisted in `catalog_entries` without auto-enabling
  chat routes.
- **Providers without a listing API**: search engines, fixed-model decision or
  speech services, curated routes, and opt-in `stackbilt` expose locally known
  IDs in the inventory instead of fabricating upstream responses.

## Key validation contract

- `validateKey(apiKey)` returns `true` for valid keys, `false` or
  `{ valid: false, error }` for rejected keys (401/403), and throws on
  transient transport or 5xx errors so healthy keys are not falsely disabled.
- Never issue a billable generation request just to probe a key. If no safe
  read-only probe exists, override `supportsKeyValidation` to `false` and let
  real traffic promote the key to `healthy`.
- `GET /api/keys/providers` aggregates per-platform `status`
  (`unconfigured`, `healthy`, `degraded`, `error`, `unknown`), sanitized
  `lastError`, and `lastCheckedAt` from `api_keys` and `catalog_scans`.
- `POST /api/keys/test` validates a credential (with optional `baseUrl` and
  `proxyUrl`) before saving it, returning `healthy`, `invalid`, `unverifiable`
  (when `supportsKeyValidation === false`), or `error` along with `latencyMs`
  without echoing credentials.

## Community adapter checklist

1. Choose an existing base class (`OpenAICompatProvider` if possible, otherwise
   extend `BaseProvider`).
2. Add the platform ID to `shared/types.ts` (`Platform`) and `server/src/routes/keys.ts` (`PLATFORMS`).
3. Register the adapter in `server/src/providers/index.ts`.
4. Implement `validateKey()` (or set `supportsKeyValidation = false` with an
   appropriate `keyCheckUnavailableReason`).
5. Expose `ModelCatalogSource` or add a `specialist-catalog.ts` entry if the
   provider publishes a real listing API; otherwise document why it cannot list
   models.
6. Add unit tests under `server/src/__tests__/providers/` covering
   `describe()`, key validation, and error handling without leaking secrets.
7. Run `npm run lint`, `npm run build:server`, and the relevant Vitest suites.
