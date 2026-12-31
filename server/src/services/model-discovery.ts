import { asRecord, findModelArray, parseModelCatalog, type DiscoveredModel } from './catalog-parser.js';
export { MAX_DISCOVERED_MODELS, classifyModelId, hasModelList, parseModelCatalog, type DiscoveredModel, type DiscoveredModelKind } from './catalog-parser.js';
import { OpenAICompatProvider } from '../providers/openai-compat.js';
import type { QuotaObservationContext } from './provider-quota.js';
import { isAbortLikeError } from '../lib/error-classify.js';
import type { ChatCompletionResponse, ChatMessage, ChatToolDefinition } from '@openllmrouter/shared/types.js';

// Shared transport for built-in providers and operator-configured endpoints.
// Bound the complete response before the picker or inventory processes it.

/** Hard cap on the catalog body we will read (#488, #1975). Raised default to
 *  10 MB to accommodate extensive local model listings (Ollama, vLLM, local gateways),
 *  configurable via CUSTOM_MODEL_CATALOG_MAX_MB. */
export const DEFAULT_MAX_CATALOG_BYTES = 10 * 1024 * 1024;
export const MAX_CATALOG_BYTES = DEFAULT_MAX_CATALOG_BYTES;

export function getMaxCatalogBytes(): number {
  const envVal = Number(process.env.CUSTOM_MODEL_CATALOG_MAX_MB);
  if (Number.isFinite(envVal) && envVal > 0) {
    return Math.max(1, Math.round(Math.min(envVal, 64) * 1024 * 1024));
  }
  return DEFAULT_MAX_CATALOG_BYTES;
}

/** Carries the HTTP status the route should answer with, so a relay's 401 stays
 *  a 401 and an unreachable box reads as a gateway problem. */
export class ModelDiscoveryError extends Error {
  readonly status: number;
  constructor(status: number, message: string) {
    super(message);
    this.name = 'ModelDiscoveryError';
    this.status = status;
  }
}

/**
 * Read a response body with a hard byte cap. A declared Content-Length over the
 * cap is refused without reading anything; otherwise the stream is abandoned
 * the moment it runs past the cap, so a base_url pointed at something that
 * never stops can't take the process with it.
 */
export async function readCappedBody(res: Response, maxBytes = getMaxCatalogBytes()): Promise<string> {
  const tooLarge = () => new ModelDiscoveryError(
    502, `The endpoint's model list is larger than ${Math.round(maxBytes / 1024)} KB — refusing to read it.`,
  );

  const declared = Number(res.headers?.get?.('content-length') ?? '');
  if (Number.isFinite(declared) && declared > maxBytes) throw tooLarge();

  const body = res.body as ReadableStream<Uint8Array> | null | undefined;
  if (!body || typeof body.getReader !== 'function') {
    const text = await res.text();
    if (Buffer.byteLength(text, 'utf8') > maxBytes) throw tooLarge();
    return text;
  }

  const reader = body.getReader();
  const chunks: Uint8Array[] = [];
  let total = 0;
  try {
    for (;;) {
      const { done, value } = await reader.read();
      if (done) break;
      if (!value) continue;
      total += value.byteLength;
      if (total > maxBytes) throw tooLarge();
      chunks.push(value);
    }
  } finally {
    await reader.cancel().catch(() => {});
  }
  return Buffer.concat(chunks.map(c => Buffer.from(c))).toString('utf8');
}

/** The provider's own error text, when it bothered to send one. */
function upstreamMessage(bodyText: string): string | null {
  try {
    const parsed = JSON.parse(bodyText) as Record<string, unknown>;
    const error = asRecord(parsed.error);
    const detail = [
      typeof error?.message === 'string' ? error.message : null,
      typeof parsed.message === 'string' ? parsed.message : null,
      typeof parsed.detail === 'string' ? parsed.detail : null,
      typeof parsed.error === 'string' ? parsed.error : null,
    ].find(value => typeof value === 'string' && value.trim().length > 0);
    return detail ? detail.trim().slice(0, 300) : null;
  } catch {
    return null;
  }
}

