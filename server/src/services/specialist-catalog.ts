import { proxyFetch } from '../lib/proxy.js';
import { nyckelCredentials } from '../providers/cloudinary-nyckel.js';
import { fetchCatalogEntries, readCappedBody, type ModelCatalogSource } from './model-discovery.js';

// These lists describe resources, not authorization to run a chat completion.
export const specialistUrls = new Map([
  ['puter', 'https://api.puter.com/puterai/chat/models/details'],
  ['varosity', 'https://varosity.ai/api/v1/models'],
  ['freeai', 'https://api.free.ai/v1/models'],
  ['replicavox', 'https://api.replicavox.com/v1/models'],
  ['sttai', 'https://api.stt.ai/v1/models'],
  ['pinecone', 'https://api.pinecone.io/models'],
  ['typecast', 'https://api.typecast.ai/v3/voices'],
  ['cartesia', 'https://api.cartesia.ai/models'],
  ['nyckel', 'https://www.nyckel.com/v1/functions'],
]);

async function headers(platform: string, key: string): Promise<Record<string, string>> {
  switch (platform) {
    case 'pinecone': return { 'X-Pinecone-Api-Version': '2025-10' };
    case 'cartesia': return { Authorization: 'Bearer ' + key, 'Cartesia-Version': '2026-08-14' };
    case 'typecast': return { 'X-API-KEY': key };
    case 'nyckel': {
      const credentials = nyckelCredentials(key);
      if (!credentials) throw new Error('Invalid Nyckel credentials');
      const { client_id, client_secret } = credentials;
      const response = await proxyFetch('https://www.nyckel.com/connect/token', {
        method: 'POST', redirect: 'error', signal: AbortSignal.timeout(15000),
        headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
        body: new URLSearchParams({ client_id, client_secret, grant_type: 'client_credentials' }).toString(),
      }, platform, 'unknown', 15000);
      const token = JSON.parse(await readCappedBody(response, 65536)).access_token;
      if (!response.ok || typeof token !== 'string' || !token) throw new Error('Nyckel authentication failed');
      return { Authorization: 'Bearer ' + token };
    }
    default: return {};
  }
}

export async function specialistEntries(platform: string, key: string): Promise<unknown[]> {
  const modelsUrl = specialistUrls.get(platform);
  if (!modelsUrl) throw new Error('Unknown specialist');
  const auth = await headers(platform, key);
  const source: ModelCatalogSource = {
    modelsUrl,
    fetchModelCatalog(_key, _context, cursor) {
      const url = new URL(modelsUrl);
      if (platform === 'nyckel') {
        url.searchParams.set('startIndex', cursor ?? '0');
        url.searchParams.set('count', '100');
      }
      return proxyFetch(url.href, { method: 'GET', redirect: 'error', headers: auth,
        signal: AbortSignal.timeout(20000) }, platform, 'unknown', 20000);
    },
    nextModelCatalogPage(payload, cursor) {
      if (platform === 'nyckel' && Array.isArray(payload) && payload.length === 100)
        return String(Number(cursor ?? 0) + 100);
    },
  };
  const entries = await fetchCatalogEntries(source, '', platform, platform);
  if (platform !== 'typecast') return entries;
  const ids = new Set<string>();
  for (const voice of entries) {
    const models = (voice as { models?: unknown }).models;
    if (!Array.isArray(models)) throw new Error('Missing voice model list');
    for (const model of models) {
      const id = typeof model === 'string' ? model : model?.model ?? model?.model_id ?? model?.id ?? model?.name;
      if (typeof id !== 'string' || !id) throw new Error('Invalid voice model');
      ids.add(id);
    }
  }
  return [...ids];
}

export function specialistKind(platform: string, row: Record<string, unknown>) {
  switch (platform) {
    case 'cartesia': return row.capability === 'stt' ? 'transcription' : row.capability === 'tts' ? 'audio' : 'other';
    case 'typecast': case 'replicavox': return 'audio';
    case 'sttai': return 'transcription';
    case 'nyckel': return 'function';
    case 'pinecone': return row.type === 'embed' ? 'embedding' : row.type === 'rerank' ? 'rerank' : 'other';
    case 'varosity': return row.kind === 'image' || row.kind === 'video' ? row.kind : 'audio';
  }
}
