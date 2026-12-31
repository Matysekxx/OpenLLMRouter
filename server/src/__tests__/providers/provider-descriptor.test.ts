import { describe, it, expect, beforeEach } from 'vitest';
import type { Express } from 'express';
import { createApp } from '../../app.js';
import { initDb, getDb } from '../../db/index.js';
import { encrypt } from '../../lib/crypto.js';
import { getAllProviders, getProviderDescriptor } from '../../providers/index.js';
import { isModelCatalogSource } from '../../services/model-discovery.js';
import { specialistUrls } from '../../services/specialist-catalog.js';
import { mintDashboardToken } from '../helpers/auth.js';

async function getJson(app: Express, path: string, token: string) {
  const server = app.listen(0, '127.0.0.1');
  if (!server.listening) await new Promise<void>(resolve => server.once('listening', () => resolve()));
  const addr = server.address() as { port: number };
  try {
    const res = await fetch(`http://127.0.0.1:${addr.port}${path}`, {
      headers: { Authorization: `Bearer ${token}` },
    });
    return { status: res.status, body: await res.json() };
  } finally {
    server.close();
  }
}

function insertKey(opts: {
  platform: string;
  secret: string;
  status: string;
  enabled?: number;
  lastError?: string | null;
  lastCheckedAt?: string | null;
}): number {
  const { encrypted, iv, authTag } = encrypt(opts.secret);
  return Number(getDb().prepare(`
    INSERT INTO api_keys (platform, label, encrypted_key, iv, auth_tag, status, enabled, last_health_error, last_checked_at)
    VALUES (?, '', ?, ?, ?, ?, ?, ?, ?)
  `).run(
    opts.platform,
    encrypted,
    iv,
    authTag,
    opts.status,
    opts.enabled ?? 1,
    opts.lastError ?? null,
    opts.lastCheckedAt ?? null,
  ).lastInsertRowid);
}

describe('Provider descriptors and GET /api/keys/providers health status', () => {
  let app: Express;
  let dashToken: string;

  beforeEach(() => {
    process.env.ENCRYPTION_KEY = '0'.repeat(64);
    initDb(':memory:');
    app = createApp();
    dashToken = mintDashboardToken();
  });

  it('returns a valid descriptor for every registered provider', () => {
    const providers = getAllProviders();
    expect(providers.length).toBeGreaterThan(0);
    for (const p of providers) {
      const desc = getProviderDescriptor(p);
      expect(desc.platform).toBe(p.platform);
      expect(typeof desc.name).toBe('string');
      expect(desc.apiBaseUrl === null || typeof desc.apiBaseUrl === 'string').toBe(true);
      expect(typeof desc.keyless).toBe('boolean');
      expect(typeof desc.supportsChat).toBe('boolean');
      expect(typeof desc.supportsKeyValidation).toBe('boolean');
      expect(typeof desc.supportsKeyPolling).toBe('boolean');
      expect(typeof desc.hasQuotaProbe).toBe('boolean');
      expect(desc.keyCheckUnavailableReason === null || typeof desc.keyCheckUnavailableReason === 'string').toBe(true);
      expect(desc.supportsModelListing).toBe(isModelCatalogSource(p) || specialistUrls.has(p.platform));
    }
  });

  it('aggregates provider status, lastError, lastCheckedAt and descriptor fields without leaking secrets', async () => {
    insertKey({
      platform: 'groq',
      secret: 'gsk-super-secret-healthy',
      status: 'healthy',
      lastCheckedAt: '2026-12-30T10:00:00.000Z',
    });

    insertKey({
      platform: 'cerebras',
      secret: 'cbs-secret-1',
      status: 'healthy',
      lastCheckedAt: '2026-12-30T09:00:00.000Z',
    });
    insertKey({
      platform: 'cerebras',
      secret: 'cbs-secret-2',
      status: 'error',
      lastError: 'Upstream returned 503',
      lastCheckedAt: '2026-12-30T11:00:00.000Z',
    });

    insertKey({
      platform: 'deepseek',
      secret: 'ds-secret-bad',
      status: 'invalid',
      lastError: 'Invalid API key',
      lastCheckedAt: '2026-12-30T12:00:00.000Z',
    });

    const scanKeyId = insertKey({
      platform: 'pinecone',
      secret: 'pc-secret-unknown',
      status: 'unknown',
      lastCheckedAt: null,
    });
    getDb().prepare(`
      INSERT INTO catalog_scans (key_id, attempted_ms, synced_ms, error)
      VALUES (?, 1700000000000, NULL, 'Catalog unavailable or incomplete')
    `).run(scanKeyId);

    const { status, body } = await getJson(app, '/api/keys/providers', dashToken);
    expect(status).toBe(200);
    const serialized = JSON.stringify(body);
    expect(serialized).not.toContain('gsk-super-secret-healthy');
    expect(serialized).not.toContain('cbs-secret-');
    expect(serialized).not.toContain('ds-secret-bad');
    expect(serialized).not.toContain('pc-secret-unknown');

    const byPlatform = new Map<string, any>(body.providers.map((p: any) => [p.platform, p]));

    expect(byPlatform.get('openai')).toMatchObject({
      status: 'unconfigured',
      lastError: null,
      lastCheckedAt: null,
      supportsKeyValidation: true,
      supportsModelListing: true,
    });
    expect(typeof byPlatform.get('openai').apiBaseUrl).toBe('string');

    expect(byPlatform.get('groq')).toMatchObject({
      status: 'healthy',
      lastError: null,
      lastCheckedAt: '2026-12-30T10:00:00.000Z',
      supportsKeyValidation: true,
      supportsModelListing: true,
    });

    expect(byPlatform.get('cerebras')).toMatchObject({
      status: 'degraded',
      lastError: 'Upstream returned 503',
      lastCheckedAt: '2026-12-30T11:00:00.000Z',
    });

    expect(byPlatform.get('deepseek')).toMatchObject({
      status: 'error',
      lastError: 'Invalid API key',
      lastCheckedAt: '2026-12-30T12:00:00.000Z',
    });

    expect(byPlatform.get('pinecone')).toMatchObject({
      status: 'unknown',
      lastError: 'Catalog unavailable or incomplete',
      supportsModelListing: true,
    });
  });
});