/**
 * Ask a custom OpenAI-compatible endpoint what it serves. Reuses the provider
 * adapter's own catalog fetch (auth header, proxy, timeout, quota bookkeeping)
 * rather than re-implementing an HTTP call here.
 */
export async function discoverEndpointModels(baseUrl: string, apiKey: string): Promise<DiscoveredModel[]> {
  const provider = new OpenAICompatProvider({
    platform: 'custom',
    name: 'Custom (OpenAI-compatible)',
    baseUrl,
    // Discovery is interactive — the operator is watching a spinner — so don't
    // inherit the 120s custom-provider chat timeout.
    timeoutMs: 30_000,
  });
  return discoverProviderModels(provider, apiKey, baseUrl);
}

/**
 * The shared half of discovery: GET `${provider}/models` through the adapter
 * and parse whatever envelope comes back. Built-in OpenAI-compatible platforms
 * (#1348) call this with their REGISTERED adapter, so the registry's base URL,
 * extra headers (User-Agent quirks) and auth scheme apply exactly as they do
 * for health checks. `label` only names the endpoint in error messages.
 */
/** Model discovery is a capability, not a restriction to OpenAI chat adapters. */
export interface ModelCatalogSource {
  readonly modelsUrl: string;
  fetchModelCatalog(apiKey: string, quotaContext?: QuotaObservationContext, pageToken?: string): Promise<Response>;
  nextModelCatalogPage?(payload: unknown, pageToken?: string): string | undefined;
}

export function isModelCatalogSource(value: unknown): value is ModelCatalogSource {
  const source = asRecord(value);
  return !!source && typeof source.modelsUrl === 'string' && source.modelsUrl.length > 0 && typeof source.fetchModelCatalog === 'function';
}

export async function discoverProviderModels(
  provider: ModelCatalogSource,
  apiKey: string,
  label: string,
  freeAliasPlatform?: string,
  allowUnverified = false,
  onPriceRejected?: (id: string) => void,
): Promise<DiscoveredModel[]> {
  const entries = await fetchCatalogEntries(provider, apiKey, label, freeAliasPlatform, 10);
  return parseModelCatalog(entries, freeAliasPlatform, allowUnverified, onPriceRejected);
}

/** Return a complete listing before filtering or committing any changes. */
export async function fetchCatalogEntries(
  provider: ModelCatalogSource,
  apiKey: string,
  label: string,
  platform?: string,
  maxPages = 100,
): Promise<unknown[]> {
  const entries: unknown[] = [];
  const seenTokens = new Set<string>();
  const maxBytes = getMaxCatalogBytes();
  let remainingBytes = maxBytes;
  const deadline = Date.now() + 120_000;
  let pageToken: string | undefined;
  for (let page = 0; page < maxPages; page++) {
    if (Date.now() >= deadline) throw new ModelDiscoveryError(502, 'Catalog pagination timed out.');
    let res: Response;
    try {
      res = pageToken === undefined ? await provider.fetchModelCatalog(apiKey) : await provider.fetchModelCatalog(apiKey, undefined, pageToken);
    } catch (err) {
      const reason = isAbortLikeError(err) ? 'timed out' : ((err as Error)?.message ?? 'unknown error');
      throw new ModelDiscoveryError(502, `Could not reach ${label}/models: ${reason}`);
    }
    const bodyText = await readCappedBody(res, remainingBytes);
    remainingBytes -= Buffer.byteLength(bodyText, 'utf8');
    if (!res.ok) {
      // JamAI may echo credentials in its error body. Never relay that text.
      const detail = platform === 'jamai' ? null : upstreamMessage(bodyText);
      if (res.status === 401 || res.status === 403) {
        throw new ModelDiscoveryError(401, `The endpoint rejected the key (HTTP ${res.status})${detail ? `: ${detail}` : ''}`);
      }
      throw new ModelDiscoveryError(502, `${label}/models returned HTTP ${res.status}${detail ? `: ${detail}` : ''}`);
    }
    let payload: unknown;
    try { payload = JSON.parse(bodyText); }
    catch { throw new ModelDiscoveryError(502, `${label}/models did not return a model list (response was not JSON).`); }
    // Free.ai returns a short OpenAI alias list alongside its full registry.
    const envelope = asRecord(payload);
    const pageEntries = platform === 'freeai' && Array.isArray(envelope?.models)
      ? envelope.models.concat(Array.isArray(envelope.data) ? envelope.data : [])
      : findModelArray(payload);
    if (!pageEntries || asRecord(payload)?.success === false) {
      throw new ModelDiscoveryError(502, `${label}/models did not return a model list in a format this gateway understands.`);
    }
    if (entries.length + pageEntries.length > 50000) throw new ModelDiscoveryError(502, 'Catalog exceeds 50,000 entries.');
    for (const entry of pageEntries) entries.push(entry);
    const nextToken = provider.nextModelCatalogPage?.(payload, pageToken);
    // Price conflicts must be checked across pages, not only within each page.
    if (!nextToken) {
      const info = asRecord(payload);
      if (info?.has_more === true || info?.next_page_token || info?.nextPageToken || info?.next_cursor || info?.next || info?.next_page || Number(info?.total_pages) > page + 1 || Number(info?.total) > entries.length) {
        throw new ModelDiscoveryError(502, 'Incomplete catalog pagination.');
      }
      return entries;
    }
    if (seenTokens.has(nextToken) || remainingBytes <= 0 || nextToken.length > 4096) {
      throw new ModelDiscoveryError(502, `${label}/models pagination did not complete safely.`);
    }
    seenTokens.add(nextToken);
    pageToken = nextToken;
  }
  throw new ModelDiscoveryError(502, `${label}/models pagination exceeded the supported page limit.`);
}

