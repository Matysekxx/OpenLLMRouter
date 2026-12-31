# Dynamic model catalog

Open **Model catalog → Provider inventory** to review all adapters, including
disconnected providers and services that cannot list models. Select a provider
to see each key's scan status, latest successful scan and active listing count.
The route groups below the inventory control inference. An inventory row alone
does not make the model routable.

## Discovery

The server scans enabled keys except those marked invalid. Four providers can
run concurrently. Keys on a single provider are read sequentially through their
own proxy. Each adapter supplies its own authentication and catalog URL.
Custom endpoints are checked against the configured URL policy. A scan lists
models without making inference requests.

The inventory combines provider listings with local chat, embedding and media
rows and locally known IDs. Nine specialist providers use dedicated listing
endpoints via `specialist-catalog.ts`: `puter`, `varosity`, `freeai`,
`replicavox`, `sttai`, `pinecone`, `typecast`, `cartesia`, and `nyckel`.
Providers without a model-listing API—search engines (`tavily`, `exa`,
`firecrawl`, `linkup`, `parallel`, `keenable`, `outcrawl`, `tinyfish`,
`serpapi`, `serpsearch`, `brave`), fixed-model decision/media/speech services
(`halx`, `aisense`, `classifierdev`, `tanod`, `apiverve`, `speechflow`,
`speechify`, `rime`, `freetts`, `toshiv`), curated routes (`hfspaces`,
`apify`, `cloudinary`, `roboflow`), and opt-in `stackbilt` (explicit
`media_models` rows only)—expose local known IDs instead of inventing
upstream lists. A listing belongs to a specific provider and key, so two
accounts or endpoints may show the same checkpoint. Each key has an endpoint
ID. Custom keys sharing a normalized URL share this ID. The inventory omits
credentials and URL query parameters. Models hidden by an upstream API cannot
be inferred from its response.

## Pricing and registration

| Classification | Evidence |
| --- | --- |
| `verified_free` | Explicit zero pricing, a trusted free alias or a matching provider policy |
| `freemium` | Provider marks the plan as freemium or free tier |
| `trial` | Provider marks a trial |
| `paid` | Nonzero prices or explicit paid metadata |
| `unknown` | Missing, conflicting or unreadable evidence |

Only eligible free chat models on built-in providers enter automatic routing.
The provider's actual account limits and billing terms still apply. The
inventory retains excluded models and explains the exclusion. Missing models
are marked retired after a complete response. A failed scan keeps the previous
snapshot. Discovery only disables routes it created automatically. Explicit
registrations, local disables, model overrides and deletion markers survive.

## Configuration

Set these options in the server's environment or the root `.env` file.

| Variable | Default | Effect |
| --- | --- | --- |
| `BUILTIN_MODEL_DISCOVERY` | `auto` | Scan on startup, new key and timer. Use `manual` for dashboard refresh or `off` to stop inventory scans. |
| `CUSTOM_MODEL_SYNC_INTERVAL_MS` | `86400000` | Shared timer interval. Zero disables startup and periodic scans. |
| `CUSTOM_MODEL_CATALOG_MAX_MB` | `10` | Total response size per scan, capped at 64 MiB. |
| `CATALOG_FILTERS` | unset | Per-provider model ID rules for automatic registration. |
| `CUSTOM_MODEL_SYNC_FREE_PATTERNS` | unset | Additional comma-separated ID patterns across providers. |
| `CUSTOM_MODEL_AUTO_REGISTER` | `false` | Opt into the separate legacy custom endpoint import job. This can register unpriced models. |

```dotenv
CATALOG_FILTERS={"groq":{"include":["llama*"],"exclude":["*preview*"]}}
```

Patterns match the whole ID and are case-sensitive. Only `*` is a wildcard.
Exclusions win. Filtering cannot turn paid or unknown models into free ones.

## Dashboard API

These endpoints require dashboard authentication.

- `GET /api/models/inventory?platform=groq&pricing=unknown&q=llama&offset=0`
  returns the provider directory, matching listing count and up to 50 entries.
  Use `keyId` to select one connection.
- `POST /api/models/refresh-free` with `{}` refreshes all connections.
  Send `{"platform":"custom"}` or a built-in platform to narrow the scan.
- `GET /api/models/groups` returns the routing groups.

A scan accepts up to 50,000 entries across 100 pages. The interactive import
picker retains its smaller limit. Unsupported continuation signals, repeated
cursors and exceeded limits fail a scan instead of retiring the unseen tail.
OpenAI-compatible pagination sends only cursor values to the original endpoint.
