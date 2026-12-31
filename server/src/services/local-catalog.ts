// These providers publish separate zero-cost aliases. Never treat a generic
// model id or a contradictory price as permission to spend an account balance.
const aliasRules: Record<string, { suffixes: string[]; prefixes?: string[]; exact?: string[] }> = {
  orcarouter: { suffixes: ['-free'], exact: ['orcarouter/free'] },
  unorouter: { suffixes: [':free'] },
  openrouter: { suffixes: [':free'], exact: ['openrouter/free'] },
  tokenharbor: { suffixes: [':free'] },
  mixlayer: { suffixes: ['-free'] },
  nagaai: { suffixes: [':free'] },
  numes: { suffixes: [':free'] },
  // Live Kilo catalog uses :free, -free (e.g. upstage/solar-mini-4-5-free),
  // kilo-auto/free, and openrouter/free.
  kilo: { suffixes: [':free', '-free'], exact: ['kilo-auto/free', 'openrouter/free'] },
  routeway: { suffixes: [':free'] },
  bazaarlink: { suffixes: [':free'], exact: ['auto:free'] },
  // Live xKiro catalog marks free models with :free (29/148 as of 2026-12-31).
  xkiro: { suffixes: [':free'] },
  // Blaze and APINex expose permanent free models with a `free/` prefix.
  blaze: { suffixes: [], prefixes: ['free/'] },
  apinex: { suffixes: [], prefixes: ['free/'] },
  // BeatAPI marks free models with a `-free` suffix.
  beatapi: { suffixes: ['-free'] },
};
export const freeAliasProviders = Object.keys(aliasRules);

export function requiresFreeAlias(platform: string): boolean {
  return freeAliasProviders.some(name => name === platform);
}

export function acceptsFreeAlias(platform: string, model: {
  id: string; isFree?: boolean; priceNote?: string;
}): boolean {
  if (model.isFree === false || (model.priceNote !== undefined && model.isFree !== true)) return false;
  // Leading `~` is used by OpenRouter/Kilo for floating free aliases (e.g. `~z-ai/glm-latest:free`).
  if (!/^[~a-zA-Z0-9][a-zA-Z0-9._:/-]*$/.test(model.id)) return false;
  const rule = requiresFreeAlias(platform) ? aliasRules[platform] : undefined;
  return !!rule && (
    rule.suffixes.some(suffix => model.id.endsWith(suffix))
    || (rule.prefixes?.some(prefix => model.id.startsWith(prefix)) ?? false)
    || (rule.exact?.includes(model.id) ?? false)
  );
}

/**
 * Documented Google AI Studio free-tier chat models (Gemma open models and
 * Gemini Flash / Flash-Lite text chat models). Paid-only Pro models, Gemini 4
 * previews, Lyria music, image/TTS/transcription, deep-research, robotics, and
 * computer-use routes are intentionally excluded from automatic free discovery.
 */
export function isGoogleFreeTierChatModel(id: string): boolean {
  const lower = id.trim().toLowerCase();
  if (/^gemma-[a-z0-9._-]+$/.test(lower)) return true;
  if (/^gemini-(?:\d+(?:\.\d+)?-)?flash(?:-lite)?(?:-(?:preview|latest))?$/.test(lower)) return true;
  return false;
}

/**
 * Providers whose documented developer/community endpoint serves free-tier
 * chat models without per-model pricing metadata on `/models`. Any explicit
 * nonzero or contradictory price still rejects the model.
 */
export function isFreePolicyModel(platform: string, model: {
  id: string; isFree?: boolean; priceNote?: string;
}): boolean {
  if (model.isFree === false || (model.priceNote !== undefined && model.isFree !== true)) return false;
  // AI Horde: volunteer-operated service with no monetary billing.
  if (platform === 'aihorde') return true;
  // OVHcloud AI Endpoints: anonymous keyless mode has no card or billing.
  if (platform === 'ovh') return true;
  // NVIDIA NIM (integrate.api.nvidia.com/v1): free developer prototyping API
  // with rate-limited free access and no credit-card billing.
  if (platform === 'nvidia') return true;
  // Google AI Studio: only documented free-tier Flash / Flash-Lite / Gemma chat
  // models are auto-accepted; Pro and specialist models stay excluded.
  if (platform === 'google') return isGoogleFreeTierChatModel(model.id);
  return false;
}

/** For generic providers, only explicit zero-cost metadata is evidence. */
export function acceptsVerifiedFreeModel(platform: string, model: { id: string; isFree?: boolean; priceNote?: string }): boolean {
  if (requiresFreeAlias(platform)) return acceptsFreeAlias(platform, model);
  if (isFreePolicyModel(platform, model)) return true;
  return model.isFree === true;
}

/** Strip only a known pricing suffix or prefix, never a checkpoint, size or quantization. */
export function freeCheckpointId(platform: string, id: string): string {
  const rule = requiresFreeAlias(platform) ? aliasRules[platform] : undefined;
  const suffix = rule?.suffixes.find(s => id.endsWith(s));
  if (suffix) return id.slice(0, -suffix.length);
  const prefix = rule?.prefixes?.find(p => id.startsWith(p));
  if (prefix) return id.slice(prefix.length);
  return id;
}

/** A native vendor's exact model identity, not a fuzzy display-name match. */
export function qualifiedCheckpointId(platform: string, id: string): string {
  const checkpoint = freeCheckpointId(platform, id);
  if (platform === 'google' && /^(?:gemini|gemma)-[A-Za-z0-9._-]+$/.test(checkpoint)) return `google/${checkpoint}`;
  if (platform === 'cohere' && /^command-[A-Za-z0-9._-]+$/.test(checkpoint)) return `cohere/${checkpoint}`;
  return checkpoint;
}

// Reuse existing model rows. Upgrades must preserve keys, overrides and fallback order.
export function localCatalogStatus(db: import('../db/types.js').Db) {
  const counts = db.prepare(`
    SELECT COUNT(*) AS models, COUNT(DISTINCT platform) AS providers,
           COUNT(CASE WHEN source = 'discovered' THEN 1 END) AS discovered
    FROM models WHERE enabled = 1
  `).get() as { models: number; providers: number; discovered: number };
  return {
    ...counts,
    appliedTier: 'local', appliedVersion: null, lastSyncMs: null, lastError: null,
  } as const;
}
