import { acceptsVerifiedFreeModel, isFreePolicyModel, requiresFreeAlias } from './local-catalog.js';

/** Hard cap on how many ids we hand back — a checkbox list, not a data dump. */
export const MAX_DISCOVERED_MODELS = 500;

/** Ids longer than this are certainly not model ids; skip rather than store. */
const MAX_MODEL_ID_LENGTH = 256;

/** What a discovered model IS, when it discernibly isn't a chat model (#1051).
 *  Absent means "chat as far as anyone can tell" — the field is emitted only
 *  when a non-chat kind is detected, so plain chat rows keep their shape. */
export type DiscoveredModelKind = 'embedding' | 'image' | 'audio' | 'transcription' | 'video';

export interface DiscoveredModel {
  id: string;
  ownedBy: string | null;
  /** Approximate context window in tokens when the upstream advertises one
   *  (OpenRouter's context_length, Ollama's ctx_len, max_model_len, ...). */
  contextWindow?: number;
  /** Human-readable price hint ("free", "$1.25/M in $2/M out") when the
   *  upstream ships one. Token prices are normalized to USD per MILLION
   *  tokens (#685); request/image charges retain their per-unit prices. */
  priceNote?: string;
  /** True when every price component the upstream advertises is zero, or it
   *  plainly says "free". Set only alongside priceNote, and the only thing the
   *  picker badges green — the note itself is never pattern-matched. */
  isFree?: boolean;
  freeEvidence?: 'provider-price' | 'provider-alias' | 'provider-policy' | 'unverified';
  /** True when the upstream advertises image input (modalities/vision). */
  vision?: boolean;
  /** Explicit function-tool support when advertised; absent is unknown. */
  tools?: boolean;
  /** Present only when the model is discernibly NOT a chat model (#1051). */
  kind?: DiscoveredModelKind;
}

// Envelope keys seen in the wild: OpenAI/most relays use `data`, Ollama and a
// few gateways use `models`, some wrap the list one level deeper.
const LIST_KEYS = ['data', 'models', 'result', 'results', 'items'] as const;
// Id aliases: `id` (OpenAI), `name`/`model` (Ollama), plus the snake/camel and
// slug spellings assorted relays ship.
const ID_KEYS = ['id', 'name', 'model', 'model_id', 'modelId', 'slug'] as const;
const OWNER_KEYS = ['owned_by', 'ownedBy', 'organization', 'owner', 'provider', 'publisher'] as const;
// Context-window spellings seen on OpenAI-style /models (OpenRouter), Ollama
// /api/tags (ctx_len), and assorted relays. Only present on some envelopes;
// absent means "unknown", which the picker renders as nothing.
const CONTEXT_KEYS = ['context_length', 'context_window', 'max_model_len', 'max_context_length', 'max_context_tokens', 'ctx_len', 'contextWindow'] as const;
// Price hint spellings: OpenRouter nests { prompt, completion }, others ship a
// plain string. Absent means "unknown price".
const PRICE_KEYS = ['price', 'pricing'] as const;
const VISION_KEYS = ['vision', 'supports_vision', 'supportsVision', 'image_input', 'multimodal'] as const;
// Modality spellings. OpenRouter keeps the real signal one level down, under
// `architecture`, as an ["text","image"] array AND as a "text+image->text"
// string; flatter relays put an array at the top level.
const MODALITY_KEYS = ['modalities', 'input_modalities', 'inputModalities', 'modality'] as const;
// A modality entry (or a substring of the modality string) that means images.
const VISION_MODALITIES = ['image', 'vision', 'image-input'] as const;
// #1051: some OpenAI-compatible upstreams (SiliconFlow among them) answer
// /v1/models with entries that carry an id and nothing else, so visionOf finds
// no signal at all and a VL model is indistinguishable from a chat one. These
// id markers are the last resort. They are matched per token (the id split on
// non-alphanumerics), never as a substring, so a relay that ships `vllm` in an
// id cannot read as `vl`.
const VISION_ID_MARKERS = ['llava', 'internvl', 'pixtral', 'moondream', 'cogvlm', 'vision'] as const;
// A price hint sits in a chip next to the model id, so a chatty relay must not
// be able to squeeze the id out of the row.
const MAX_PRICE_NOTE_LENGTH = 40;
// Below a cent per unit the figure can only be per-token (OpenRouter quotes
// "0.00000125"); at or above it the relay already quoted per million.
const PER_TOKEN_CEILING = 0.01;

