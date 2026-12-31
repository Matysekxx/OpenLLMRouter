# Provider discovery and free-tier audit

**Reviewed 2026-12-31 (Europe/Prague).** This is a new clean Go implementation,
not a verified rewrite applied to the user's current Open LLM Router repository.
The available old archive, `freellmapi-source.zip`, was copied from the user's
Library unchanged. ZIP comment identifies revision
`f10250635aadf2eb5dfacb92ad553ff3f706b49b`; SHA-256:
`135fe9f292cc9d887ca5b9161bd9954e7e8de7ca0c47a5ba40111765002081b2`.
There was no Git working tree or remote in the ZIP and no current authorized
repository available. Its original MIT license is preserved in
[UPSTREAM-LICENSE.txt](UPSTREAM-LICENSE.txt); this implementation did not
import TypeScript implementation code or legacy secret material.

The archive's monorepo is Node/TypeScript with client, server, CLI and shared
workspaces, separate desktop entry points, 68 database migration TypeScript
files and a legacy provider registry. The registry source has **124 distinct
registrations (123 built-ins plus custom placeholder)**, while the older
supported-platforms documentation claims 106 entries. The source inventory
below uses the actual registry, not the outdated headline. No current
database or API key/configuration export was available; no migration of
live SQLite data or old encrypted keys was performed.

## Verified live public catalog results (read-only)

The following official public GET endpoints returned HTTP 200 on 2026-12-31.
These GET tests used no account login, secrets, inference requests or paid usage. A separate single anonymous Kilo smoke test later succeeded through the integrated router, using only a synthetic prompt and the documented no-BYOK free route. No user-account eligibility was tested. Count =
all rows returned by the endpoint, not the number of usable model checkpoints.
The project reproduces this with:

```sh
OLR_LIVE_CATALOG=1 go test -v ./internal/catalog -run TestPublicCatalogs
```

| Provider | Official model endpoint | Returned entries | Verified-free pinned text models admitted by policy | Actual inference |
|---|---|---:|---:|---|
| OpenRouter | https://openrouter.ai/api/v1/models | 489 | 12 | Not tested; account API key required |
| Kilo | https://ai-gateway.kilo.ai/api/v1/models | 482 | 8 | One anonymous synthetic inference through Go gateway: HTTP 200 |
| OrcaRouter | https://api.orcarouter.ai/v1/models | 220 | 2 | Not tested; eligible account API key required |

OpenRouter also reported total_count=489, with no next page; the result
matched this advertised count. Other two returned a complete data array as
documented but did not report independent total counts. The numbers change
with availability; they do not prove global model availability, per-account
access, context limits, health or Codex compatibility. Apart from the single anonymous Kilo test, actual inference, streaming, local account limits and inference eligibility need authorized free-only tests. See docs/verification.md. The public listing is deliberately
not treated as proof of API key authorization.

### Implemented pricing policies

