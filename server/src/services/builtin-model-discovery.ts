import { specialistTask } from './specialist-text.js';
import { isToolcallDecision } from '../lib/specialist-ids.js';
import type { Db } from '../db/types.js';
import type { Scheduler } from '../lib/scheduler.js';
import type { Platform } from '@openllmrouter/shared/types.js';
import { getProvider, getAllProviders } from '../providers/index.js';
import type { BaseProvider } from '../providers/base.js';
import { decrypt } from '../lib/crypto.js';
import { decryptProxyUrl } from '../lib/key-proxy.js';
import { withKeyProxy } from '../lib/proxy.js';
import { discoverProviderModels, isModelCatalogSource, type ModelCatalogSource, type DiscoveredModel } from './model-discovery.js';
import { acceptsVerifiedFreeModel } from './local-catalog.js';
import { clearCatalogModelTombstone, isCatalogModelTombstoned } from './model-state.js';
import { customModelSeed } from './custom-model-seed.js';
import { ensureModelInProfiles } from './profile-models.js';
import { customModelSyncFreePatterns, customModelSyncIntervalMs } from './custom-model-sync.js';

export function builtinDiscoveryPlatforms(): Platform[] {
  return getAllProviders().filter(p => p.platform !== 'custom' && isModelCatalogSource(p) && p.supportsChat !== false).map(p => p.platform);
}

/** `BUILTIN_MODEL_DISCOVERY`: 'manual' (default) keeps only the dashboard's
 *  Fetch models action, so nothing is registered without the operator picking
 *  it; 'auto' also discovers on key save, after a healthy check and on the
 *  custom-model sync cadence; 'off' disables both. Manual is the default
 *  so existing installations opt in before polling and registering new routes.
 *  Auto discovery accepts only explicit zero prices or trusted free aliases. */
export type BuiltinDiscoveryMode = 'auto' | 'manual' | 'off';

export function builtinDiscoveryMode(): BuiltinDiscoveryMode {
  const raw = process.env.BUILTIN_MODEL_DISCOVERY?.trim().toLowerCase();
  if (raw === 'auto' || raw === 'off') return raw;
  if (raw === '0' || raw === 'false' || raw === 'disabled') return 'off';
  return 'manual';
}

export type IneligibleReason = 'disabled' | 'not_allowlisted' | 'not_openai_compatible';

export interface DiscoveryEligibility {
  eligible: boolean;
  reason?: IneligibleReason;
  /** The registered adapter, when eligible. */
  provider?: BaseProvider & ModelCatalogSource;
}

/** Whether `platform` may fill its model list from its own /models. */
export function builtinDiscoveryEligibility(_db: Db, platform: string): DiscoveryEligibility {
  if (builtinDiscoveryMode() === 'off') return { eligible: false, reason: 'disabled' };
  if (platform === 'custom') {
    return { eligible: false, reason: 'not_allowlisted' };
  }
  const provider = getProvider(platform as Platform);
  if (!provider || !isModelCatalogSource(provider) || provider.supportsChat === false) return { eligible: false, reason: 'not_openai_compatible' };
  return { eligible: true, provider };
}

export function isBuiltinDiscoveryEligible(db: Db, platform: string): boolean {
  return builtinDiscoveryEligibility(db, platform).eligible;
}

/** A human sentence for an ineligible platform, for route errors. */
export function ineligibleMessage(platform: string, reason: IneligibleReason | undefined): string {
  switch (reason) {
    case 'disabled':
      return 'Model discovery for built-in providers is turned off (BUILTIN_MODEL_DISCOVERY=off).';
    default:
      return `${platform} does not have a supported built-in chat discovery adapter. Use a custom endpoint or register a model manually.`;
  }
}
interface KeyRow {
  id: number;
  platform: string;
  encrypted_key: string;
  iv: string;
  auth_tag: string;
  proxy_encrypted?: string | null;
  proxy_iv?: string | null;
  proxy_auth_tag?: string | null;
}

/** Fetch the platform's /models with one of its keys, through that key's own
 *  proxy (#590), exactly as the health check reaches it. */
export async function discoverBuiltinModels(
  provider: BaseProvider & ModelCatalogSource,
  key: KeyRow,
  apiKeyOverride?: string,
  allowUnverified = false,
  onPriceRejected?: (id: string) => void,
): Promise<DiscoveredModel[]> {
  const apiKey = apiKeyOverride?.trim() || decrypt(key.encrypted_key, key.iv, key.auth_tag);
  return withKeyProxy(decryptProxyUrl(key), () => discoverProviderModels(
    provider, apiKey, provider.modelsUrl.replace(/\/models\/?$/, ''),
    key.platform, allowUnverified, onPriceRejected,
  ));
}