/** Output cap on the probe request. Exported so the test can assert the floor
 *  rather than a magic number. See the call site for why it is not 1 — and
 *  not 4 either: a reasoning model spends its first ~25 tokens thinking and
 *  answers a 4-token ping with an empty reply (#903 follow-up). 64 matches the
 *  background model probe (services/model-probe.ts). */
export const PROBE_MAX_TOKENS = 64;

/** Output cap on the reasoning capability probe. 16 used to be enough for
 *  "63", but a reasoning model burns that budget on hidden reasoning before
 *  any visible text, so "Probe now" reported a reasoning model as
 *  "reasoning: no" (#903 follow-up). Still a rounding error in cost. */
export const REASONING_PROBE_MAX_TOKENS = 256;

/** Result of a capability probe (#874, phase 1). The `ping` latency/sample
 *  fields are unchanged from the original probe; `reasoning` and `toolCalls`
 *  are OPTIONAL additions so a client reading only `{ modelId, latencyMs }`
 *  keeps working (backward compatible). A probe that answers `ping` but then
 *  errors on a capability probe leaves that capability undefined — the caller
 *  only writes `supports_tools` when `toolCalls === true`. */
export interface ProbeCapabilities {
  /** True when the reasoning probe's answer contained the expected token;
   *  false when it answered something else; undefined when the probe errored
   *  or timed out (unknown). */
  reasoning?: boolean;
  /** True when the tool probe returned `finish_reason: 'tool_calls'`; false
   *  when it finished some other way; undefined when the probe errored or
   *  timed out (unknown). */
  toolCalls?: boolean;
}

export interface ProbeEndpointModelResult extends ProbeCapabilities {
  modelId: string;
  latencyMs: number;
  inputTokens: number;
  outputTokens: number;
}

/**
 * Fire one minimal real chat request at a custom endpoint to measure latency
 * and confirm the key works end-to-end ("probe now", #685 follow-up). When the
 * caller already knows which model to probe (a model registered on this
 * endpoint — the one whose bandit stats the sample feeds), it passes
 * `preferredModelId` and the discovery round-trip is skipped entirely; only an
 * endpoint with nothing registered falls back to discovering a model id.
 *
 * Phase 1 (#874): after the `ping` latency probe succeeds, two extra probes
 * fire while the operator is still watching — a deterministic reasoning probe
 * and a tool-call probe. These are best-effort: a capability probe that errors
 * or times out simply leaves that capability flag unset, so a flaky relay can
 * still clear a cooldown and record a success sample from the `ping`. Only a
 * capability probe that returns positive evidence sets its flag.
 *
 * Returns the probed model id, the round-trip latency and the token counts so
 * the caller can write a stats row; throws ModelDiscoveryError with a clean
 * message on any failure (the caller must NOT record a sample then).
 */
