import { test } from 'node:test';
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { readFileSync } from 'node:fs';
import { codexArguments, chooseModel, routerBaseUrl } from './launch-codex.mjs';

// The pure algorithms do not need npm dependencies or a SQLite driver. Map
// their .js specifiers to TypeScript sources and stub only external/DB imports
// (calling the DB deliberately throws). Full route tests use real dependencies.
const root = new URL('../server/src/', import.meta.url).href;
const stub = code => 'data:text/javascript,' + encodeURIComponent(code);
const hooks = registerHooks({ resolve(specifier, context, next) {
  if (context.parentURL?.startsWith(root)) {
    if (specifier === 'zod') return { url: stub('const schema = new Proxy({}, {get: () => () => schema}); export const z = schema;'), shortCircuit: true };
    if (specifier === '../db/index.js') return { url: stub('const fail=()=>{throw Error("DB not available in pure tests")}; export {fail as getDb,fail as getSetting,fail as setSetting};'), shortCircuit: true };
    if (specifier === '../providers/openai-compat.js') return { url: stub('export class OpenAICompatProvider {}'), shortCircuit: true };
    if (specifier === '../lib/error-classify.js') return { url: stub('export const isAbortLikeError=()=>false;'), shortCircuit: true };
    if (specifier.startsWith('.') && specifier.endsWith('.js')) return next(specifier.slice(0,-3)+'.ts', context);
  }
  return next(specifier, context);
}});
const { groupRows, publicGroupId, resolveRequestedIdForDispatch } = await import('../server/src/services/model-groups.ts');
const { parseModelCatalog, discoverProviderModels, isModelCatalogSource } = await import('../server/src/services/model-discovery.ts');
hooks.deregister();
const ov = { merges: [], splits: [] };
const row = (model_db_id, platform, model_id, display_name = model_id, source = 'discovered') => ({ model_db_id, platform, model_id, display_name, source });

test('free transport aliases unite one exact checkpoint but not other sizes, quantizations or vendors', () => {
  const groups = groupRows([
    row(1, 'orcarouter', 'google/gemma-4-31b-it-free'), row(2, 'unorouter', 'google/gemma-4-31b-it:free'),
    row(3, 'openrouter', 'google/gemma-4-31b-it:free'), row(4, 'openrouter', 'google/gemma-4-26b-it:free'),
    row(5, 'orcarouter', 'google/gemma-4-31b-it-fp8-free'), row(6, 'unorouter', 'someone/gemma-4-31b-it:free'),
  ], ov);
  assert.equal(groups.length, 4);
  const group = groups.find(g => g.members.some(m => m.model_db_id === 1));
  assert.deepEqual(group.members.map(m => m.model_db_id), [1,2,3]);
  assert.deepEqual(resolveRequestedIdForDispatch(publicGroupId(group, groups), groups).memberDbIds, [1,2,3]);
});

test('existing curated label and new free alias join only through an exact upstream checkpoint', () => {
  const groups = groupRows([row(1, 'openrouter', 'google/gemma-4-31b-it:free', 'Gemma 4 31B (free)', 'catalog'), row(2, 'orcarouter', 'google/gemma-4-31b-it-free')], ov);
  assert.equal(groups.length, 1);
  assert.deepEqual(groups[0].members.map(m => m.model_db_id), [1,2]);
});

test('unknown unqualified ids from different providers require explicit merge', () => {
  assert.equal(groupRows([row(1, 'groq', 'some-model'), row(2, 'cerebras', 'some-model')], ov).length, 2);
});

test('ambiguous public slug resolves strictly to its advertised group; legacy raw pin never crosses to another slug', () => {
  const groups = groupRows([row(1,'cloudflare','some-model','Gemma 4 Test'), row(2,'google','gemma-4-test','Other model')], ov);
  const first = groups.find(g => g.members[0].model_db_id === 1);
  assert.match(publicGroupId(first, groups), /^group:/);
  assert.deepEqual(resolveRequestedIdForDispatch(publicGroupId(first, groups),groups).memberDbIds,[1]);
  assert.deepEqual(resolveRequestedIdForDispatch('gemma-4-test',groups).memberDbIds,[2]);
});