export function asRecord(value: unknown): Record<string, unknown> | null {
  return value && typeof value === 'object' && !Array.isArray(value)
    ? (value as Record<string, unknown>)
    : null;
}

/** The model array inside whatever envelope this relay chose. Descends at most
 *  one nesting level ({ data: { models: [...] } }) before giving up. */
export function findModelArray(payload: unknown, depth = 0): unknown[] | null {
  if (Array.isArray(payload)) return payload;
  const record = asRecord(payload);
  if (!record) return null;
  for (const key of LIST_KEYS) {
    const value = record[key];
    if (Array.isArray(value)) return value;
    if (depth < 1 && asRecord(value)) {
      const nested = findModelArray(value, depth + 1);
      if (nested) return nested;
    }
  }
  return null;
}

function firstString(record: Record<string, unknown>, keys: readonly string[]): string | null {
  for (const key of keys) {
    const value = record[key];
    if (typeof value === 'string' && value.trim().length > 0) return value.trim();
  }
  return null;
}

function firstNumber(record: Record<string, unknown>, keys: readonly string[]): number | undefined {
  for (const key of keys) {
    const value = record[key];
    if (typeof value === 'number' && Number.isFinite(value) && value > 0) return value;
  }
  return undefined;
}

/** A finite nonnegative price, in the unit the upstream advertised. */
function priceValue(raw: unknown): number | null {
  if (typeof raw !== 'number' && typeof raw !== 'string') return null;
  if (typeof raw === 'string' && raw.trim().length === 0) return null;
  const value = Number(raw);
  if (!Number.isFinite(value) || value < 0) return null;
  // Number() can round a nonzero string to zero through underflow. Only an
  // explicit decimal zero is evidence of a free price component.
  if (value === 0 && typeof raw === 'string'
    && !/^[+-]?(?:0+(?:\.0*)?|\.0+)(?:e[+-]?\d+)?$/i.test(raw.trim())) return null;
  return value;
}

/** One price component in USD per MILLION tokens, or null when the upstream
 *  did not ship a usable figure. OpenRouter quotes strings ("0.00000125"),
 *  others quote numbers, and a few already quote per-million — so parse
 *  string-or-number and scale by magnitude rather than by source. */
function perMillionTokens(raw: unknown): number | null {
  const value = priceValue(raw);
  if (value === null) return null;
  return value > 0 && value < PER_TOKEN_CEILING ? value * 1_000_000 : value;
}

/** A tidy USD figure: at most four decimals, and no `1.2500000000000002`
 *  float noise from the per-token scaling. */
function formatUsd(value: number): string {
  return `$${Number(value.toFixed(4))}`;
}

function capNote(note: string): string {
  return note.length > MAX_PRICE_NOTE_LENGTH
    ? `${note.slice(0, MAX_PRICE_NOTE_LENGTH - 1).trimEnd()}…`
    : note;
}

const NESTED_PRICE_FIELDS = ['price_per_million_t', 'price', 'cost', 'amount'] as const;

/** Extract a numeric price from a scalar or a nested pricing descriptor object
 *  (e.g. Routeway's `{ unit: '1M tokens', price_per_million_t: 0 }`).
 *  Returns `{ value, alreadyPerMillion }` or null when absent/unparseable. */
function extractNestedPrice(raw: unknown): { value: number; alreadyPerMillion: boolean } | null {
  const scalar = priceValue(raw);
  if (scalar !== null) return { value: scalar, alreadyPerMillion: false };
  const obj = asRecord(raw);
  if (!obj) return null;
  for (const field of NESTED_PRICE_FIELDS) {
    if (field in obj) {
      const value = priceValue(obj[field]);
      if (value !== null) {
        const unit = typeof obj.unit === 'string' ? obj.unit.toLowerCase() : '';
        return {
          value,
          alreadyPerMillion: field === 'price_per_million_t' || unit.includes('1m'),
        };
      }
      return null;
    }
  }
  return null;
}

/** True only when a pricing entry (scalar, NagaAI `meters` array, or nested
 *  Routeway object such as `caching.read.price_per_million_t`) is explicitly zero. */
