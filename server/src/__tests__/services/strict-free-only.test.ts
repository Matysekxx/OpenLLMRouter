import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { initDb, getDb } from '../../db/index.js';
import { encrypt } from '../../lib/crypto.js';
import {
  isStrictFreeOnlyEnabled,
  setStrictFreeOnlyEnabled,
  routeRequest,
} from '../../services/router.js';
import { getActiveProfileId } from '../../services/profile-models.js';

function addKey(platform: string, secret: string): number {
  const { encrypted, iv, authTag } = encrypt(secret);
  return Number(getDb().prepare(`
    INSERT INTO api_keys (platform, label, encrypted_key, iv, auth_tag, status, enabled)
    VALUES (?, '', ?, ?, ?, 'healthy', 1)
  `).run(platform, encrypted, iv, authTag).lastInsertRowid);
}

function addModel(platform: string, modelId: string, priority: number): number {
  const db = getDb();
  db.prepare(`
    INSERT OR IGNORE INTO models (platform, model_id, display_name, intelligence_rank, speed_rank, enabled, endpoint_scope)
    VALUES (?, ?, ?, 1, 1, 1, '')
  `).run(platform, modelId, modelId);
  const { id } = db.prepare(`
    SELECT id FROM models WHERE platform = ? AND model_id = ? AND endpoint_scope = ''
  `).get(platform, modelId) as { id: number };
  db.prepare(`
    INSERT OR REPLACE INTO fallback_config (model_db_id, priority, enabled)
    VALUES (?, ?, 1)
  `).run(id, priority);
  const profileId = getActiveProfileId(db);
  if (profileId != null) {
    db.prepare(`
      INSERT OR REPLACE INTO profile_models (profile_id, model_db_id, priority, enabled)
      VALUES (?, ?, ?, 1)
    `).run(profileId, id, priority);
  }
  return id;
}

describe('Strict free-only routing mode (v0.5)', () => {
  beforeEach(() => {
    vi.stubEnv('ENCRYPTION_KEY', 'b'.repeat(64));
    delete process.env.ROUTER_STRICT_FREE_ONLY;
    initDb(':memory:');
    // Clear seeded fallback chain so the test controls candidates explicitly.
    getDb().prepare('DELETE FROM fallback_config').run();
    getDb().prepare('DELETE FROM profile_models').run();
  });

  afterEach(() => {
    getDb().close();
    vi.unstubAllEnvs();
  });

  it('defaults to off and honors both DB setting and env override', () => {
    expect(isStrictFreeOnlyEnabled()).toBe(false);
    setStrictFreeOnlyEnabled(true);
    expect(isStrictFreeOnlyEnabled()).toBe(true);
    vi.stubEnv('ROUTER_STRICT_FREE_ONLY', '0');
    expect(isStrictFreeOnlyEnabled()).toBe(false);
    vi.stubEnv('ROUTER_STRICT_FREE_ONLY', '1');
    setStrictFreeOnlyEnabled(false);
    expect(isStrictFreeOnlyEnabled()).toBe(true);
  });

  it('skips paid and unknown models and routes only to verified free models', () => {
    const paidKey = addKey('openrouter', 'or-paid-key');
    addModel('openrouter', 'openai/gpt-5', 1); // paid (no :free suffix)
    addModel('openrouter', 'meta/llama-3.3-70b:free', 2); // free alias

    const groqKey = addKey('groq', 'gsk-test-key');
    addModel('groq', 'llama-3.3-70b-versatile', 0); // unknown pricing unless catalog_entries says verified_free
    getDb().prepare(`
      INSERT INTO catalog_scans (key_id, attempted_ms, synced_ms, error)
      VALUES (?, 1700000000000, 1700000000000, NULL)
    `).run(groqKey);
    getDb().prepare(`
      INSERT INTO catalog_entries (key_id, model_id, kind, pricing, reason, last_seen_ms, retired)
      VALUES (?, 'llama-3.3-70b-versatile', 'chat', 'paid', 'paid', 1700000000000, 0)
    `).run(groqKey);

    setStrictFreeOnlyEnabled(true);
    const chosen = routeRequest(100);
    expect(chosen.platform).toBe('openrouter');
    expect(chosen.modelId).toBe('meta/llama-3.3-70b:free');
    expect(chosen.selectionReason).toMatchObject({
      trigger: 'strategy_score',
      strictFreeOnly: true,
      gates: { vision: false, tools: false, structured: false, estimatedTokens: 100 },
    });
    expect(chosen.selectionReason?.skippedCount).toBeGreaterThanOrEqual(2);
    expect(chosen.selectionReason?.summary).toContain('strictFreeOnly=true');

    // Explicit pin trigger is surfaced in selectionReason when strict free-only allows it.
    const pinned = routeRequest(100, undefined, chosen.modelDbId, false, false, undefined, undefined, false, undefined, 0, undefined, undefined, 'meta/llama-3.3-70b:free');
    expect(pinned.selectionReason?.trigger).toBe('explicit_pin');

    // Normal strategy selection with strict free-only disabled.
    setStrictFreeOnlyEnabled(false);
    const normal = routeRequest(100);
    expect(normal.selectionReason?.strictFreeOnly).toBe(false);
    expect(normal.selectionReason?.trigger).toBe('strategy_score');
    setStrictFreeOnlyEnabled(true);

    // Conflicting paid metadata in catalog_entries blocks even a :free alias.
    getDb().prepare(`
      INSERT INTO catalog_scans (key_id, attempted_ms, synced_ms, error)
      VALUES (?, 1700000000000, 1700000000000, NULL)
    `).run(paidKey);
    getDb().prepare(`
      INSERT INTO catalog_entries (key_id, model_id, kind, pricing, reason, last_seen_ms, retired)
      VALUES (?, 'meta/llama-3.3-70b:free', 'chat', 'paid', 'paid', 1700000000000, 0)
    `).run(paidKey);

    expect(() => routeRequest(100)).toThrow();
  });
});
