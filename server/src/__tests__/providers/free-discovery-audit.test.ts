import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import type { Express } from 'express';
import { createApp } from '../../app.js';
import { initDb, getDb } from '../../db/index.js';
import { getAllProviders, getProvider } from '../../providers/index.js';
import { FreeRouteProvider } from '../../providers/free-route.js';
import { acceptsVerifiedFreeModel, requiresFreeAlias } from '../../services/local-catalog.js';
import { isModelCatalogSource, parseModelCatalog } from '../../services/model-discovery.js';
import { specialistUrls } from '../../services/specialist-catalog.js';
import { SEARCH_PLATFORMS } from '../../lib/search-platforms.js';
import { mintDashboardToken } from '../helpers/auth.js';

async function postJson(app: Express, path: string, token: string, body: unknown) {
  const server = app.listen(0, '127.0.0.1');
  if (!server.listening) await new Promise<void>(resolve => server.once('listening', () => resolve()));
  const addr = server.address() as { port: number };
  try {
    const res = await fetch(`http://127.0.0.1:${addr.port}${path}`, {
      method: 'POST',
      headers: {
        Authorization: `Bearer ${token}`,
        'Content-Type': 'application/json',
      },
      body: JSON.stringify(body),
    });
    return { status: res.status, body: await res.json() };
  } finally {
    server.close();
  }
}