test('generic auto discovery accepts only explicit zero price; manual discovery can show unpriced routes', () => {
  const entries = { data: [{ id:'paid', pricing:{ prompt:'0.001', completion:'0' } }, {id:'zero', pricing:{prompt:'0',completion:'0'}}, {id:'unknown'}, {id:'broken',pricing:{prompt:'not-a-number'}}] };
  assert.deepEqual(parseModelCatalog(entries, 'groq').map(m=>m.id), ['zero']);
  const manual = parseModelCatalog(entries, 'groq', true);
  assert.deepEqual(manual.map(m=>[m.id,m.freeEvidence]), [['unknown','unverified'],['zero','provider-price']]);
});

test('price conflict rejects the id independent of response order; confirmed alias is not an unverified route', () => {
  const alias = {id:'demo/model:free'};
  const paid = {id:alias.id,pricing:{prompt:'1',completion:'0'}};
  for(const data of [[alias,paid],[paid,alias]]) {
    const rejected=[];
    assert.deepEqual(parseModelCatalog({data},'unorouter',true,id=>rejected.push(id)),[]);
    assert.deepEqual(rejected,[alias.id]);
  }
  assert.equal(parseModelCatalog({data:[alias]},'unorouter')[0].freeEvidence,'provider-alias');
});

test('Codex launcher preserves default config and never places a key in arguments', () => {
  assert.equal(routerBaseUrl(undefined), 'http://127.0.0.1:3001/v1');
  assert.equal(routerBaseUrl('https://router.example/v1/'), 'https://router.example/v1');
  assert.throws(() => routerBaseUrl('http://192.168.1.2:3001'));
  assert.equal(routerBaseUrl('http://192.168.1.2:3001',true),'http://192.168.1.2:3001/v1');
  const args=codexArguments('https://router.example/v1', 'C:\\temp\\models.json','auto',['--help']);
  assert.ok(args.includes('model_provider="openllmrouter"'));
  assert.ok(args.includes('model_providers.openllmrouter.requires_openai_auth=false'));
  assert.ok(args.includes('model_providers.openllmrouter.env_key="OPENLLMROUTER_API_KEY"'));
  assert.equal(args.at(-1),'--help');
  assert.equal(chooseModel({models:[{slug:'gemma',context_window:32768},{slug:'auto',context_window:65536}]}),'auto');
  assert.throws(()=>chooseModel({models:[]}));
  assert.throws(()=>chooseModel({models:[{slug:'gemma',context_window:32768}]},'missing'));
  assert.doesNotMatch(readFileSync(new URL('./launch-codex.mjs',import.meta.url),'utf8'), /config\.toml|auth\.json/);
});

test('advertised tool capability is retained without guessing from the model name', () => {
  const result = parseModelCatalog({data:[{id:'one', supports_tools: false}, {id:'two',supported_parameters:['tools','temperature']},{id:'unknown'}]});
  assert.equal(result.find(m=>m.id==='one').tools,false);
  assert.equal(result.find(m=>m.id==='two').tools,true);
  assert.equal(result.find(m=>m.id==='unknown').tools,undefined);
});


test('Gemini model discovery preserves free-tier Flash/Gemma IDs and excludes Pro and non-chat operations', () => {
  const payload = {models:[
    {name:'models/gemini-3.8-flash',baseModelId:'gemini-3.8-flash',supportedGenerationMethods:['generateContent','countTokens'],inputTokenLimit:131072,outputTokenLimit:8192},
    {name:'models/gemini-3.1-pro-preview',baseModelId:'gemini-3.1-pro-preview',supportedGenerationMethods:['generateContent'],inputTokenLimit:1048576},
    {name:'models/gemini-embedding',supportedGenerationMethods:['embedContent'],inputTokenLimit:2048},
    {name:'models/imagen-4',supportedGenerationMethods:['predict']},
    {name:'models/invalid/extra',supportedGenerationMethods:['generateContent']},
  ]};
  assert.deepEqual(parseModelCatalog(payload,'google',true).map(m=>[m.id,m.contextWindow,m.freeEvidence]),[
    ['gemini-3.1-pro-preview',1048576,'unverified'],
    ['gemini-3.8-flash',131072,'provider-policy'],
  ]);
  assert.deepEqual(parseModelCatalog(payload,'google').map(m=>[m.id,m.freeEvidence]),[['gemini-3.8-flash','provider-policy']]);
});