function isZeroPricingComponent(key: string, raw: unknown, depth = 0): boolean {
  if (depth > 3) return false;
  if (key === 'type' || key === 'unit' || key === 'currency') return typeof raw === 'string';
  if (key === 'meters') {
    if (!Array.isArray(raw) || raw.length === 0) return false;
    return raw.every(item => {
      const meter = asRecord(item);
      return !!meter && priceValue(meter.price) === 0;
    });
  }
  const scalar = priceValue(raw);
  if (scalar !== null) return scalar === 0;
  const obj = asRecord(raw);
  if (!obj) return false;
  const extracted = extractNestedPrice(obj);
  if (extracted !== null) return extracted.value === 0;
  // Nested containers like `caching: { read: { price_per_million_t: 0 } }`.
  const entries = Object.entries(obj).filter(([k]) => k !== 'unit' && k !== 'currency');
  return entries.length > 0 && entries.every(([k, v]) => isZeroPricingComponent(k, v, depth + 1));
}

function normalizedPerMillion(raw: unknown): number | null {
  const extracted = extractNestedPrice(raw);
  if (!extracted) return null;
  if (extracted.value === 0) return 0;
  return extracted.alreadyPerMillion ? extracted.value : perMillionTokens(extracted.value);
}

/** Price hint out of OpenRouter-style `pricing: { prompt, completion }`,
 *  Routeway nested `{ input: { price_per_million_t }, output: { ... } }`,
 *  NagaAI `{ prompt, completion, meters: [...] }`, or a plain `price: "free"`
 *  string, plus the free/not-free verdict the picker badges on. Anything
 *  unrecognizable is left alone — no chip at all. */
function priceHintOf(record: Record<string, unknown>): { note: string; isFree: boolean } | undefined {
  let hasFreePrice = false;
  let hasUnknownPrice = false;
  for (const key of PRICE_KEYS) {
    const value = record[key];
    if (typeof value === 'string') {
      const text = value.trim();
      if (text.length === 0) { hasUnknownPrice = true; continue; }
      // Only the literal word counts as free — never a pattern over the note,
      // which is how "$10/M in" ends up painted green.
      if (text.toLowerCase() === 'free') { hasFreePrice = true; continue; }
      return { note: capNote(text), isFree: false };
    }
    const pricing = asRecord(value);
    if (!pricing) {
      if (value !== undefined) hasUnknownPrice = true;
      continue;
    }
    const prompt = normalizedPerMillion(pricing.prompt ?? pricing.input);
    const completion = normalizedPerMillion(pricing.completion ?? pricing.output);
    const request = priceValue(pricing.request);
    const image = priceValue(pricing.image);
    const parts: string[] = [];
    if (prompt) parts.push(`${formatUsd(prompt)}/M in`);
    if (completion) parts.push(`${formatUsd(completion)}/M out`);
    // Request and image charges are per unit, never per million tokens.
    if (request) parts.push(`$${request}/request`);
    if (image) parts.push(`$${image}/image`);
    if (parts.length > 0) return { note: capNote(parts.join(' ')), isFree: false };

    // Missing or invalid token prices are unknown, not zero. Any additional
    // advertised component (including meters or nested caching prices) must
    // also be explicitly zero before claiming free.
    if (
      prompt === 0
      && completion === 0
      && Object.entries(pricing).every(([k, v]) => isZeroPricingComponent(k, v))
    ) {
      hasFreePrice = true;
    } else {
      hasUnknownPrice = true;
    }
  }
  return hasFreePrice && !hasUnknownPrice ? { note: 'free', isFree: true } : undefined;
}

/** Image input out of a modality array (["text", "image"]) or a modality
 *  string ("text+image->text", where only the input side counts). */
function modalityVision(record: Record<string, unknown>): boolean | undefined {
  for (const key of MODALITY_KEYS) {
    const value = record[key];
    if (Array.isArray(value)) {
      return value.some(m => (VISION_MODALITIES as readonly string[]).includes(String(m).toLowerCase()));
    }
    if (typeof value === 'string' && value.trim().length > 0) {
      const input = value.toLowerCase().split('->')[0];
      return VISION_MODALITIES.some(modality => input.includes(modality));
    }
  }
  return undefined;
}

/** Vision support: a boolean `vision`/`multimodal` flag, an OpenAI-style
 *  `modalities: ["text", "image"]`, or OpenRouter's `architecture` object one
 *  level down. Absent is "unknown" (no badge). */
function visionOf(record: Record<string, unknown>): boolean | undefined {
  for (const key of VISION_KEYS) {
    const value = record[key];
    if (typeof value === 'boolean') return value;
  }
  const top = modalityVision(record);
  if (top !== undefined) return top;
  const architecture = asRecord(record['architecture']);
  return architecture ? modalityVision(architecture) : undefined;
}

