import { specialistUrls } from '../../services/specialist-catalog.js';
import { SEARCH_PLATFORMS } from '../../lib/search-platforms.js';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { getDb, initDb } from '../../db/index.js';
import { encrypt } from '../../lib/crypto.js';
import { getAllProviders } from '../../providers/index.js';
import { inventoryCandidates, inventoryPage } from '../../services/catalog-inventory.js';
import { registerDiscoveredModels, runBuiltinModelDiscovery } from '../../services/builtin-model-discovery.js';
import { isModelCatalogSource } from '../../services/model-discovery.js';

beforeEach(() => {
  vi.stubEnv('ENCRYPTION_KEY', 'a'.repeat(64));
  vi.stubEnv('BUILTIN_MODEL_DISCOVERY', 'auto');
  initDb(':memory:');
});
afterEach(() => {
  getDb().close();
  vi.unstubAllEnvs();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});
function key(platform: string, value: string, url: string | null = null) {
  const { encrypted, iv, authTag } = encrypt(value);
  return Number(getDb().prepare(`INSERT INTO api_keys(platform,label,encrypted_key,iv,auth_tag,status,enabled,base_url)
    VALUES (?,'',?,?,?,'healthy',1,?)`).run(platform, encrypted, iv, authTag, url).lastInsertRowid);
}
const page = (platform: string, offset = 0) => inventoryPage(getDb(), { platform, offset });
it('accounts for every registered adapter, including providers without listing support', () => {
  const directory = page('groq').providers;
  for (const p of getAllProviders()) expect(directory).toContainEqual(expect.objectContaining({
    platform: p.platform, listing: specialistUrls.has(p.platform) || isModelCatalogSource(p),
  }));
  console.log('Registered providers', getAllProviders().length, 'list-capable', getAllProviders().filter(isModelCatalogSource).length);
});
it('keeps all price classes, conflicting prices and native non-chat resources', () => {
  expect(inventoryCandidates('groq', ['free', 'freemium', 'trial', 'paid', undefined].map((price,i) => ({ id: 'm'+i, price })))
    .map(m => m.pricing)).toEqual(['verified_free','freemium','trial','paid','unknown']);
  expect(inventoryCandidates('google', [{ name:'models/embedding-1', supportedGenerationMethods:['embedContent'] }])[0])
    .toMatchObject({ id:'embedding-1', reason:'unsupported_task' });
  expect(inventoryCandidates('nvidia', [{id:'conflict'}, {id:'conflict',price:'paid'}])[0].reason).toBe('conflicting_metadata');
});
it('scans all keys and persists more than 500 results without auto-enabling paid models', async () => {
  const baseline = page('groq').total;
  const first = key('groq','secret-one');
  key('groq','secret-two');
  const fetch = vi.fn().mockResolvedValueOnce(Response.json({data:Array.from({length:601},(_,i)=>({id:'m'+i,price:'paid'}))}))
    .mockResolvedValueOnce(Response.json({data:[{id:'route',price:'free',context_length:2048}]}));
  vi.stubGlobal('fetch',fetch);
  const result = await runBuiltinModelDiscovery(getDb(),'groq');
  expect(result).toMatchObject({added:1,paidSkipped:601,failures:[]});
  expect(page('groq',600).total).toBe(baseline + 602);
  expect(inventoryPage(getDb(),{offset:0,pricing:'paid',keyId:first}).total).toBe(601);
  expect(JSON.stringify(page('groq'))).not.toContain('secret-');
  getDb().prepare('DELETE FROM api_keys WHERE id=?').run(first);
  expect(page('groq').total).toBe(baseline + 1);
});
it('updates metadata, keeps the previous snapshot on failure and retires only on success', async () => {
  key('groq','test');
  const fetch = vi.fn();
  vi.stubGlobal('fetch',fetch);
  for (const context_length of [1024,8192]) {
    fetch.mockResolvedValueOnce(Response.json({data:[{id:'fixture',price:'free',context_length}]}));
    await runBuiltinModelDiscovery(getDb(),'groq');
  }
  const route = () => getDb().prepare("SELECT enabled,context_window FROM models WHERE platform='groq' AND model_id='fixture'").get();
  expect(route()).toEqual({enabled:1,context_window:8192});
  fetch.mockResolvedValueOnce(Response.json({data:[],has_more:true}));
  expect((await runBuiltinModelDiscovery(getDb(),'groq')).failures).toHaveLength(1);
  expect(page('groq').models[0]).toMatchObject({reason:null});
  expect(route()).toMatchObject({enabled:1});
  fetch.mockResolvedValueOnce(Response.json({data:[]}));
  await runBuiltinModelDiscovery(getDb(),'groq');
  expect(page('groq').models[0]).toMatchObject({reason:'retired'});
  expect(route()).toMatchObject({enabled:0});
});
it('keeps identical model ids on different custom endpoints separate', async () => {
  key('custom','a','http://127.0.0.1:10101/v1');
  key('custom','b','http://127.0.0.1:10102/v1');
  vi.stubGlobal('fetch', vi.fn(async () => Response.json({data:[{id:'shared'}]})));
  await runBuiltinModelDiscovery(getDb(),'custom');
  const inventory = page('custom');
  expect(inventory.total).toBe(2);
  const accounts = inventory.providers.find(p => p.platform === 'custom')!.keys;
  expect(new Set(accounts.map(k => k.endpointId)).size).toBe(2);
  expect(JSON.stringify(inventory)).not.toContain('127.0.0.1');
});