/** Discovered model ids already present on this platform, in any provenance. */
export function registeredModelIds(db: Db, platform: string): Set<string> {
  return new Set(
    (db.prepare("SELECT model_id FROM models WHERE platform = ? AND endpoint_scope = ''").all(platform) as { model_id: string }[])
      .map(r => r.model_id),
  );
}

export interface DiscoveredEntry {
  modelId: string;
  contextWindow?: number;
  vision?: boolean;
  tools?: boolean;
}

export interface RegisterDiscoveredResult {
  created: string[];
  /** Already present (catalog, user or earlier discovery): left untouched. */
  existing: string[];
  /** Deleted by the operator and not lifted (automatic passes only). */
  tombstoned: string[];
}

/**
 * Insert discovered chat models for a built-in platform. INSERT-only: a row
 * that already exists for (platform, model_id) in the built-in scope is never
 * updated, so catalog rows, user rows and anything the operator tuned by hand
 * all win. `explicit` marks a pick the operator made in the dashboard, which
 * lifts a previous deletion, the way re-adding a custom model does (#926).
 */
export function registerDiscoveredModels(
  db: Db,
  platform: string,
  entries: DiscoveredEntry[],
  options: { explicit: boolean },
): RegisterDiscoveredResult {
  return db.transaction(() => {
    const result: RegisterDiscoveredResult = { created: [], existing: [], tombstoned: [] };
    const seed = customModelSeed(db);
    const exists = db.prepare("SELECT 1 FROM models WHERE platform = ? AND model_id = ? AND endpoint_scope = ''");
    const insert = db.prepare(`
      INSERT INTO models
        (platform, model_id, display_name, intelligence_rank, speed_rank, size_label,
         rpm_limit, rpd_limit, tpm_limit, tpd_limit, monthly_token_budget, context_window, enabled, key_id,
         supports_tools, supports_vision, source, endpoint_scope)
      VALUES (@platform, @modelId, @modelId, @intelligenceRank, @speedRank, @sizeLabel,
         NULL, NULL, NULL, NULL, '', @contextWindow, 1, NULL,
         @tools, @vision, @source, '')
      ON CONFLICT(platform, model_id, endpoint_scope) DO NOTHING
    `);
    const selectId = db.prepare("SELECT id FROM models WHERE platform = ? AND model_id = ? AND endpoint_scope = ''");
    const inChain = db.prepare('SELECT 1 FROM fallback_config WHERE model_db_id = ?');
    const maxPriority = db.prepare('SELECT COALESCE(MAX(priority), 0) AS m FROM fallback_config');
    const addToChain = db.prepare('INSERT INTO fallback_config (model_db_id, priority, enabled) VALUES (?, ?, 1)');

    for (const entry of entries) {
      if (exists.get(platform, entry.modelId)) {
        result.existing.push(entry.modelId);
        continue;
      }
      if (isCatalogModelTombstoned(db, 'chat', platform, entry.modelId)) {
        if (!options.explicit) {
          result.tombstoned.push(entry.modelId);
          continue;
        }
        clearCatalogModelTombstone(db, 'chat', platform, entry.modelId);
      }
      insert.run({
        platform,
        modelId: entry.modelId,
        intelligenceRank: seed.intelligenceRank,
        speedRank: seed.speedRank,
        sizeLabel: seed.sizeLabel,
        contextWindow: entry.contextWindow ?? null,
        vision: entry.vision ? 1 : 0,
        tools: entry.tools === false ? 0 : 1,
        source: 'discovered',
      });
      const row = selectId.get(platform, entry.modelId) as { id: number };
      if (!inChain.get(row.id)) {
        addToChain.run(row.id, (maxPriority.get() as { m: number }).m + 1);
      }
      ensureModelInProfiles(db, row.id);
      result.created.push(entry.modelId);
    }
    return result;
  })();
}