/** Vision read off the model id, for upstreams that advertise no modality
 *  metadata whatsoever (#1051). Returns true or undefined and never false: a
 *  missing marker is not evidence that a model lacks vision, and a false here
 *  would stamp `vision: false` onto every bare `{ id }` entry. */
function visionFromId(id: string): true | undefined {
  for (const token of id.toLowerCase().split(/[^a-z0-9]+/)) {
    // `vl`/`vlm` plus the version digits some ids carry (`vl2`), anchored to a
    // whole token so `vllm` and `vlab` stay out.
    if (/^vlm?\d*$/.test(token)) return true;
    if (VISION_ID_MARKERS.some(marker => token.includes(marker))) return true;
  }
  return undefined;
}

// #1051, the non-vision half: an upstream that answers with bare ids gives us
// no `object`/`type` to read (SiliconFlow ships none at all), so a diffusion,
// whisper or video model registers as a chat model and then 404s forever. The
// id is the only signal left. Same rules as VISION_ID_MARKERS: matched per
// token (the id split on non-alphanumerics), never as a raw substring, so
// `sdk`, `tootsie` or `pastta` can't smuggle a kind in. Chat is the default —
// classifyModelId returns undefined unless a marker is unambiguous, because a
// wrong "media" verdict makes a working chat model unreachable, which is worse
// than the status quo.
const KIND_ID_MARKERS: ReadonlyArray<readonly [DiscoveredModelKind, RegExp]> = [
  // Embedding first: "embedding" ids sometimes also carry family tokens.
  ['embedding', /^(?:nv)?embed(?:ding|qa)?s?$/],
  ['embedding', /^(bge|gte|e5|minilm|mpnet|text2vec|embeddinggemma)$/],
  // sentence-transformers' CLIP & NVIDIA nvclip rows; no chat model carries these.
  ['embedding', /^(?:nv)?clip$/],
  ['embedding', /^rerank(?:er|qa)?$/],
  // Speech-to-text families. `asr`/`stt` also appear glued to a brand token
  // ("XingChenASR"), which the per-token split never yields as a bare word.
  ['transcription', /^whisper$/],
  ['transcription', /^(asr|stt)$/],
  ['transcription', /asr$/],
  ['transcription', /stt$/],
  ['transcription', /^transcri(be|ption)$/],
  ['transcription', /^sensevoice(small|large)?$/],
  ['transcription', /^voxtral$/],
  // Text-to-speech families. `tts` is often glued to a brand ("IndexTTS2").
  ['audio', /^tts$/],
  ['audio', /tts\d*$/],
  ['audio', /^cosyvoice\d*$/],
  ['audio', /^(kokoro|chatterbox|csm|higgsaudio(v\d+)?|lyria)$/],
  // Video generation: Wan2.2's own tokens (`wan2`, `t2v`, `i2v`) plus ids that
  // simply say video (HunyuanVideo, LTX-Video, ...).
  ['video', /^wan\d*$/],
  ['video', /^[ti]2v$/],
  ['video', /video/],
  // Image generation: diffusion/SD/FLUX/DALL-E/Kolors families. `sd` only as a
  // whole token with optional xl/digits (sd3, sdxl, sd35) so `sdk` stays out.
  ['image', /^diffusion$/],
  ['image', /^sd(xl)?\d*$/],
  ['image', /^flux$/],
  ['image', /^dall-?e?\d*$/],
  ['image', /^dalle\d*$/],
  ['image', /^kolors$/],
  ['image', /^imagen\d*$/],
  ['image', /^photomaker(v\d+)?$/],
];

// Weaker evidence, tried only when no marker above matched ANY token of the id.
// First the bare `image` word (gpt-5-image-mini, agnes-image-2.7): it must not
// beat a `video` token later in the same id ("minimax-...-image-to-video").
// Then brand names with no modality word at all. A brand that ships both image
// and video models (Luma: Photon / Ray) is left out, and a modality word beats
// a brand ("kling-image-3" is an image model).
const KIND_ID_WORD_MARKERS: ReadonlyArray<readonly [DiscoveredModelKind, RegExp]> = [
  ['image', /^images?$/],
];
const KIND_ID_BRAND_MARKERS: ReadonlyArray<readonly [DiscoveredModelKind, RegExp]> = [
  ['video', /^kling\d*$/],
  ['video', /^seedance\d*$/],
  ['video', /^sora\d*$/],
  ['video', /^veo\d*$/],
  ['video', /^pika\d*$/],
  ['video', /^hailuo\d*$/],
  ['video', /^runway$/],
  ['video', /^ltx\d*$/],
  ['image', /^seedream\d*$/],
  ['image', /^midjourney$/],
  ['image', /^ideogram\d*$/],
  ['image', /^recraft\d*$/],
  ['image', /^bria$/],
  ['image', /^banana$/],
];
const KIND_ID_MARKER_TIERS = [KIND_ID_MARKERS, KIND_ID_WORD_MARKERS, KIND_ID_BRAND_MARKERS] as const;