describe('Free-model discovery audit across all providers', () => {
  it('covers every registered FreeRouteProvider in aliasRules', () => {
    const freeRouteProviders = getAllProviders().filter(p => p instanceof FreeRouteProvider);
    expect(freeRouteProviders.length).toBeGreaterThanOrEqual(4);
    for (const p of freeRouteProviders) {
      expect(requiresFreeAlias(p.platform), p.platform).toBe(true);
    }
  });

  it('enforces alias rules for all 10 free-alias providers', () => {
    const cases: Array<{ platform: string; freeId: string; paidId: string }> = [
      { platform: 'openrouter', freeId: 'meta/llama-3.3-70b:free', paidId: 'meta/llama-3.3-70b' },
      { platform: 'orcarouter', freeId: 'meta/llama-3.3-70b-free', paidId: 'meta/llama-3.3-70b' },
      { platform: 'unorouter', freeId: 'meta/llama-3.3-70b:free', paidId: 'meta/llama-3.3-70b' },
      { platform: 'tokenharbor', freeId: 'llama-3.3-70b:free', paidId: 'llama-3.3-70b' },
      { platform: 'mixlayer', freeId: 'meta/llama-3.3-70b-free', paidId: 'meta/llama-3.3-70b' },
      { platform: 'nagaai', freeId: 'meta/llama-3.3-70b:free', paidId: 'meta/llama-3.3-70b' },
      { platform: 'numes', freeId: 'meta/llama-3.3-70b:free', paidId: 'meta/llama-3.3-70b' },
      { platform: 'kilo', freeId: 'meta/llama-3.3-70b:free', paidId: 'meta/llama-3.3-70b' },
      { platform: 'routeway', freeId: 'meta/llama-3.3-70b:free', paidId: 'meta/llama-3.3-70b' },
      { platform: 'bazaarlink', freeId: 'auto:free', paidId: 'deepseek/deepseek-v4-flash' },
      { platform: 'xkiro', freeId: 'openai/gpt-6-luna:free', paidId: 'openai/gpt-6-luna' },
      { platform: 'blaze', freeId: 'free/aion-2.0', paidId: 'aion-2.0' },
      { platform: 'apinex', freeId: 'free/deepseek-v4-flash', paidId: 'deepseek-v4-flash' },
      { platform: 'beatapi', freeId: 'deepseek-v4.1-flash-free', paidId: 'deepseek-v4.1-flash' },
    ];
    for (const { platform, freeId, paidId } of cases) {
      expect(requiresFreeAlias(platform), platform).toBe(true);
      expect(acceptsVerifiedFreeModel(platform, { id: freeId }), `${platform} accepts ${freeId}`).toBe(true);
      expect(acceptsVerifiedFreeModel(platform, { id: paidId }), `${platform} rejects ${paidId}`).toBe(false);
      expect(
        acceptsVerifiedFreeModel(platform, { id: freeId, isFree: false, priceNote: '$1/M in' }),
        `${platform} rejects explicit paid metadata on ${freeId}`,
      ).toBe(false);
    }
    // Live-probed Kilo and OpenRouter edge cases (leading `~`, `-free`, `kilo-auto/free`, `openrouter/free`).
    expect(acceptsVerifiedFreeModel('openrouter', { id: '~z-ai/glm-latest:free' })).toBe(true);
    expect(acceptsVerifiedFreeModel('kilo', { id: '~recursive/flint-latest:free' })).toBe(true);
    expect(acceptsVerifiedFreeModel('kilo', { id: 'upstage/solar-mini-4-5-free' })).toBe(true);
    expect(acceptsVerifiedFreeModel('kilo', { id: 'kilo-auto/free' })).toBe(true);
    expect(acceptsVerifiedFreeModel('kilo', { id: 'openrouter/free' })).toBe(true);
    // BazaarLink publishes `deepseek-flash-free` with nonzero pricing — must remain rejected.
    expect(acceptsVerifiedFreeModel('bazaarlink', { id: 'deepseek-flash-free', isFree: false, priceNote: '$0.2/M in' })).toBe(false);
  });

  it('points kilo modelsUrl at /api/gateway/models instead of /v1/models', () => {
    const kilo = getProvider('kilo');
    expect(kilo && isModelCatalogSource(kilo)).toBe(true);
    if (kilo && isModelCatalogSource(kilo)) {
      expect(kilo.modelsUrl).toBe('https://api.kilo.ai/api/gateway/models');
    }
  });

  it('accepts documented free-policy providers and rejects explicit paid metadata', () => {
    for (const platform of ['ovh', 'aihorde', 'nvidia']) {
      expect(acceptsVerifiedFreeModel(platform, { id: 'meta-llama/llama-3.3-70b' }), platform).toBe(true);
      expect(
        acceptsVerifiedFreeModel(platform, { id: 'meta-llama/llama-3.3-70b', isFree: false, priceNote: '$2/M' }),
        `${platform} rejects paid`,
      ).toBe(false);
    }
    expect(acceptsVerifiedFreeModel('google', { id: 'gemini-2.5-flash' })).toBe(true);
    expect(acceptsVerifiedFreeModel('google', { id: 'gemma-3-27b-it' })).toBe(true);
    expect(acceptsVerifiedFreeModel('google', { id: 'gemini-2.5-pro' })).toBe(false);
    expect(
      acceptsVerifiedFreeModel('google', { id: 'gemini-2.5-flash', isFree: false, priceNote: '$0.30/M' }),
    ).toBe(false);
  });

  it('parses live pricing shapes from routeway, nagaai, openrouter and kilo', () => {
    const routeway = parseModelCatalog({
      data: [
        {
          id: 'gemma-4-26b-a4b-it-luminous:free',
          pricing: {
            input: { unit: '1M tokens', price_per_million_t: 0 },
            output: { unit: '1M tokens', price_per_million_t: 0 },
            caching: { read: { unit: '1M tokens', price_per_million_t: 0 } },
          },
        },
        {
          id: 'gemma-4-26b-a4b-it-paid:free',
          pricing: {
            input: { unit: '1M tokens', price_per_million_t: 0.5 },
            output: { unit: '1M tokens', price_per_million_t: 0 },
          },
        },
      ],
    }, 'routeway');
    expect(routeway.map(m => ({ id: m.id, isFree: m.isFree }))).toEqual([
      { id: 'gemma-4-26b-a4b-it-luminous:free', isFree: true },
    ]);

    const nagaai = parseModelCatalog({
      data: [
        {
          id: 'z-ai/glm-5.3:free',
          pricing: {
            prompt: '0',
            completion: '0',
            meters: [
              { meter: 'input_token', unit: 'token', price: '0', conditions: {} },
              { meter: 'output_token', unit: 'token', price: '0', conditions: {} },
            ],
          },
        },
        {
          id: 'z-ai/glm-5.3-meter-paid:free',
          pricing: {
            prompt: '0',
            completion: '0',
            meters: [
              { meter: 'input_token', unit: 'token', price: '0.0001', conditions: {} },
            ],
          },
        },
      ],
    }, 'nagaai');
    expect(nagaai.map(m => ({ id: m.id, isFree: m.isFree }))).toEqual([
      { id: 'z-ai/glm-5.3:free', isFree: true },
    ]);

    const openrouter = parseModelCatalog({
      data: [
        { id: '~z-ai/glm-latest:free', pricing: { prompt: '0', completion: '0' } },
        { id: 'google/lyria-4', pricing: { prompt: '0', completion: '0', request: '0.1' } },
      ],
    }, 'openrouter');
    expect(openrouter.map(m => m.id)).toEqual(['~z-ai/glm-latest:free']);

    const kilo = parseModelCatalog({
      data: [
        { id: 'kilo-auto/free', pricing: { prompt: '0', completion: '0' } },
        { id: 'upstage/solar-mini-4-5-free', pricing: { prompt: '0', completion: '0' } },
        { id: '~recursive/flint-latest:free', pricing: { prompt: '0', completion: '0' } },
      ],
    }, 'kilo');
    expect(kilo.map(m => m.id)).toEqual([
      '~recursive/flint-latest:free',
      'kilo-auto/free',
      'upstage/solar-mini-4-5-free',
    ]);

    const electronhub = parseModelCatalog({
      data: [
        { id: 'gpt-5.6-luna-free', pricing: { type: 'per_million_tokens', input: 0, output: 0 } },
        { id: 'gpt-4o-mini', pricing: { type: 'per_million_tokens', input: 0.1, output: 0.4 } },
      ],
    }, 'electronhub');
    expect(electronhub.map(m => ({ id: m.id, isFree: m.isFree }))).toEqual([
      { id: 'gpt-5.6-luna-free', isFree: true },
    ]);

    const blaze = parseModelCatalog({
      data: [
        { id: 'free/aion-2.0' },
        { id: 'aion-2.0' },
      ],
    }, 'blaze');
    expect(blaze.map(m => m.id)).toEqual(['free/aion-2.0']);
  });

  it('accounts for all 136 registered providers (101 std + 9 specialist + 26 non-listing)', () => {
    const all = getAllProviders();
    const std = all.filter(p => isModelCatalogSource(p));
    const spec = all.filter(p => !isModelCatalogSource(p) && specialistUrls.has(p.platform));
    const nonListing = all.filter(p => !isModelCatalogSource(p) && !specialistUrls.has(p.platform));
    expect(all.length).toBe(136);
    expect(std.length).toBe(101);
    expect(spec.length).toBe(9);
    expect(nonListing.length).toBe(26);
    const searchNonListing = nonListing.filter(p => (SEARCH_PLATFORMS as readonly string[]).includes(p.platform));
    expect(searchNonListing.length).toBe(11);
    expect(nonListing.some(p => p.platform === 'stackbilt')).toBe(true);
  });
});