export async function probeEndpointModel(
  baseUrl: string,
  apiKey: string,
  preferredModelId?: string | null,
): Promise<ProbeEndpointModelResult> {
  let modelId = preferredModelId?.trim() || null;
  if (!modelId) {
    const discovered = await discoverEndpointModels(baseUrl, apiKey);
    if (discovered.length === 0) {
      throw new ModelDiscoveryError(502, 'The endpoint returned no models to probe.');
    }
    modelId = discovered[0].id;
  }

  const provider = new OpenAICompatProvider({
    platform: 'custom',
    name: 'Custom (OpenAI-compatible)',
    baseUrl,
    // Interactive: the operator is watching, so a bounded timeout beats the
    // 120s custom-provider chat default.
    timeoutMs: 30_000,
  });

  const startedAt = Date.now();
  let response: ChatCompletionResponse;
  try {
    response = await provider.chatCompletion(
      apiKey,
      [{ role: 'user', content: 'ping' }],
      modelId,
      // Not 1: several relays enforce a floor above it and 400 the probe
      // outright ("max_tokens must be greater than 2" on b.ai's
      // deepseek-v4-flash, #903), so a probe that only wanted to measure
      // latency reported the endpoint as broken. 64 clears those floors and
      // the budget a reasoning model spends before any visible text, and
      // still costs a rounding error.
      { max_tokens: PROBE_MAX_TOKENS },
    );
  } catch (err) {
    const reason = isAbortLikeError(err) ? 'timed out' : ((err as Error)?.message ?? 'unknown error');
    throw new ModelDiscoveryError(502, `Probe request to ${modelId} failed: ${reason}`);
  }
  // Stop the clock HERE. `latencyMs` is the endpoint's per-request round trip
  // — it feeds the bandit's speed axis and the operator's toast — so it must
  // measure the ping alone. Reading it after the capability probes below would
  // report the sum of three round trips and make every probed endpoint look
  // roughly three times slower than it is.
  const latencyMs = Date.now() - startedAt;

  // Phase 1 (#874): the ping only proved the key works and the model answers.
  // Fire two extra best-effort probes — reasoning + tool calls — so the
  // operator gets a capability snapshot on the same "probe now" click. Neither
  // can fail the whole probe: the ping's success is the sample-of-record, and a
  // relay that 500s on tools but answers chat still gets its cooldown lifted.
  const capabilities = await probeModelCapabilities(provider, apiKey, modelId).catch(() => {
    // A capability probe that throws (timeout, non-OpenAI error, …) is not a
    // probe failure — the ping already succeeded. Swallow and leave flags unset.
    return {} as ProbeCapabilities;
  });

  return {
    modelId,
    latencyMs,
    inputTokens: response.usage?.prompt_tokens ?? 0,
    outputTokens: response.usage?.completion_tokens ?? 0,
    ...capabilities,
  };
}

// ── Capability probes (#874, phase 1) ─────────────────────────────────────
//
// Two focused probes run after the ping, while the operator is still watching
// the probe spinner. Neither writes a `requests` row — the ping is the
// sample-of-record — and neither can fail the probe: the ping already proved
// the key works, and a relay that 500s on tools but answers chat still deserves
// its cooldown lifted. Only POSITIVE evidence sets a flag (the "only write
// success samples" philosophy), so `supports_tools` is written back to the
// models row only when the tool probe returns `finish_reason: 'tool_calls'`.

/** A deterministic arithmetic probe: the answer is always 63, so a correct
 *  reply is strong evidence the model actually reasons (not that it echoed the
 *  prompt). The `63` substring check tolerates " 63" / "63." / "sixty-three"
 *  misspellings only insofar as the digits appear; we keep it deliberately
 *  loose because relays wrap answers in markdown/formats. */
