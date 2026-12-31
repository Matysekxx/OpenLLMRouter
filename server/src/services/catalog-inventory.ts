import { spaceListings } from './media-hfspaces.js';
import { actorListings } from './media-apify.js';
import { cloudinaryListings } from './media.js';
import { clipListings } from './embeddings.js';
import { specialistKind, specialistUrls } from './specialist-catalog.js';
import { SEARCH_PLATFORMS } from '../lib/search-platforms.js';
import type { CatalogAccount, CatalogInventoryPage, CatalogListing, CatalogPrice as Price, CatalogProvider } from '@openllmrouter/shared/catalog.js';
import type { Db } from '../db/types.js';
import { getAllProviders } from '../providers/index.js';
import { isModelCatalogSource } from './model-discovery.js';
import { nativeCatalogEntry, toDiscovered, type DiscoveredModel } from './catalog-parser.js';
import { acceptsVerifiedFreeModel, qualifiedCheckpointId } from './local-catalog.js';

export type Candidate = DiscoveredModel & { resourceKind?: string; pricing: Price; reason: string | null };

function priceClass(platform: string, model: DiscoveredModel, raw: Record<string, unknown>): Price {
  const hint = String(raw.pricing_type ?? raw.plan ?? model.priceNote ?? '').trim().toLowerCase();
  if (typeof raw.price === 'number' && raw.price > 0) return 'paid';
  if (model.isFree === false && /\d/.test(model.priceNote ?? '')) return 'paid';
  if (/^(trial|free trial)$/.test(hint)) return 'trial';
  if (/^(freemium|free tier)$/.test(hint)) return 'freemium';
  if (model.isFree === false || hint === 'paid' || raw.is_free === false || raw.isFree === false) return 'paid';
  if (('pricing' in raw || 'price' in raw) && model.isFree !== true) return 'unknown';
  return acceptsVerifiedFreeModel(platform, model) ? 'verified_free' : 'unknown';
}

