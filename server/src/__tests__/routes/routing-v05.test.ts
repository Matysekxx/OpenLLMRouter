import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import type { Express } from 'express';
import { createApp } from '../../app.js';
import { initDb, getDb } from '../../db/index.js';
import { encrypt } from '../../lib/crypto.js';
import { isReasoningModelId, setStrictFreeOnlyEnabled } from '../../services/router.js';
import { getActiveProfileId } from '../../services/profile-models.js';
import { mintDashboardToken } from '../helpers/auth.js';

async function api(app: Express, method: string, path: string, token: string, body?: unknown) {
  const server = app.listen(0, '127.0.0.1');
  if (!server.listening) await new Promise<void>(resolve => server.once('listening', () => resolve()));
  const addr = server.address() as { port: number };
  try {
    const res = await fetch(`http://127.0.0.1:${addr.port}${path}`, {
      method,
      headers: {
        Authorization: `Bearer ${token}`,
        ...(body !== undefined ? { 'Content-Type': 'application/json' } : {}),
      },
      body: body !== undefined ? JSON.stringify(body) : undefined,
    });
    return { status: res.status, body: await res.json() };
  } finally {
    server.close();
  }
}

function seedModel(platform: string, modelId: string, priority: number) {
  const db = getDb();
  db.prepare(`
    INSERT OR IGNORE INTO models (platform, model_id, display_name, intelligence_rank, speed_rank, enabled, endpoint_scope)
    VALUES (?, ?, ?, 1, 1, 1, '')
  `).run(platform, modelId, modelId);
  const { id } = db.prepare(`
    SELECT id FROM models WHERE platform = ? AND model_id = ? AND endpoint_scope = ''
  `).get(platform, modelId) as { id: number };
  db.prepare('INSERT OR REPLACE INTO fallback_config (model_db_id, priority, enabled) VALUES (?, ?, 1)').run(id, priority);
  const profileId = getActiveProfileId(db);
  if (profileId != null) {
    db.prepare('INSERT OR REPLACE INTO profile_models (profile_id, model_db_id, priority, enabled) VALUES (?, ?, ?, 1)').run(profileId, id, priority);
  }
}

describe('v0.5 Smart Routing Engine 2.0 routes and reasoning prioritization', () => {
  let app: Express;
  let dashToken: string;

  beforeEach(() => {
    vi.stubEnv('ENCRYPTION_KEY', 'c'.repeat(64));
    delete process.env.ROUTER_STRICT_FREE_ONLY;
    initDb(':memory:');
    getDb().prepare('DELETE FROM fallback_config').run();
    getDb().prepare('DELETE FROM profile_models').run();
    app = createApp();
    dashToken = mintDashboardToken();
  });

  afterEach(() => {
    getDb().close();
    vi.unstubAllEnvs();
  });

  it('detects reasoning model families accurately', () => {
    expect(isReasoningModelId('deepseek/deepseek-r1:free')).toBe(true);
    expect(isReasoningModelId('qwen/qwq-32b:free')).toBe(true);
    expect(isReasoningModelId('openai/o3-mini')).toBe(true);
    expect(isReasoningModelId('gemini-2.5-flash-thinking')).toBe(true);
    expect(isReasoningModelId('meta/llama-3.3-70b:free')).toBe(false);
    expect(isReasoningModelId('gpt-4o-mini')).toBe(false);
  });

  it('prioritizes reasoning models when requireReasoning=true and never leaks secrets in /api/fallback/explain', async () => {
    const { encrypted, iv, authTag } = encrypt('sk-super-secret-explain');
    getDb().prepare(`
      INSERT INTO api_keys (platform, label, encrypted_key, iv, auth_tag, status, enabled)
      VALUES ('openrouter', 'test', ?, ?, ?, 'healthy', 1)
    `).run(encrypted, iv, authTag);

    seedModel('openrouter', 'meta/llama-3.3-70b:free', 1);
    seedModel('openrouter', 'deepseek/deepseek-r1:free', 2);

    const normal = await api(app, 'POST', '/api/fallback/explain', dashToken, { estimatedTokens: 200 });
    expect(normal.status).toBe(200);
    expect(normal.body.selected.modelId).toBe('meta/llama-3.3-70b:free');
    expect(normal.body.selectionReason.gates.reasoning).toBe(false);
    expect(JSON.stringify(normal.body)).not.toContain('sk-super-secret-explain');

    const reasoning = await api(app, 'POST', '/api/fallback/explain', dashToken, {
      estimatedTokens: 200,
      requireReasoning: true,
    });
    expect(reasoning.status).toBe(200);
    expect(reasoning.body.selected.modelId).toBe('deepseek/deepseek-r1:free');
    expect(reasoning.body.selectionReason.gates.reasoning).toBe(true);
    expect(JSON.stringify(reasoning.body)).not.toContain('sk-super-secret-explain');
  });

  it('gets and persists strict-free-only toggle via /api/settings/strict-free-only', async () => {
    setStrictFreeOnlyEnabled(false);
    const initial = await api(app, 'GET', '/api/settings/strict-free-only', dashToken);
    expect(initial.status).toBe(200);
    expect(initial.body).toEqual({ enabled: false, envOverride: false });

    const invalid = await api(app, 'PUT', '/api/settings/strict-free-only', dashToken, { enabled: 'yes' });
    expect(invalid.status).toBe(400);

    const updated = await api(app, 'PUT', '/api/settings/strict-free-only', dashToken, { enabled: true });
    expect(updated.status).toBe(200);
    expect(updated.body).toEqual({ enabled: true, envOverride: false });

    const check = await api(app, 'GET', '/api/settings/strict-free-only', dashToken);
    expect(check.body).toEqual({ enabled: true, envOverride: false });
  });
});