// Upstream type metadata beats the id when it exists: a few relays ship a
// `type`/`task`/`object` per entry ("embedding", "text-to-image", ...). OpenAI's
// own `object: "model"` says nothing and maps to undefined here.
const KIND_METADATA_KEYS = ['type', 'task', 'object', 'model_type', 'modelType'] as const;
const KIND_METADATA_VALUES: ReadonlyArray<readonly [DiscoveredModelKind, RegExp]> = [
  ['embedding', /embedding/],
  ['transcription', /(speech-?to-?text|transcri|asr\b|\bstt\b)/],
  ['audio', /(text-?to-?speech|\btts\b|speech-?synthesis|^audio$)/],
  ['video', /video/],
  ['image', /(text-?to-?image|image-?generation|diffusion|^images?$)/],
];

/** The model's kind read off its id, for upstreams that advertise no usable
 *  type metadata (#1051). Returns a kind or undefined and never 'chat': absence
 *  of a marker is not evidence of anything, and chat stays the default. */
export function classifyModelId(id: string): DiscoveredModelKind | undefined {
  const tokens = id.toLowerCase().split(/[^a-z0-9]+/);
  for (const markers of KIND_ID_MARKER_TIERS) {
    for (const token of tokens) {
      for (const [kind, pattern] of markers) {
        if (pattern.test(token)) return kind;
      }
    }
  }
  return undefined;
}

/** A vision verdict keeps a model on chat unless its kind is one a chat model
 *  can never be. "LLaVA-NeXT-Video" is a chat model that watches video, and
 *  OpenRouter's gemini-*-image answers on /chat/completions, so vision still
 *  beats video and image (#1051). An embedding, speech-to-text or speech model
 *  that carries a VL token ("Qwen3-VL-Embedding-8B") can only 400 on chat. */
function kindDespiteVision(kind: DiscoveredModelKind | undefined, vision: boolean | undefined): DiscoveredModelKind | undefined {
  if (vision === true && (kind === 'video' || kind === 'image')) return undefined;
  return kind;
}

function kindFromMetadata(record: Record<string, unknown>): DiscoveredModelKind | undefined {
  for (const key of KIND_METADATA_KEYS) {
    const value = record[key];
    if (typeof value !== 'string') continue;
    const normalized = value.trim().toLowerCase();
    if (!normalized || normalized === 'model') continue;
    for (const [kind, pattern] of KIND_METADATA_VALUES) {
      if (pattern.test(normalized)) return kind;
    }
  }
  return undefined;
}

export function toDiscovered(entry: unknown): DiscoveredModel | null {
  if (typeof entry === 'string') {
    const id = entry.trim();
    if (!id) return null;
    const bare: DiscoveredModel = { id, ownedBy: null };
    const bareVision = visionFromId(id);
    if (bareVision !== undefined) bare.vision = bareVision;
    // An embedding/speech family outranks the VL token (`Qwen3-VL-Embedding-8B`);
    // see kindDespiteVision.
    const bareKind = kindDespiteVision(classifyModelId(id), bareVision);
    if (bareKind !== undefined) bare.kind = bareKind;
    return bare;
  }
  const record = asRecord(entry);
  if (!record) return null;
  const id = firstString(record, ID_KEYS);
  if (!id) return null;

  const model: DiscoveredModel = { id, ownedBy: firstString(record, OWNER_KEYS) };
  // Optional detail fields are only set when the upstream actually advertises
  // them, so a minimal `{ data: [{ id }] }` envelope keeps an identical shape.
  const contextWindow = firstNumber(record, CONTEXT_KEYS);
  if (contextWindow !== undefined) model.contextWindow = contextWindow;
  const price = priceHintOf(record);
  if (price !== undefined) {
    model.priceNote = price.note;
    model.isFree = price.isFree;
  }
  // `??` not `||`: an upstream that explicitly says false keeps saying false.
  const vision = visionOf(record) ?? visionFromId(id);
  if (vision !== undefined) model.vision = vision;
  for (const key of ['supports_tools', 'supportsTools', 'tool_calling']) {
    if (typeof record[key] === 'boolean') { model.tools = record[key] as boolean; break; }
  }
  if (model.tools === undefined && Array.isArray(record.supported_parameters)) {
    model.tools = record.supported_parameters.some(param => param === 'tools' || param === 'tool_choice');
  }
  // Metadata wins over the id. A VL model is a chat model that sees (#1051),
  // but an embedding/speech family that carries a VL token is not: see
  // kindDespiteVision.
  const kind = kindDespiteVision(kindFromMetadata(record) ?? classifyModelId(id), vision);
  if (kind !== undefined) model.kind = kind;
  return model;
}