it('follows opaque cursors on the same origin and applies provider filters after listing', async () => {
  key('groq','test');
  vi.stubEnv('CATALOG_FILTERS', JSON.stringify({groq:{include:['fixture*'],exclude:['*-preview']}}));
  const fetch = vi.fn()
    .mockResolvedValueOnce(Response.json({data:[{id:'fixture',price:'free'}],next_cursor:'https://elsewhere.invalid/'}))
    .mockResolvedValueOnce(Response.json({data:[{id:'fixture-preview',price:'free'}]}));
  vi.stubGlobal('fetch',fetch);
  const result = await runBuiltinModelDiscovery(getDb(),'groq');
  expect(result.added).toBe(1);
  const next = new URL(fetch.mock.calls[1][0]);
  expect(next.origin).toBe(new URL(fetch.mock.calls[0][0]).origin);
  expect(next.searchParams.get('cursor')).toBe('https://elsewhere.invalid/');
  expect(inventoryPage(getDb(),{offset:0,platform:'groq',q:'fixture-preview'}).models[0]).toMatchObject({reason:'filtered'});
});

it('scans every connected listing adapter, including non-chat providers', async () => {
  const sources = getAllProviders().filter(p => p.platform !== 'custom' && isModelCatalogSource(p));
  const spies = sources.map(p => {
    key(p.platform,'fake-key');
    if (!isModelCatalogSource(p)) throw new Error('Missing adapter');
    return vi.spyOn(p,'fetchModelCatalog').mockImplementation(async () => Response.json({
      data: [{ id:'catalog-fixture', name:'catalog-fixture', price:'paid' }],
    }));
  });
  key('custom','fake-key','http://127.0.0.1:10101/v1');
  const fetch = vi.fn(async () => Response.json({data:[{id:'catalog-fixture',price:'paid'}]}));
  vi.stubGlobal('fetch',fetch);
  const result = await runBuiltinModelDiscovery(getDb());
  expect(fetch).toHaveBeenCalledOnce();
  expect(result.failures).toEqual([]);
  expect(result.platforms).toBe(sources.length + 1);
  for (const spy of spies) expect(spy).toHaveBeenCalledOnce();
  expect(inventoryPage(getDb(),{offset:0,q:'catalog-fixture'}).total).toBe(sources.length + 1);
  expect(result.added).toBe(0);
});

it('preserves explicitly registered routes when the upstream returns an empty list', async () => {
  key('groq','test');
  registerDiscoveredModels(getDb(),'groq',[{modelId:'manual-route'}],{explicit:true});
  vi.stubGlobal('fetch',vi.fn(async () => Response.json({data:[]})));
  await runBuiltinModelDiscovery(getDb(),'groq');
  expect(getDb().prepare("SELECT enabled FROM models WHERE model_id='manual-route'").get()).toEqual({enabled:1});
});

it('scans all specialist resources without adding chat routes or sending keys to public lists', async () => {
  const fixtures: Record<string, unknown> = {
    puter: {models:[{id:'p'}]}, varosity:{data:[{id:'v',kind:'video'}]},
    freeai:{total:2,data:[{id:'alias'}],models:[{id:'a'},{id:'b'}]},
    replicavox:{data:[{id:'r'}]}, sttai:{models:[{slug:'stt'}]},
    pinecone:{models:[{model:'rank',type:'rerank'}]},
    typecast:[{models:['voice-model',{model:'voice-model'}]}],
    cartesia:{data:[{id:'ink',capability:'stt'}]}, nyckel:[{id:'function-id'}],
  };
  for (const [platform,url] of specialistUrls) {
    const id = key(platform,platform === 'nyckel' ? 'client:secret:abc' : 'private-key');
    const fetch = vi.fn(async (input: string, init: RequestInit) => {
      if (input.endsWith('/connect/token')) return Response.json({access_token:'access'});
      expect(input.startsWith(url)).toBe(true);
      expect(init.redirect).toBe('error');
      if (!['typecast','cartesia','nyckel'].includes(platform)) expect(JSON.stringify(init.headers)).not.toContain('private-key');
      return Response.json(fixtures[platform]);
    });
    vi.stubGlobal('fetch',fetch);
    const result = await runBuiltinModelDiscovery(getDb(),platform);
    expect(result,platform).toMatchObject({platforms:1,added:0,failures:[]});
    const rows = inventoryPage(getDb(),{offset:0,keyId:id});
    expect(rows.total,platform).toBe(platform === 'freeai' ? 3 : 1);
    expect(rows.models.every(m => m.reason !== null)).toBe(true);
  }
});
it('shows locally supported specialist IDs without credentials', () => {
  for (const platform of ['hfspaces','apify','cloudinary','roboflow','rime','aisense','halx','tanod','classifierdev','speechflow','speechify','freetts','toshiv','apiverve',...SEARCH_PLATFORMS])
    expect(page(platform).total,platform).toBeGreaterThan(0);
});