const REASONING_PROBE_PROMPT = 'What is 9*7? Reply with just the number.';
const REASONING_PROBE_ANSWER_TOKEN = '63';

/** The tool probe's dummy function: an empty-parameter `get_weather`. We send
 *  `tool_choice: 'auto'` (not `'required'`) so the test is "does the model
 *  CHOOSE to call a tool when one is offered" — the same signal the router
 *  relies on when filtering tool-capable models. */
const TOOL_PROBE: ChatToolDefinition = {
  type: 'function',
  function: {
    name: 'get_weather',
    description: 'Get the current weather for a city.',
    parameters: {
      type: 'object',
      properties: {
        city: { type: 'string', description: 'The city to get weather for.' },
      },
      required: ['city'],
    },
  },
};

/**
 * Run the reasoning and tool-call capability probes against a model (#874,
 * phase 1). Best-effort: a probe that errors leaves its flag unset rather than
 * throwing — the caller treats "unset" as "unknown" and only writes
 * `supports_tools` on a positive `toolCalls`.
 *
 * Exposed separately so a future caller can run capability probes without the
 * ping (or reuse the probe set under a different transport). The current probe
 * chain calls this from `probeEndpointModel`.
 */
export async function probeModelCapabilities(
  provider: OpenAICompatProvider,
  apiKey: string,
  modelId: string,
): Promise<ProbeCapabilities> {
  // Reasoning probe: a deterministic arithmetic puzzle. A reply containing the
  // expected answer token is counted as "reasons". The budget
  // (REASONING_PROBE_MAX_TOKENS) leaves room for a reasoning model's hidden
  // thinking before it emits "63", so it is not cut off into a false "no".
  // `undefined` is the honest starting value: it means "we did not find out".
  // Only a completed probe may downgrade it to `false`.
  let reasoning: boolean | undefined;
  try {
    const reasoningMessages: ChatMessage[] = [
      { role: 'user', content: REASONING_PROBE_PROMPT },
    ];
    const reasoningRes = await provider.chatCompletion(apiKey, reasoningMessages, modelId, {
      max_tokens: REASONING_PROBE_MAX_TOKENS,
      temperature: 0,
    });
    const text = textOfCompletion(reasoningRes);
    reasoning = text.includes(REASONING_PROBE_ANSWER_TOKEN);
  } catch {
    // An error means "unknown", not "false" — leave it undefined so the caller
    // (and the UI) can tell "the model does not reason" apart from "the probe
    // never got an answer".
    reasoning = undefined;
  }

  // Tool probe: offer a dummy `get_weather` tool with `tool_choice: 'auto'` and
  // inspect `finish_reason`. A `tool_calls` finish is positive evidence the
  // model speaks the OpenAI tool-call protocol; anything else (stop, length,
  // content_filter, …) means "not via this protocol" and leaves the flag false.
  let toolCalls: boolean | undefined;
  try {
    const toolMessages: ChatMessage[] = [
      { role: 'user', content: 'What is the weather in Paris? Use the get_weather tool.' },
    ];
    const toolRes = await provider.chatCompletion(apiKey, toolMessages, modelId, {
      max_tokens: 64,
      temperature: 0,
      tools: [TOOL_PROBE],
      tool_choice: 'auto',
    });
    const finishReason = toolRes.choices?.[0]?.finish_reason;
    toolCalls = finishReason === 'tool_calls';
  } catch {
    // An error means "unknown", not "false" — see the reasoning probe above.
    toolCalls = undefined;
  }

  return { reasoning, toolCalls };
}

/** Pull the assistant's text content out of a chat completion response, robust
 *  to the choice/message/content nesting relays ship. Returns the empty string
 *  when there is no text content (e.g. a pure tool_calls response). */
function textOfCompletion(res: ChatCompletionResponse): string {
  const choice = res.choices?.[0];
  if (!choice) return '';
  const message = choice.message;
  if (!message) return '';
  const content = message.content;
  if (typeof content === 'string') return content;
  if (Array.isArray(content)) {
    return content
      .map(block => (typeof block === 'string' ? block : (block?.text ?? '')))
      .join('');
  }
  return '';
}