test('Cohere discovery excludes deprecated and non-chat models while keeping context metadata', () => {
  const payload={models:[{name:'command-a',endpoints:['chat'],is_deprecated:false,context_length:131072}, {name:'command-old',endpoints:['chat'],is_deprecated:true},{name:'embed-v4',endpoints:['embed']} ]};
  assert.deepEqual(parseModelCatalog(payload,'cohere',true).map(m=>[m.id,m.contextWindow,m.freeEvidence]),[['command-a',131072,'unverified']]);
});

test('Cloudflare discovery preserves exact Workers AI IDs and filters non-text tasks', () => {
  const payload={success:true,result:[{name:'@cf/zai-org/glm-4.7-flash',task:{name:'Text Generation'}}, {name:'@cf/test/embed',task:{name:'Text Embeddings'}}, {name:'@cf/test/image',task:{name:'Text-to-Image'}}]};
  assert.deepEqual(parseModelCatalog(payload,'cloudflare',true).map(m=>m.id),['@cf/zai-org/glm-4.7-flash']);
});

test('AI Horde has an explicit documented no-charge policy, but contradictory pricing is still rejected', () => {
  const payload={data:[{id:'worker/model',context_length:8192},{id:'paid',pricing:{prompt:'1',completion:'0'}}]};
  assert.deepEqual(parseModelCatalog(payload,'aihorde').map(m=>[m.id,m.freeEvidence,m.tools]),[['worker/model','provider-policy',false]]);
});

test('provider pages are accumulated before price filtering so a later conflicting alias is not imported', async () => {
  const source={modelsUrl:'https://example.test/models', nextModelCatalogPage: p=>p.nextPageToken,
    fetchModelCatalog: async (_key,_quota,page)=>Response.json(page==='second'?{data:[{id:'demo/model:free',pricing:{prompt:'1',completion:'0'}},{id:'demo/new:free'}]}:{data:[{id:'demo/model:free'}],nextPageToken:'second'})};
  assert.deepEqual((await discoverProviderModels(source,'test','example','unorouter')).map(m=>m.id),['demo/new:free']);
});

test('an endlessly repeating catalog page fails rather than silently registering an incomplete catalog', async () => {
  const source={modelsUrl:'https://example.test/models',nextModelCatalogPage:p=>p.nextPageToken,fetchModelCatalog:async()=>Response.json({data:[{id:'demo/model:free'}],nextPageToken:'same'})};
  await assert.rejects(discoverProviderModels(source,'test','example','unorouter'),/pagination/i);
});

test('native Google checkpoints attach to exact vendor-qualified routes without merging different sizes', () => {
  const groups=groupRows([row(1,'google','gemma-4-31b-it'),row(2,'unorouter','google/gemma-4-31b-it:free'),row(3,'openrouter','google/gemma-4-26b-it:free')],ov);
  assert.equal(groups.length,2);
  assert.deepEqual(groups.find(g=>g.members.some(m=>m.model_db_id===1)).members.map(m=>m.model_db_id),[1,2]);
});


test('native catalog capability does not depend on OpenAI provider inheritance', () => {
  assert.equal(isModelCatalogSource({modelsUrl:'https://example.test/models',fetchModelCatalog:async()=>Response.json({data:[]})}),true);
  assert.equal(isModelCatalogSource({modelsUrl:'https://example.test/models'}),false);
  assert.equal(isModelCatalogSource({modelsUrl:'',fetchModelCatalog:async()=>Response.json({data:[]})}),false);
  assert.equal(isModelCatalogSource(null),false);
});
