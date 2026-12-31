import { specialistEntries, specialistUrls } from './specialist-catalog.js';
import { catalogFilter } from './catalog-filters.js';
import { assessProviderUrl } from '../lib/url-guard.js';
import { inventoryCandidates, recordScan, type Candidate } from './catalog-inventory.js';
import { specialistTask } from './specialist-text.js';
import { isToolcallDecision } from '../lib/specialist-ids.js';
import type { Db } from '../db/types.js';
import type { Scheduler } from '../lib/scheduler.js';
import type { Platform } from '@openllmrouter/shared/types.js';
import { getProvider, getAllProviders, resolveProvider } from '../providers/index.js';
import type { BaseProvider } from '../providers/base.js';
import { decrypt } from '../lib/crypto.js';
import { decryptProxyUrl } from '../lib/key-proxy.js';
import { withKeyProxy } from '../lib/proxy.js';
import { discoverProviderModels, fetchCatalogEntries, ModelDiscoveryError, isModelCatalogSource, type ModelCatalogSource, type DiscoveredModel } from './model-discovery.js';
import { acceptsVerifiedFreeModel } from './local-catalog.js';
import { overriddenFieldNames, clearCatalogModelTombstone, isCatalogModelTombstoned } from './model-state.js';
import { customModelSeed } from './custom-model-seed.js';
import { ensureModelInProfiles } from './profile-models.js';
import { customModelSyncFreePatterns, customModelSyncIntervalMs } from './custom-model-sync.js';

export function builtinDiscoveryPlatforms(): Platform[] {
  return getAllProviders().filter(p => p.platform !== 'custom' && isModelCatalogSource(p) && p.supportsChat !== false).map(p => p.platform);
}

/** Auto scans configured keys. Manual requires a dashboard refresh. */
export type BuiltinDiscoveryMode = 'auto' | 'manual' | 'off';