/** Glob match where `*` matches any run of chars (incl. empty). */
function patternMatches(pattern: string, id: string): boolean {
  const escaped = pattern.split('*').map(seg => seg.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'));
  return new RegExp(`^${escaped.join('.*')}$`).test(id);
}

/** Non-chat specialist/guard/classifier/translation models returned by some
 *  provider `/models` endpoints (e.g. NVIDIA NIM safety guards, PII extractors,
 *  deciders, translation-only models; Google deep-research / robotics). */
export function isNonChatSpecialistModel(id: string): boolean {
  const lower = id.toLowerCase();
  return /(?:^|[^a-z0-9])(nemoguard|safety-guard|gliner\d*|pii|decider|decision|riva-translate|deep-research|robotics|computer-use|video-detector|ising-calibration|antigravity)(?:$|[^a-z0-9])/.test(lower);
}

/**
 * Which discovered models an AUTOMATIC pass may register. Stricter than a
 * dashboard pick, because nobody looked at the list:
 *  - chat only: embedding, image, audio, transcription, video and non-chat
 *    specialist ids (guards, deciders, PII, translation) are skipped (#1051);
 *  - only verified free models (explicit $0, trusted free aliases, or
 *    documented free-tier developer endpoints) are accepted — never paid;
 *  - CUSTOM_MODEL_SYNC_FREE_PATTERNS, when set, applies here too (#746).
 */
export function autoRegistrable(models: DiscoveredModel[], platform?: string): { accepted: DiscoveredModel[]; nonChat: number; paid: number } {
  const freePatterns = customModelSyncFreePatterns();
  const accepted: DiscoveredModel[] = [];
  let nonChat = 0;
  let paid = 0;
  for (const model of models) {
    if (model.kind !== undefined || specialistTask(model.id, platform) || isToolcallDecision(platform, model.id) || isNonChatSpecialistModel(model.id)) { nonChat += 1; continue; }
    const allowed = platform ? acceptsVerifiedFreeModel(platform, model) : model.isFree === true;
    if (!allowed) { paid += 1; continue; }
    if (freePatterns.length > 0 && !freePatterns.some(p => patternMatches(p, model.id))) { paid += 1; continue; }
    accepted.push(model);
  }
  return { accepted, nonChat, paid };
}

export interface BuiltinDiscoveryResult {
  platforms: number;
  added: number;
  skipped: number;
  tombstoned: number;
  disabledStale: number;
  nonChatSkipped: number;
  paidSkipped: number;
  unpricedSkipped: number;
  unpricedPlatforms: string[];
  failures: Array<{ platform: string; error: string }>;
}

function usableKeys(db: Db, platform: string): KeyRow[] {
  return db.prepare(`
    SELECT id, platform, encrypted_key, iv, auth_tag, proxy_encrypted, proxy_iv, proxy_auth_tag
      FROM api_keys
     WHERE platform = ? AND enabled = 1 AND status != 'invalid'
     ORDER BY CASE status WHEN 'healthy' THEN 0 ELSE 1 END, id
  `).all(platform) as KeyRow[];
}

/**
 * One automatic discovery pass over every eligible platform that has a usable
 * key (or just `only`, when given). ADD-ONLY, like the custom-model sync: a
 * model that vanishes upstream is left for the health and retirement paths.
 */
export async function runBuiltinModelDiscovery(db: Db, only?: string, manualRefresh = false): Promise<BuiltinDiscoveryResult> {
  const result: BuiltinDiscoveryResult = {
    platforms: 0, added: 0, skipped: 0, tombstoned: 0, disabledStale: 0, nonChatSkipped: 0, paidSkipped: 0, unpricedSkipped: 0, unpricedPlatforms: [], failures: [],
  };
  if (builtinDiscoveryMode() === 'off' || (!manualRefresh && builtinDiscoveryMode() !== 'auto')) return result;

  const platforms = only ? [only] : builtinDiscoveryPlatforms();
  for (const platform of platforms) {
    const eligibility = builtinDiscoveryEligibility(db, platform);
    if (!eligibility.eligible || !eligibility.provider) continue;
    const keys = usableKeys(db, platform);
    if (keys.length === 0) continue;
    result.platforms += 1;
    try {
      const rejected = new Set<string>();
      // Include unpriced candidates for reporting, but never register them in
      // an automatic pass. The operator can review and confirm the free plan.
      const discovered = await discoverBuiltinModels(eligibility.provider, keys[0]!, undefined, true, id => rejected.add(id));
      if (!isBuiltinDiscoveryEligible(db, platform)) continue;
      // A fresh explicit nonzero/unreadable price is stronger than an old
      // free discovery. Preserve user/catalog rows, chain membership and stats;
      // never automatically turn the disabled row back on.
      const disable = db.prepare("UPDATE models SET enabled = 0 WHERE platform = ? AND model_id = ? AND source = 'discovered'");
      db.transaction(() => { for (const id of rejected) disable.run(platform, id); })();
      const { accepted, nonChat, paid } = autoRegistrable(discovered, platform);
      result.nonChatSkipped += nonChat;
      const unpriced = discovered.filter(m => m.freeEvidence === 'unverified' && !m.kind && !specialistTask(m.id, platform) && !isToolcallDecision(platform, m.id) && !isNonChatSpecialistModel(m.id)).length;
      result.unpricedSkipped += unpriced;
      if (unpriced > 0) result.unpricedPlatforms.push(platform);
      result.paidSkipped += paid + rejected.size - unpriced;
      const registered = registerDiscoveredModels(
        db,
        platform,
        accepted.map(m => ({ modelId: m.id, contextWindow: m.contextWindow, vision: m.vision, tools: m.tools })),
        { explicit: false },
      );
      // On manual refresh with a valid non-empty live free list, disable stale
      // catalog/discovered rows that are no longer in the provider's live free
      // roster (never touching user-created rows) and backfill missing context.
      if (manualRefresh && accepted.length > 0) {
        const liveIds = new Set(accepted.map(m => m.id));
        const liveCtx = new Map(accepted.filter(m => m.contextWindow && m.contextWindow > 0).map(m => [m.id, m.contextWindow!]));
        const existingRows = db.prepare(
          "SELECT id, model_id, enabled, context_window FROM models WHERE platform = ? AND endpoint_scope = '' AND source IN ('catalog', 'discovered')",
        ).all(platform) as Array<{ id: number; model_id: string; enabled: number; context_window: number | null }>;
        const disableRow = db.prepare('UPDATE models SET enabled = 0 WHERE id = ?');
        const setCtx = db.prepare('UPDATE models SET context_window = ? WHERE id = ? AND context_window IS NULL');
        db.transaction(() => {
          for (const row of existingRows) {
            if (row.enabled === 1 && !liveIds.has(row.model_id)) {
              disableRow.run(row.id);
              result.disabledStale += 1;
            } else if (row.context_window == null && liveCtx.has(row.model_id)) {
              setCtx.run(liveCtx.get(row.model_id)!, row.id);
            }
          }
        })();
      }
      result.added += registered.created.length;
      result.skipped += registered.existing.length;
      result.tombstoned += registered.tombstoned.length;
      if (registered.created.length > 0) {
        console.log(`[builtin-model-discovery] ${platform}: registered ${registered.created.length} discovered model(s)`);
      }
    } catch (err: any) {
      const message = err?.message ?? String(err);
      result.failures.push({ platform, error: message });
      console.error(`[builtin-model-discovery] ${platform}: ${message}`);
    }
  }
  return result;
}

// Event-driven passes (key saved, key checked healthy) for one platform. At
// most one in flight per platform, and a platform that already has models is
// left to the scheduled pass, so the 5-minute health cycle never turns into a
// 5-minute /models poll.
const inFlight = new Map<string, Promise<BuiltinDiscoveryResult>>();
const lastEventRunMs = new Map<string, number>();
const EVENT_MIN_GAP_MS = 60 * 60 * 1000;

export function triggerBuiltinModelDiscovery(
  db: Db,
  platform: string,
  reason: 'key_added' | 'healthy',
): Promise<BuiltinDiscoveryResult> | null {
  if (builtinDiscoveryMode() !== 'auto') return null;
  if (!isBuiltinDiscoveryEligible(db, platform)) return null;
  const pending = inFlight.get(platform);
  if (pending) return pending;
  if (reason === 'healthy') {
    const hasModels = db.prepare('SELECT 1 FROM models WHERE platform = ? LIMIT 1').get(platform);
    if (hasModels) return null;
    const last = lastEventRunMs.get(platform) ?? 0;
    if (Date.now() - last < EVENT_MIN_GAP_MS) return null;
  }
  lastEventRunMs.set(platform, Date.now());
  const run = runBuiltinModelDiscovery(db, platform)
    .catch((err: unknown): BuiltinDiscoveryResult => {
      console.error(`[builtin-model-discovery] ${platform}: ${(err as Error)?.message ?? err}`);
      return { platforms: 0, added: 0, skipped: 0, tombstoned: 0, disabledStale: 0, nonChatSkipped: 0, paidSkipped: 0, unpricedSkipped: 0, unpricedPlatforms: [], failures: [] };
    })
    .finally(() => inFlight.delete(platform));
  inFlight.set(platform, run);
  return run;
}

/** Test hook: forget event throttling between cases. */
export function resetBuiltinDiscoveryThrottle(): void {
  inFlight.clear();
  lastEventRunMs.clear();
}

/** Run the pass on the custom-model sync cadence (CUSTOM_MODEL_SYNC_INTERVAL_MS,
 *  daily by default; 0 disables both). */
export function startBuiltinModelDiscovery(db: Db, scheduler: Scheduler): (() => void) | null {
  const intervalMs = customModelSyncIntervalMs();
  if (intervalMs <= 0 || builtinDiscoveryMode() !== 'auto') return null;
  const stopInitial = scheduler.after(5000, () => { void runBuiltinModelDiscovery(db); });
  const stopPeriodic = scheduler.every(intervalMs, () => { void runBuiltinModelDiscovery(db); }, { name: 'builtin-model-discovery' });
  return () => { stopInitial(); stopPeriodic(); };
}