/** Whether this payload carries a model list at all — the difference between
 *  an endpoint that genuinely serves nothing and one whose answer we can't
 *  read (an HTML error page, a login redirect, a bare error object). */
export function hasModelList(payload: unknown): boolean {
  return findModelArray(payload) !== null;
}

/**
 * Model ids out of any /models envelope we recognize, deduped, sorted and
 * capped. Returns an empty list for a payload with no list in it — the caller
 * decides whether that's an error worth surfacing.
 */
/** Native APIs return resource names or task lists rather than OpenAI ids. */
export function nativeCatalogEntry(entry: unknown, platform?: string): unknown {
  const record = asRecord(entry);
  if (platform === 'google') {
    if (!record || typeof record.name !== 'string' || !/^models\/[A-Za-z0-9._-]+$/.test(record.name)
      || !Array.isArray(record.supportedGenerationMethods) || !record.supportedGenerationMethods.includes('generateContent')) return null;
    return { ...record, id: record.name.slice(7), contextWindow: record.inputTokenLimit };
  }
  if (platform === 'cohere') {
    if (!record || record.is_deprecated === true || !Array.isArray(record.endpoints) || !record.endpoints.includes('chat')) return null;
    return record;
  }
  if (platform === 'cloudflare') {
    if (!record || typeof record.name !== 'string' || !/^@(?:cf|hf)\/[A-Za-z0-9._/-]+$/.test(record.name)
      || record.name.split('/').some(part => part === '..' || part === '.')) return null;
    const task = asRecord(record.task)?.name ?? record.task;
    if (typeof task !== 'string' || task.toLowerCase() !== 'text generation') return null;
    return { ...record, id: record.name };
  }
  if (platform === 'aihorde' || platform === 'moondream') {
    return typeof entry === 'string' ? { id: entry, supports_tools: false } : record ? { ...record, supports_tools: false } : null;
  }
  return entry;
}

export function parseModelCatalog(payload: unknown, freeAliasPlatform?: string, allowUnverified = false, onPriceRejected?: (id: string) => void): DiscoveredModel[] {
  const entries = findModelArray(payload);
  if (!entries) return [];

  const byId = new Map<string, DiscoveredModel>();
  const rejected = new Set<string>();
  for (const raw of entries) {
    const entry = nativeCatalogEntry(raw, freeAliasPlatform);
    const model = toDiscovered(entry);
    if (!model || model.id.length > MAX_MODEL_ID_LENGTH) continue;
    if (freeAliasPlatform) {
      // Filter before truncating the list. One conflicting price disqualifies
      // every occurrence of the id, regardless of provider response order.
      const record = asRecord(entry);
      const unparsed = record && PRICE_KEYS.some(k => k in record) && model.isFree !== true;
      const verified = acceptsVerifiedFreeModel(freeAliasPlatform, model);
      const unverified = !requiresFreeAlias(freeAliasPlatform) && model.priceNote === undefined && model.isFree === undefined && !unparsed;
      if (unparsed || (!verified && !(allowUnverified && unverified))) {
        if (unparsed || model.isFree === false || model.priceNote !== undefined) onPriceRejected?.(model.id);
        rejected.add(model.id);
        byId.delete(model.id);
      }
      if (rejected.has(model.id)) continue;
      model.freeEvidence = verified ? (model.isFree === true ? 'provider-price' : isFreePolicyModel(freeAliasPlatform, model) ? 'provider-policy' : 'provider-alias') : 'unverified';
    }
    if (!byId.has(model.id)) byId.set(model.id, model);
  }

  return [...byId.values()]
    .sort((a, b) => a.id.localeCompare(b.id))
    .slice(0, MAX_DISCOVERED_MODELS);
}
