import { afterEach, describe, expect, it, vi } from 'vitest';
import { getProvider } from '../../providers/index.js';
import { builtinDiscoveryPlatforms } from '../../services/builtin-model-discovery.js';
import { discoverProviderModels, isModelCatalogSource } from '../../services/model-discovery.js';
import type { Platform } from '@openllmrouter/shared/types.js';

const fakeKey = 'fixture-token';
const account = '0123456789abcdef0123456789abcdef';

function catalogProvider(platform: Platform) {
  const provider = getProvider(platform);
  if (!isModelCatalogSource(provider)) throw new Error(`Missing catalog adapter for ${platform}`);
  return provider;
}

afterEach(() => vi.restoreAllMocks());

describe('native built-in catalog adapters', () => {
  it('advertises native chat discovery but not search-only adapters', () => {
    expect(builtinDiscoveryPlatforms()).toEqual(expect.arrayContaining([
      'google', 'cohere', 'cloudflare', 'aihorde', 'aclide', 'jamai', 'moondream', 'sail',
    ]));
    expect(builtinDiscoveryPlatforms()).not.toContain('tavily');
    expect(builtinDiscoveryPlatforms()).not.toContain('puter');
  });

  it('uses Gemini header authentication and follows native pagination', async () => {
    const calls: URL[] = [];
    vi.spyOn(globalThis, 'fetch').mockImplementation(async (input, init) => {
      const url = new URL(String(input));
      calls.push(url);
      expect(url.origin).toBe('https://generativelanguage.googleapis.com');
      expect(url.pathname).toBe('/v1beta/models');
      expect(new Headers(init?.headers).get('x-goog-api-key')).toBe(fakeKey);
      expect(url.searchParams.has('key')).toBe(false);
      expect(init?.redirect).toBe('error');
      return Response.json({ models: [{ name: calls.length === 1 ? 'models/gemma-test' : 'models/gemini-test', supportedGenerationMethods: ['generateContent'], inputTokenLimit: 8192 }], ...(calls.length === 1 ? { nextPageToken: 'next' } : {}) });
    });
    const models = await discoverProviderModels(catalogProvider('google'), fakeKey, 'Google', 'google', true);
    expect(calls).toHaveLength(2);
    expect(calls[1]!.searchParams.get('pageToken')).toBe('next');
    expect(models.map(m => m.id).sort()).toEqual(['gemini-test', 'gemma-test']);
  });

  it('requests the full Cohere roster and filters the chat picker locally', async () => {
    vi.spyOn(globalThis, 'fetch').mockImplementation(async (input, init) => {
      const url = new URL(String(input));
      expect(url.origin + url.pathname).toBe('https://api.cohere.com/v1/models');
      expect(url.searchParams.has('endpoint')).toBe(false);
      expect(new Headers(init?.headers).get('authorization')).toBe(`Bearer ${fakeKey}`);
      return Response.json({ models: [{ name: 'command-test', endpoints: ['chat'], context_length: 4096 }, {name:'embed-test',endpoints:['embed']}] });
    });
    expect(await discoverProviderModels(catalogProvider('cohere'), fakeKey, 'Cohere', 'cohere', true)).toEqual([
      expect.objectContaining({ id: 'command-test', contextWindow: 4096 }),
    ]);
  });

  it('uses the Cloudflare account-specific roster and separate bearer', async () => {
    vi.spyOn(globalThis, 'fetch').mockImplementation(async (input, init) => {
      const url = new URL(String(input));
      expect(url.origin + url.pathname).toBe(`https://api.cloudflare.com/client/v4/accounts/${account}/ai/models/search`);
      expect(url.searchParams.has('task')).toBe(false);
      expect(new Headers(init?.headers).get('authorization')).toBe(`Bearer ${fakeKey}`);
      return Response.json({ success: true, result: [{ name: '@cf/vendor/test', task: { name: 'Text Generation' } }], result_info: { total_pages: 1 } });
    });
    expect(await discoverProviderModels(catalogProvider('cloudflare'), `${account}:${fakeKey}`, 'Cloudflare', 'cloudflare', true)).toEqual([
      expect.objectContaining({ id: '@cf/vendor/test' }),
    ]);
  });

  it('uses the official anonymous AI Horde key without a user credential', async () => {
    vi.spyOn(globalThis, 'fetch').mockImplementation(async (input, init) => {
      expect(String(input)).toBe('https://oai.aihorde.net/v1/models');
      expect(new Headers(init?.headers).get('authorization')).toBe('Bearer 0000000000');
      return Response.json({ data: [{ id: 'fixture-horde-model' }] });
    });
    expect(await discoverProviderModels(catalogProvider('aihorde'), 'no-key', 'AI Horde', 'aihorde')).toEqual([
      expect.objectContaining({ id: 'fixture-horde-model', freeEvidence: 'provider-policy', tools: false }),
    ]);
  });

  it.each([
    ['aclide', 'https://aclide.com/v1/models', fakeKey, fakeKey],
    ['jamai', 'https://api.jamaibase.com/api/v1/models', 'proj_fixture:jamai_pat_fixture', 'jamai_pat_fixture'],
    ['moondream', 'https://api.moondream.ai/v1/models', fakeKey, fakeKey],
    ['sail', 'https://api.sailresearch.com/v1/models', fakeKey, fakeKey],
  ] as const)('uses the existing %s native roster and credential format', async (platform, endpoint, credential, bearer) => {
    vi.spyOn(globalThis, 'fetch').mockImplementation(async (input, init) => {
      expect(String(input)).toBe(endpoint);
      const headers = new Headers(init?.headers);
      expect(headers.get('authorization')).toBe(`Bearer ${bearer}`);
      if (platform === 'jamai') expect(headers.get('x-project-id')).toBe('proj_fixture');
      expect(init?.redirect).toBe('error');
      return Response.json({ data: [{ id: 'fixture-chat-model' }] });
    });
    expect(await discoverProviderModels(catalogProvider(platform), credential, platform, platform, true)).toEqual([
      expect.objectContaining({ id: 'fixture-chat-model' }),
    ]);
  });

  it('never includes a JamAI echoed secret in a discovery error', async () => {
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(Response.json({ error: { message: 'Bearer jamai_pat_fixture' } }, { status: 401 }));
    await expect(discoverProviderModels(catalogProvider('jamai'), 'proj_fixture:jamai_pat_fixture', 'JamAI', 'jamai')).rejects.toThrow('The endpoint rejected the key (HTTP 401)');
    await expect(discoverProviderModels(catalogProvider('jamai'), 'proj_fixture:jamai_pat_fixture', 'JamAI', 'jamai')).rejects.not.toThrow('jamai_pat_fixture');
  });
});