describe('POST /api/keys/test pre-save key validation', () => {
  let app: Express;
  let dashToken: string;

  beforeEach(() => {
    process.env.ENCRYPTION_KEY = '0'.repeat(64);
    initDb(':memory:');
    app = createApp();
    dashToken = mintDashboardToken();
  });

  afterEach(() => {
    getDb().close();
    vi.restoreAllMocks();
  });

  it('returns healthy, invalid, unverifiable and error without leaking secrets', async () => {
    const rime = await postJson(app, '/api/keys/test', dashToken, {
      platform: 'rime',
      apiKey: 'rime-super-secret',
    });
    expect(rime.status).toBe(200);
    expect(rime.body).toMatchObject({
      valid: null,
      status: 'unverifiable',
      supportsKeyValidation: false,
      error: null,
    });
    expect(JSON.stringify(rime.body)).not.toContain('rime-super-secret');

    const groq = getProvider('groq')!;
    const spy = vi.spyOn(groq, 'validateKey');

    spy.mockResolvedValueOnce(true);
    const ok = await postJson(app, '/api/keys/test', dashToken, {
      platform: 'groq',
      apiKey: 'gsk-valid-secret',
    });
    expect(ok.status).toBe(200);
    expect(ok.body).toMatchObject({ valid: true, status: 'healthy', supportsKeyValidation: true, error: null });
    expect(JSON.stringify(ok.body)).not.toContain('gsk-valid-secret');

    spy.mockResolvedValueOnce({ valid: false, error: 'Invalid API key' });
    const bad = await postJson(app, '/api/keys/test', dashToken, {
      platform: 'groq',
      apiKey: 'gsk-bad-secret',
    });
    expect(bad.status).toBe(200);
    expect(bad.body).toMatchObject({
      valid: false,
      status: 'invalid',
      supportsKeyValidation: true,
      error: 'Invalid API key',
    });
    expect(JSON.stringify(bad.body)).not.toContain('gsk-bad-secret');

    spy.mockRejectedValueOnce(new Error('Upstream returned 500'));
    const err = await postJson(app, '/api/keys/test', dashToken, {
      platform: 'groq',
      apiKey: 'gsk-err-secret',
    });
    expect(err.status).toBe(200);
    expect(err.body).toMatchObject({
      valid: null,
      status: 'error',
      supportsKeyValidation: true,
      error: 'Upstream returned 500',
    });
    expect(JSON.stringify(err.body)).not.toContain('gsk-err-secret');
  });
});
