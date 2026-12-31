#!/usr/bin/env node
import { pathToFileURL } from 'node:url';
import { routerBaseUrl } from './launch-codex.mjs';

export function parseArgs(args) {
  let model;
  let confirmFree = false;
  let wire = 'responses';
  for (let i = 0; i < args.length; i++) {
    if (args[i] === '--confirm-free') confirmFree = true;
    else if (args[i] === '--model' && args[i + 1] && !args[i + 1].startsWith('--')) model = args[++i];
    else if (args[i] === '--wire' && ['chat', 'responses'].includes(args[i + 1])) wire = args[++i];
    else throw new Error('Usage: npm run smoke:router -- [--model ID --confirm-free --wire chat|responses]');
  }
  if (model && (!confirmFree || model === 'auto' || model === 'fusion' || model.startsWith('auto:'))) {
    throw new Error('Choose a specific model and use --confirm-free only after verifying that all its enabled routes and credentials are free. Automatic chains cannot be probed here.');
  }
  if (!model && confirmFree) throw new Error('--confirm-free requires --model ID.');
  return { model, wire };
}

/** Read-only by default. An explicit, confirmed model sends exactly one inference request. */
export async function smokeRouter(env = process.env, args = process.argv.slice(2), request = fetch, log = console.log) {
  const { model, wire } = parseArgs(args);
  const key = env.OPENLLMROUTER_API_KEY?.trim();
  if (!key) throw new Error('Set OPENLLMROUTER_API_KEY to the router inference key (not a provider or ChatGPT credential).');
  const base = routerBaseUrl(env.OPENLLMROUTER_URL, env.OPENLLMROUTER_ALLOW_HTTP === '1');
  const headers = { Authorization: `Bearer ${key}`, Accept: 'application/json' };
  async function json(path, body) {
    const start = performance.now();
    let response;
    try {
      response = await request(`${base}/${path}`, {
        headers: body ? { ...headers, 'Content-Type': 'application/json' } : headers,
        method: body ? 'POST' : 'GET', ...(body ? { body: JSON.stringify(body) } : {}),
        redirect: 'error', signal: AbortSignal.timeout(body ? 120_000 : 15_000),
      });
    } catch { throw new Error(`${path}: connection failed or timed out.`); }
    if (!response.ok) throw new Error(`${path}: HTTP ${response.status}`);
    let data;
    try { data = await response.json(); } catch { throw new Error(`${path}: invalid JSON response.`); }
    log(`${path}: HTTP ${response.status}, ${Math.round(performance.now() - start)} ms`);
    return data;
  }
  const listed = await json('models?available=true&provider_qualified=true');
  if (!Array.isArray(listed?.data)) throw new Error('Invalid OpenAI model catalog.');
  const ids = listed.data.filter(m => typeof m?.id === 'string').map(m => m.id);
  log(`${ids.length} available API model/route IDs:`);
  for (const id of ids) log(`  ${id}`);
  const codex = await json('codex/models');
  if (!Array.isArray(codex?.models) || codex.models.some(m => typeof m?.slug !== 'string' || !Number.isFinite(m.context_window) || m.context_window <= 0)) {
    throw new Error('Invalid Codex model catalog.');
  }
  log(`${codex.models.length} visible Codex model IDs.`);
  if (!model) return { available: ids.length, codex: codex.models.length, inference: false };
  if (!ids.includes(model)) throw new Error('Requested model was not advertised as available. No inference sent.');
  const result = await json(wire === 'chat' ? 'chat/completions' : 'responses', wire === 'chat'
    ? { model, messages: [{ role: 'user', content: 'Reply with OK.' }], max_tokens: 64, stream: false }
    : { model, input: 'Reply with OK.', max_output_tokens: 64, stream: false });
  if (wire === 'chat' ? !Array.isArray(result?.choices) || !result.choices.length : !Array.isArray(result?.output) || result.status === 'failed') {
    throw new Error('Inference returned an unexpected response shape.');
  }
  log('Inference response has the expected API shape. Review provider attempt statistics in the dashboard.');
  return { available: ids.length, codex: codex.models.length, inference: true };
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  try { await smokeRouter(); }
  catch (error) { console.error(`OpenLLMRouter smoke: ${error.message}`); process.exitCode = 1; }
}