export function builtinDiscoveryMode(): BuiltinDiscoveryMode {
  const raw = process.env.BUILTIN_MODEL_DISCOVERY?.trim().toLowerCase();
  if (!raw) return 'auto';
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
  base_url?: string | null;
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
    const markAuto = db.prepare('INSERT OR IGNORE INTO catalog_auto_routes(model_db_id) VALUES (?)');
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
      if (!options.explicit) markAuto.run(row.id);
      if (!inChain.get(row.id)) {
        addToChain.run(row.id, (maxPriority.get() as { m: number }).m + 1);
      }
      ensureModelInProfiles(db, row.id);
      result.created.push(entry.modelId);
    }
    return result;
  })();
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
  const allowedByFilter = catalogFilter(platform ?? '', customModelSyncFreePatterns());
  const accepted: DiscoveredModel[] = [];
  let nonChat = 0;
  let paid = 0;
  for (const model of models) {
    if (model.kind !== undefined || specialistTask(model.id, platform) || isToolcallDecision(platform, model.id) || isNonChatSpecialistModel(model.id)) { nonChat += 1; continue; }
    const allowed = platform ? acceptsVerifiedFreeModel(platform, model) : model.isFree === true;
    if (!allowed) { paid += 1; continue; }
    if (!allowedByFilter(model.id)) { paid += 1; continue; }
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
    SELECT id, platform, base_url, encrypted_key, iv, auth_tag, proxy_encrypted, proxy_iv, proxy_auth_tag
      FROM api_keys
     WHERE platform = ? AND enabled = 1 AND status != 'invalid'
     ORDER BY CASE status WHEN 'healthy' THEN 0 ELSE 1 END, id
  `).all(platform) as KeyRow[];
}

async function scanPlatform(db: Db, platform: string, result: BuiltinDiscoveryResult) {
  const keys = usableKeys(db, platform);
  if (!keys.length) return;
  const adapter = getProvider(platform as Platform);
  const specialist = specialistUrls.has(platform);
  if (!specialist && platform !== 'custom' && !isModelCatalogSource(adapter)) return;
  result.platforms++;
  const live = new Map<string, Candidate>();
  const blocked = new Set<string>();
  let complete = true;
  const chat = !specialist && platform !== 'custom' && adapter?.supportsChat !== false;
  for (const key of keys) {
    try {
      if (platform === 'custom' && (!key.base_url || !(await assessProviderUrl(key.base_url)).allowed))
        throw new Error('Rejected endpoint');
      const provider = resolveProvider(platform as Platform, key.base_url);
      const secret = decrypt(key.encrypted_key, key.iv, key.auth_tag);
      const entries = await withKeyProxy(decryptProxyUrl(key), () => {
        if (specialist) return specialistEntries(platform, secret);
        if (!isModelCatalogSource(provider)) throw new Error('No catalog adapter');
        return fetchCatalogEntries(provider, secret, platform, platform);
      });
      const rows = inventoryCandidates(platform, entries);
      if (!db.prepare('SELECT 1 FROM api_keys WHERE id=? AND enabled=1 AND iv=? AND status != ?').get(key.id, key.iv, 'invalid')) {
        complete = false;
        continue;
      }
      const accepted = new Set(autoRegistrable(rows.filter(r => !r.reason), platform).accepted.map(m => m.id));
      for (const row of rows) {
        if (!row.reason && !chat) row.reason = platform === 'custom' ? 'custom_endpoint' : 'non_chat';
        if (!row.reason && !accepted.has(row.id)) row.reason = (specialistTask(row.id, platform) || isToolcallDecision(platform, row.id) || isNonChatSpecialistModel(row.id)) ? 'non_chat' : 'filtered';
        if (!row.reason && isCatalogModelTombstoned(db, 'chat', platform, row.id)) row.reason = 'removed_by_user';
        if (!row.reason) live.set(row.id, row);
        else {
          blocked.add(row.id);
          if (row.reason === 'removed_by_user') result.tombstoned++;
          else if (row.kind || row.reason === 'non_chat' || row.reason === 'unsupported_task') result.nonChatSkipped++;
          else if (row.pricing === 'unknown') {
            result.unpricedSkipped++;
            if (!result.unpricedPlatforms.includes(platform)) result.unpricedPlatforms.push(platform);
          } else result.paidSkipped++;
        }
      }
      recordScan(db, key.id, rows, null);
    } catch (error) {
      complete = false;
      const message = error instanceof ModelDiscoveryError && error.status === 401
        ? 'Provider rejected the key' : 'Catalog unavailable or incomplete';
      if (db.prepare('SELECT 1 FROM api_keys WHERE id=?').get(key.id)) recordScan(db, key.id, null, message);
      result.failures.push({ platform, error: message });
    }
  }
  if (!chat) return;
  for (const id of blocked) live.delete(id);
  db.transaction(() => {
    const registered = registerDiscoveredModels(db, platform, Array.from(live.values(), m => ({
      modelId: m.id, contextWindow: m.contextWindow, vision: m.vision, tools: m.tools,
    })), { explicit: false });
    result.added += registered.created.length;
    result.skipped += registered.existing.length;
    const existing = db.prepare(`SELECT m.id,m.model_id,m.enabled,o.overrides_json FROM models m
      JOIN catalog_auto_routes a ON a.model_db_id=m.id
      LEFT JOIN model_overrides o ON o.platform=m.platform AND o.model_id=m.model_id
      WHERE m.platform=? AND m.source='discovered' AND m.endpoint_scope=''`).all(platform) as
      Array<{ id: number; model_id: string; enabled: number; overrides_json: string | null }>;
    const disable = db.prepare('UPDATE models SET enabled=0 WHERE id=?');
    const update = db.prepare(`UPDATE models SET context_window=COALESCE(?,context_window),
      supports_tools=COALESCE(?,supports_tools),supports_vision=COALESCE(?,supports_vision) WHERE id=?`);
    for (const row of existing) {
      const current = live.get(row.model_id);
      if (!current) {
        if (row.enabled && (complete || blocked.has(row.model_id))) {
          disable.run(row.id);
          result.disabledStale++;
        }
        continue;
      }
      const overrides = overriddenFieldNames(row.overrides_json);
      update.run(overrides.includes('contextWindow') ? null : current.contextWindow ?? null,
        overrides.includes('supportsTools') || current.tools == null ? null : +current.tools,
        overrides.includes('supportsVision') || current.vision == null ? null : +current.vision, row.id);
    }
  })();
}

const scanning = new WeakMap<Db, Map<string, Promise<BuiltinDiscoveryResult>>>();

function emptyResult(): BuiltinDiscoveryResult {
  return { platforms: 0, added: 0, skipped: 0, tombstoned: 0, disabledStale: 0, nonChatSkipped: 0,
    paidSkipped: 0, unpricedSkipped: 0, unpricedPlatforms: [], failures: [] };
}

export async function runBuiltinModelDiscovery(db: Db, only?: string, manualRefresh = false): Promise<BuiltinDiscoveryResult> {
  const result = emptyResult();
  if (builtinDiscoveryMode() === 'off' || (!manualRefresh && builtinDiscoveryMode() !== 'auto')) return result;
  const queue = only ? [only] : getAllProviders().map(p => String(p.platform));
  const pending = scanning.get(db) ?? new Map<string, Promise<BuiltinDiscoveryResult>>();
  scanning.set(db, pending);
  async function worker() {
    while (queue.length) {
      const platform = queue.shift()!;
      let task = pending.get(platform);
      if (!task) {
        const part = emptyResult();
        task = scanPlatform(db, platform, part).then(() => part)
          .catch(() => { part.failures.push({ platform, error: 'Catalog synchronization failed' }); return part; })
          .finally(() => pending.delete(platform));
        pending.set(platform, task);
      }
      const part = await task;
      for (const field of ['platforms','added','skipped','tombstoned','disabledStale','nonChatSkipped','paidSkipped','unpricedSkipped'] as const)
        result[field] += part[field];
      result.unpricedPlatforms.push(...part.unpricedPlatforms);
      result.failures.push(...part.failures);
    }
  }
  await Promise.all(Array.from({ length: 4 }, worker));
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
  if (!specialistUrls.has(platform) && platform !== 'custom' && !isModelCatalogSource(getProvider(platform as Platform))) return null;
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