- **OpenRouter:** [official free-variant policy](https://openrouter.ai/docs/guides/routing/model-variants/free)
  and [models API](https://openrouter.ai/docs/api_reference/models).
  Require a pinned `:free` ID, numeric zero prompt and completion prices
  and zero for every other advertised price field. Positive fees => paid;
  missing/ambiguous metadata => unknown. Reject virtual and rolling aliases
  from pinned-checkpoint routing. A zero-priced non-`:free` model can still
  require funded account; do not assume eligibility. Paid addons (native web
  search, moderation/alignment plugins, PDF processing etc.) and paid
  fallback arrays must never be accepted on free-only requests.
  Of 489 rows, 14 had `:free` suffixes; two were rolling aliases and were
  excluded, leaving 12 pinned offers. `openrouter/free` is a virtual router,
  retained in the dashboard but not a pinned model. Official docs indicate
  no-credit free routes have an account cap; do not attempt to bypass it.

- **Kilo:** [official account/anonymous policy](https://kilo.ai/docs/gateway/authentication)
  and [models and providers](https://kilo.ai/docs/gateway/models-and-providers).
  The public catalog's live `isFree: true` field plus all-zero model price
  metadata is required. Only anonymous requests are allowed by the new
  pricing mode, so account/BYOK billing cannot be triggered. NVIDIA endpoints
  are explicitly trial-use-only under Kilo's documentation; the three NVIDIA
  free rows were classified `trial`. Of 482 rows, 14 advertised `isFree`;
  three trial-only, two virtual routers and one rolling alias excluded ⇒
  eight admitted. **Opt-in only**: free endpoint use can be logged for training.
  Avoid submitting secrets, proprietary source or personal data; consult
  current terms before enabling. Do not circumvent shared per-IP/account limits.

- **OrcaRouter:** [official free offers](https://www.orcarouter.ai/offers),
  [named router policy](https://docs.orcarouter.ai/routing/named-routers)
  and [pricing](https://www.orcarouter.ai/pricing).
  Recognize ordinary `-free` aliases whose live request price is exactly zero,
  require chat-completions capability, every advertised fee zero, and no
  virtual model. Exclude the rotating `orcarouter/free` multi-model router.
  Two zero-price ordinary IDs found:
  `deepseek/deepseek-v4.1-flash-1214-free` and
  `z-ai/glm-5.3-flash-free`. These are **not trial-wallet credits**; the
  provider documents rotating ordinary free lineup IDs. An established
  account linked to an eligible GitHub profile can be required; linking an
  established GitHub account is distinct from purchasing credits. The API
  listing does not expose account eligibility, tools, context size, or native
  Responses compatibility for these two rows. Unspecified capabilities are
  conservative unknown/false, so a client requiring tools or a known context
  may be rejected until these specific Orca offers have trustworthy
  capability evidence (explicit per-model rules are supported). For basic text chat only, the disabled Orca example includes opt-in local `unknown_context_limit: 4096`, a conservative request cap rather than a claimed context window. It does not allow unknown tools or other advanced capabilities. The provider
  also describes potentially paid tools and named routers that can escalate
  to paid models; the router must never substitute these.

The automatic live modes are valid only at their documented HTTPS API origin,
port and path (loopback mocks are explicitly test-only). No redirects, no
cross-origin pagination or bearer credential forwarding to next links.
Known policies cannot be overridden by an operator rule to permit a positive
or missing price. All other OpenAI-compatible providers use `generic`
(discover IDs via list) or `manual` (when no safe list exists). Their rows are
unknown by default. An operator exact-model rule needs a current official
source/record of a free, no-overage offer, an explicit `free_until` not more
than seven days ahead, and a credential/plan where paid overage is disabled.
Renewal of the model list alone does **not** extend this expiration.
No source or unclear account terms => unknown; trial wallets, paid
subscriptions, promotional credits that can turn into billing and paid
offers are not admitted. Keep free accounts separate from any paid accounts.

## Identity and exact-alias example

Model identity starts from provider-specific ID unless both catalog fields
prove a released checkpoint: a `canonical_slug` with an exact YYYYMMDD release
date plus a `hugging_face_id` naming its repository. When both are present,
the identity is `checkpoint:<dated-slug>#<repository>`; another offer must
have the same metadata pair to group automatically. A repository alone can
contain mutable weights, and a model name alone can refer to multiple
versions. No automatic fuzzy matching or suffix stripping. If a provider
does not publish the same stable metadata, use an explicit alias rule
supported by evidence, not an assumption.

A curated **operator-reviewed example** from the two live catalogs:
OpenRouter and Kilo both list `recursive/flint-v1.1:free`, exactly named
Flint **1.1**, with identical creation epoch 1796248465 and context 262144.
OpenRouter publishes canonical slug `recursive/flint-v1.1-20261202` and
repository `RecursiveSI/flint-v1.1`; Kilo names `recursive` as its underlying
inference provider, but omits canonical slug/repository. This is strong
metadata evidence, not a cryptographic weight checksum. If operator confirms
these version-pinned endpoints are equivalent, add the same exact rule to
each provider configuration:

```json
{
  "id": "recursive/flint-v1.1:free",
  "canonical": "checkpoint:recursive/flint-v1.1-20261202#RecursiveSI/flint-v1.1",
  "evidence": "Live OpenRouter and Kilo catalogs 2026-12-31 matched named release, creation epoch, context and Recursive underlying vendor; operator verified checkpoint equivalence"
}
```

Dynamic price is still independently revalidated; this alias cannot turn a
paid route into free. Do not map the mutable `~recursive/flint-latest:free`
alias to this checkpoint permanently.

## Independent official pricing/API checks (no live key tests)

| Provider | Official sources reviewed 2026-12-31 | Classification and implications |
|---|---|---|
| Groq | [models API](https://console.groq.com/docs/api-reference), [rate limits](https://console.groq.com/docs/rate-limits?model=all&plan=developer), [models](https://console.groq.com/docs/models) | Free account limits exist, account/organization quota matters. Generic list only; a model list cannot prove free-plan entitlement. Operator exact rule with no-overage account. |
| Cerebras | [catalog](https://inference-docs.cerebras.ai/models/overview), [rate limits](https://inference-docs.cerebras.ai/support/rate-limits) | Current docs describe Free Trial credits with card and 30-day expiry, not an unconditional free API. Trial excluded. |
| NVIDIA | [NIM model explorer](https://build.nvidia.com/explore/discover) | Free developer serverless endpoints advertised; individual model trial terms/limits and auth need verification; no generic allowlist or production entitlement inferred. |
| Mistral | [billing/usage](https://docs.mistral.ai/admin/billing-usage), [model lifecycle](https://docs.mistral.ai/inference/model-lifecycle) | Current free mode has Vibe allowance, API is pay-as-you-go; individual experimental releases may differ. No automatic free classification. |
| Z.ai (Zhipu) | [pricing](https://docs.z.ai/guides/overview/pricing), [HTTP API](https://docs.z.ai/api-reference/introduction) | GLM-4.7-Flash, GLM-4.5-Flash and GLM-4.6V-Flash documented free including cached input/storage and completion as of review. Generic OpenAI-compatible wire requires actual listing/endpoint confirmation, or manual expiring exact IDs; no authenticated test performed. Do not confuse FlashX (paid) with Flash (free). |
| DeepSeek direct (not registered in old source) | [official prices and versions](https://api-docs.deepseek.com/quick_start/pricing/) | Direct API bills tokens; free app/chat access does not imply free API. Use verified Orca alias if authorized and available. |
| Cohere | [key types](https://docs.cohere.com/v2/docs/rate-limits) | Trial keys free but usage-limited; production keys paid; excluded absent a separate verified evaluation entitlement. |
| Hugging Face | [Inference Providers billing](https://huggingface.co/docs/inference-providers/pricing) | No free-user monthly inference credit in current official docs; paid credits or paid subscription. Do not adopt legacy claim of free allowance. |
| Ollama Cloud | [models list](https://docs.ollama.com/api/openai-models), [API quickstart](https://docs.ollama.com/quickstart) | Model listing exists, but account plan/model free eligibility not established from it; generic unknown by default. |
| Cloudflare | [Workers AI prices](https://developers.cloudflare.com/workers-ai/platform/pricing/), [errors](https://developers.cloudflare.com/workers-ai/platform/errors/) | Free quota is conditional; paid plan can bill overage; need account-specific neuron quota, eligible models and native adapter. Not ported. |
| Google | [AI developer quickstart](https://ai.google.dev/gemini-api/docs/get-started) | Key and project eligibility required; current exact free models/paid-overage and OpenAI compatibility not established by this check. Do not enable by default. |

## Full legacy registry inventory

The following source-level inventory is not a claim of full current live
provider coverage. Every registration is tracked; providers not checked
against current official terms and endpoint docs remain **unknown/not tested**.
A legacy URL is an address seen in the archive, not evidence that it is
current or that requests are allowed for free. `generic candidate` means the
old adapter uses OpenAI-compatible classes, not that custom authentication,
format quirks, modalities or quotas have been ported. Native-only or other
modality services are intentionally outside the current text router unless
an official compatible text endpoint is verified. For each non-live row
found/verified counts are not measured (—); there were no real key/inference
tests.

| Platform | Legacy source / declared base URL | New router disposition (current audit) |
|---|---|---|
| `aclide` | `aclide.ts` | native or specialist adapter not ported; current terms unknown |
| `agnes` | `index.ts`; https://apihub.agnes-ai.com/v1 | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `aihorde` | `aihorde.ts` | native or specialist adapter not ported; current terms unknown |
| `ainative` | `index.ts`; https://api.ainative.studio/api/v1 | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `aion` | `index.ts`; https://api.aionlabs.ai/v1 | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `airforce` | `airforce.ts` | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `aisense` | `decision-only.ts` | outside current text-chat scope / not ported; current terms unknown |
| `anyapi` | `index.ts`; https://api.anyapi.ai/v1 | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `apify` | `apify.ts` | outside current text-chat scope / not ported; current terms unknown |
| `apinex` | `apinex.ts` | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `apiverve` | `cloudinary-nyckel.ts` | outside current text-chat scope / not ported; current terms unknown |
| `bai` | `index.ts`; https://api.b.ai/v1 | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `bazaarlink` | `index.ts`; https://bazaarlink.ai/api/v1 | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `beatapi` | `beatapi.ts` | outside current text-chat scope / not ported; current terms unknown |
| `blaze` | `blaze.ts` | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `blockrun` | `blockrun.ts` | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `brave` | `brave.ts` | outside current text-chat scope / not ported; current terms unknown |
| `cartesia` | `voice-gateways.ts` | outside current text-chat scope / not ported; current terms unknown |
| `cerebras` | `index.ts`; https://api.cerebras.ai/v1 | official trial only; excluded |
| `cheapllm` | `index.ts`; https://cheapllm.shop/v1 | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `classifierdev` | `decision-only.ts` | outside current text-chat scope / not ported; current terms unknown |
| `clod` | `clod.ts` | outside current text-chat scope / not ported; current terms unknown |
| `cloudflare` | `cloudflare.ts` | conditional free neurons; native adapter not ported |
| `cloudinary` | `cloudinary-nyckel.ts` | outside current text-chat scope / not ported; current terms unknown |
| `cohere` | `cohere.ts` | official trial keys; excluded |
| `custom` | `openai-compat.ts` | generic/manual operator-supplied; no general free claim |
| `dreamprompting` | `dreamprompting.ts` | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `electronhub` | `electronhub.ts` | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `exa` | `exa.ts` | outside current text-chat scope / not ported; current terms unknown |
| `experiential` | `experiential.ts` | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `firecrawl` | `firecrawl.ts` | outside current text-chat scope / not ported; current terms unknown |
| `freeai` | `freeai.ts` | native or specialist adapter not ported; current terms unknown |
| `freeinference` | `freeinference.ts` | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `freemodel` | `freemodel.ts` | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `freetts` | `freetts.ts` | outside current text-chat scope / not ported; current terms unknown |
| `gizmo` | `gizmo.ts` | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `gonkabroker` | `gonkabroker.ts` | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `google` | `google.ts` | official key/project setup reviewed; free entitlement unknown |
| `groq` | `index.ts`; https://api.groq.com/openai/v1 | official list/free limits reviewed; plan eligibility unknown |
| `halx` | `decision-only.ts` | outside current text-chat scope / not ported; current terms unknown |
| `hfspaces` | `hfspaces.ts` | native or specialist adapter not ported; current terms unknown |
| `huggingface` | `index.ts`; https://router.huggingface.co/v1 | current official paid inference; excluded |
| `inferbase` | `inferbase.ts` | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `iteracompute` | `iteracompute.ts` | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `jamai` | `jamai.ts` | native or specialist adapter not ported; current terms unknown |
| `kado` | `daily-gateways.ts` | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `keenable` | `keenable.ts` | outside current text-chat scope / not ported; current terms unknown |
| `kenari` | `kenari.ts` | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `kilo` | `index.ts`; https://api.kilo.ai/api/gateway/v1 | implemented, live 482/8; one anonymous smoke inference passed |
| `kiosapi` | `kiosapi.ts` | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `linkup` | `linkup.ts` | outside current text-chat scope / not ported; current terms unknown |
| `llm7` | `index.ts`; https://api.llm7.io/v1 | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `llmkiwi` | `llmkiwi.ts` | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `llmtr` | `llmtr.ts` | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `longcat` | `index.ts`; https://api.longcat.chat/openai/v1 | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `lucidity` | `lucidity.ts` | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `meganova` | `daily-gateways.ts` | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `meldport` | `meldport.ts` | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `mistral` | `index.ts`; https://api.mistral.ai/v1 | official free API entitlement not established; excluded |
| `mixlayer` | `index.ts`; https://mixlayer.ai/v1 | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `modelscope` | `modelscope.ts` | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `modelscopeintl` | `modelscope.ts` | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `moondream` | `moondream.ts` | outside current text-chat scope / not ported; current terms unknown |
| `munito` | `daily-gateways.ts` | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `nabh` | `nabh.ts` | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `nagaai` | `nagaai.ts` | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `nara` | `index.ts`; https://router.bynara.id/v1 | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `navy` | `index.ts`; https://api.navy/v1 | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `novai` | `novai.ts` | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `numes` | `numes.ts` | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `nutrient` | `nutrient.ts` | outside current text-chat scope / not ported; current terms unknown |
| `nvidia` | `index.ts`; https://integrate.api.nvidia.com/v1 | official developer free endpoints; exact entitlement unknown |
| `nyckel` | `cloudinary-nyckel.ts` | outside current text-chat scope / not ported; current terms unknown |
| `ollama` | `index.ts`; https://ollama.com/v1 | official listing reviewed; pricing/eligibility unknown |
| `opencode` | `index.ts`; https://opencode.ai/zen/v1 | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `openrouter` | `index.ts`; https://openrouter.ai/api/v1 | implemented, live 489/12; key not tested |
| `orcarouter` | `index.ts`; https://api.orcarouter.ai/v1 | implemented, live 220/2; key not tested |
| `outcrawl` | `outcrawl.ts` | outside current text-chat scope / not ported; current terms unknown |
| `ovh` | `index.ts`; https://oai.endpoints.kepler.ai.cloud.ovh.net/v1 | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `parallel` | `parallel.ts` | outside current text-chat scope / not ported; current terms unknown |
| `pinecone` | `pinecone.ts` | outside current text-chat scope / not ported; current terms unknown |
| `plugsky` | `plugsky.ts` | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `pollinations` | `pollinations.ts` | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `powertokens` | `index.ts`; https://api.powertokens.ai/v1 | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `puter` | `puter.ts` | native or specialist adapter not ported; current terms unknown |
| `qianfan` | `index.ts`; https://qianfan.baidubce.com/v2 | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `radeon` | `index.ts`; https://developer.amd.com.cn/radeon/api/v1 | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `reka` | `index.ts`; https://api.reka.ai/v1 | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `replicavox` | `cloudinary-nyckel.ts` | outside current text-chat scope / not ported; current terms unknown |
| `requesty` | `index.ts`; https://router.requesty.ai/v1 | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `rime` | `rime.ts` | outside current text-chat scope / not ported; current terms unknown |
| `roboflow` | `roboflow.ts` | outside current text-chat scope / not ported; current terms unknown |
| `router9` | `router9.ts` | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `routeway` | `index.ts`; https://api.routeway.ai/v1 | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `sail` | `sail.ts` | native or specialist adapter not ported; current terms unknown |
| `sealion` | `index.ts`; https://api.sea-lion.ai/v1 | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `septor` | `septor.ts` | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `serpapi` | `serpapi.ts` | outside current text-chat scope / not ported; current terms unknown |
| `serpsearch` | `serpsearch.ts` | outside current text-chat scope / not ported; current terms unknown |
| `siliconflow` | `index.ts`; https://api.siliconflow.com/v1 | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `silvr` | `silvr.ts` | outside current text-chat scope / not ported; current terms unknown |
| `simplellm` | `simplellm.ts` | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `sixtydb` | `sixtydb.ts` | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `speechflow` | `speechflow.ts` | outside current text-chat scope / not ported; current terms unknown |
| `speechify` | `speechify.ts` | outside current text-chat scope / not ported; current terms unknown |
| `speka` | `speka.ts` | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `stackbilt` | `stackbilt.ts` | native or specialist adapter not ported; current terms unknown |
| `sttai` | `sttai.ts` | outside current text-chat scope / not ported; current terms unknown |
| `tanod` | `decision-only.ts` | outside current text-chat scope / not ported; current terms unknown |
| `tavily` | `tavily.ts` | outside current text-chat scope / not ported; current terms unknown |
| `tinyfish` | `tinyfish.ts` | outside current text-chat scope / not ported; current terms unknown |
| `tokenreply` | `index.ts`; https://api.tokenreply.com/v1 | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `toshiv` | `cloudinary-nyckel.ts` | outside current text-chat scope / not ported; current terms unknown |
| `typecast` | `voice-gateways.ts` | outside current text-chat scope / not ported; current terms unknown |
| `typhoon` | `typhoon.ts` | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `unorouter` | `index.ts`; https://api.unorouter.com/v1 | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `varosity` | `varosity.ts` | outside current text-chat scope / not ported; current terms unknown |
| `voidai` | `daily-gateways.ts` | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `volcengine` | `index.ts`; https://ark.cn-beijing.volces.com/api/v3 | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `waterfall` | `waterfall.ts` | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `xfyun` | `index.ts`; https://spark-api-open.xf-yun.com/v1 | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `xkiro` | `index.ts`; https://api.xkiro.com/v1 | generic candidate; terms/adapter quirks/complete list not verified; unknown |
| `zhipu` | `zhipu.ts` | official free Flash pricing reviewed; manual/compatible candidate |
| `zro` | `zro.ts` | generic candidate; terms/adapter quirks/complete list not verified; unknown |

SambaNova was mentioned as retired in the legacy documentation but is not registered in the inspected source. No current upstream terms check was performed for that historical type.

## Remaining audit work

1. Review every unknown registry row against current official API, pricing, egress terms, account authentication and list pagination; exclude non-chat protocols explicitly and update matrix with dates.
2. Add authenticated read-only discovery fixtures and account-level quota/eligibility adapters where public lists cannot establish free terms. Never run chargeable probes; operator must supply authorized free-only credentials.
3. Compare each configured provider’s complete live model list and explicit price metadata, including provider-specific pagination and retired/promotional rows, against its published source; document every exclusion.
4. Verify actual safe inference, context/tool capabilities, SSE and Responses protocol with an operator-approved free budget; keyless endpoint use must be opted in, especially where training/retention terms apply.
5. Implement migration from an actual saved legacy database/configuration if the user later provides it; do not infer secrets or migration success from this source-only archive.