// Keep non-chat resources and unknown prices in the inventory, even when the
// native chat picker excludes them. Conflicting rows never grant free access.
export function inventoryCandidates(platform: string, entries: unknown[]): Candidate[] {
  const found = new Map<string, Candidate>();
  for (const raw of entries) {
    const native = nativeCatalogEntry(raw, platform);
    const record = raw && typeof raw === 'object' ? raw as Record<string, unknown> : {};
    const fallback = platform === 'google' && typeof record.name === 'string'
      ? { ...record, id: record.name.replace(/^models\//, '') }
      : platform === 'cloudflare' ? { ...record, id: record.name } : raw;
    const model = toDiscovered(platform === 'pinecone' ? { ...record, id: record.model }
      : platform === 'sttai' ? { ...record, id: record.slug } : native ?? fallback);
    const resourceKind = specialistKind(platform, record);
    if (!model || model.id.length > 256 || /\p{Cc}/u.test(model.id)) throw new Error('Malformed model listing');
    const pricing = priceClass(platform, model, record);
    const reason = record.available === false ? 'unavailable' : resourceKind ? 'non_chat' : !native ? 'unsupported_task' : model.kind ? 'non_chat' : pricing === 'verified_free' ? null : pricing;
    const previous = found.get(model.id);
    if (previous && (previous.pricing !== pricing || previous.reason !== reason)) {
      previous.pricing = previous.pricing === 'paid' || pricing === 'paid' ? 'paid' : 'unknown';
      previous.reason = 'conflicting_metadata';
    } else if (!previous) found.set(model.id, { ...model, resourceKind, pricing, reason });
  }
  return [...found.values()];
}

export function recordScan(db: Db, keyId: number, rows: Candidate[] | null, error: string | null) {
  const now = Date.now();
  db.transaction(() => {
    db.prepare(`INSERT INTO catalog_scans(key_id, attempted_ms, synced_ms, error) VALUES (?, ?, ?, ?)
      ON CONFLICT(key_id) DO UPDATE SET attempted_ms=excluded.attempted_ms,
      synced_ms=COALESCE(excluded.synced_ms,catalog_scans.synced_ms), error=excluded.error`)
      .run(keyId, now, rows ? now : null, error);
    if (!rows) return;
    db.prepare('UPDATE catalog_entries SET retired=1 WHERE key_id=? AND retired=0').run(keyId);
    const insert = db.prepare(`INSERT OR REPLACE INTO catalog_entries
      (key_id,model_id,kind,pricing,reason,context_window,vision,tools,last_seen_ms,retired)
      VALUES (?,?,?,?,?,?,?,?,?,0)`);
    for (const row of rows) insert.run(keyId, row.id, row.resourceKind ?? row.kind ?? (row.reason === 'unsupported_task' ? 'other' : 'chat'),
      row.pricing, row.reason, row.contextWindow ?? null, row.vision == null ? null : +row.vision,
      row.tools == null ? null : +row.tools, now);
  })();
}

export function inventoryDirectory(db: Db): CatalogProvider[] {
  const keys = db.prepare(`SELECT k.platform, k.id AS keyId,
    CASE WHEN k.platform='custom' THEN 'custom-' || MIN(k.id) OVER (PARTITION BY k.platform,rtrim(k.base_url,'/'))
      ELSE k.platform END AS endpointId, k.enabled, k.status, s.synced_ms AS syncedMs,
    s.attempted_ms AS attemptedMs, s.error, COUNT(e.model_id) AS models
    FROM api_keys k LEFT JOIN catalog_scans s ON k.id=s.key_id
    LEFT JOIN catalog_entries e ON e.key_id=k.id AND e.retired=0 GROUP BY k.id`).all() as
    Array<CatalogAccount & { platform: string }>;
  const providers = getAllProviders().map(p => ({
    platform: String(p.platform), name: p.name, listing: specialistUrls.has(p.platform) || isModelCatalogSource(p),
  }));

  for (const key of keys) if (!providers.some(p => p.platform === key.platform))
    providers.push({ platform: key.platform, name: key.platform, listing: false });
  return providers.map(p => ({ ...p, keys: keys.filter(k => k.platform === p.platform) }));
}

export function inventoryPage(db: Db, filter: { platform?: string; pricing?: string; q?: string; offset: number; keyId?: number }): CatalogInventoryPage {
  const pinned = getAllProviders().flatMap(p =>
    'localModelIds' in p && Array.isArray(p.localModelIds) ? p.localModelIds.map(id => [String(p.platform), id, 'chat']) : []);
  for (const [platform, items] of Object.entries({
    hfspaces: spaceListings(), apify: actorListings(), cloudinary: cloudinaryListings(), roboflow: clipListings(),
  })) for (const [id, kind] of items) pinned.push([platform, id, kind]);
  pinned.push(
    ['halx','THX-01','decision'], ['classifierdev','jev-latest','decision'],
    ...['clef','nimble','tev1'].map(id => ['aisense',id,'decision']),
    ['tanod','nli-deberta-v3-xsmall','decision'], ['apiverve','sentimentanalysis','decision'],
    ['speechflow','speechflow-asr','transcription'], ['toshiv','toshiv-v1','image'],
    ['freetts','neural-tts','audio'], ['rime','coda','audio'], ['rime','mistv3','audio'],
    ['rime','rime-stt','transcription'], ['speechify','simba-3.2','audio'],
    ...SEARCH_PLATFORMS.map(p => [p, `${p}-search`, 'search'] as [string, string, string]),
  );
  const query = `WITH inventory AS (
    SELECT k.platform, k.id AS keyId, e.model_id AS modelId, e.kind, e.pricing,
      CASE WHEN e.retired THEN 'retired' ELSE e.reason END AS reason,
      e.context_window AS contextWindow, e.vision, e.tools, e.last_seen_ms AS lastSeenMs
    FROM catalog_entries e JOIN api_keys k ON k.id=e.key_id
  ), local AS (
    SELECT platform, key_id, model_id, 'chat' AS kind, context_window, supports_vision, supports_tools FROM models
    UNION ALL SELECT platform,key_id,model_id,'embedding',NULL,NULL,NULL FROM embedding_models
    UNION ALL SELECT platform,key_id,model_id,modality,NULL,NULL,NULL FROM media_models
    UNION ALL SELECT json_extract(value,'$[0]'),NULL,json_extract(value,'$[1]'),json_extract(value,'$[2]'),NULL,NULL,NULL
    FROM json_each(@pinned) WHERE NOT EXISTS (
      SELECT 1 FROM models WHERE platform=json_extract(value,'$[0]') AND model_id=json_extract(value,'$[1]')
      UNION ALL SELECT 1 FROM media_models WHERE platform=json_extract(value,'$[0]') AND model_id=json_extract(value,'$[1]')
      UNION ALL SELECT 1 FROM embedding_models WHERE platform=json_extract(value,'$[0]') AND model_id=json_extract(value,'$[1]'))
  ), combined AS (
    SELECT * FROM inventory UNION ALL
    SELECT platform,key_id,model_id,kind,'unknown','local',context_window,supports_vision,supports_tools,NULL FROM local l
    WHERE NOT EXISTS (SELECT 1 FROM inventory i WHERE i.platform=l.platform AND i.modelId=l.model_id
      AND (l.key_id IS NULL OR i.keyId=l.key_id))
  ) SELECT *, COUNT(*) OVER() AS total FROM combined
    WHERE (@platform='' OR platform=@platform) AND (@pricing='' OR pricing=@pricing)
      AND (@keyId=0 OR keyId=@keyId) AND instr(lower(modelId),lower(@q))>0
    ORDER BY platform,modelId,keyId,kind LIMIT 50 OFFSET @offset`;
  const rows = db.prepare(query).all({ pinned: JSON.stringify(pinned), platform: '', pricing: '', q: '', keyId: 0, ...filter }) as
    Array<Omit<CatalogListing, 'checkpoint'> & { total: number }>;
  return { providers: inventoryDirectory(db), total: rows[0]?.total ?? 0,
    models: rows.map(({ total: _total, ...row }) => ({ ...row, checkpoint: qualifiedCheckpointId(row.platform, row.modelId) })) };
}
