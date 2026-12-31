#!/usr/bin/env node
import { spawn, spawnSync } from 'node:child_process';
import { existsSync } from 'node:fs';
import { mkdtemp, writeFile, unlink, rmdir } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { dirname, join, resolve } from 'node:path';
import { pathToFileURL } from 'node:url';

export function routerBaseUrl(raw, allowHttp = false) {
  const url = new URL(raw || 'http://127.0.0.1:3001');
  if (!['https:', 'http:'].includes(url.protocol) || url.username || url.password || url.search || url.hash) {
    throw new Error('Provide an HTTP(S) router URL without credentials, query or fragment.');
  }
  if (url.protocol === 'http:' && !['127.0.0.1', 'localhost', '[::1]'].includes(url.hostname) && !allowHttp) {
    throw new Error('Use HTTPS for remote routers, or explicitly set OPENLLMROUTER_ALLOW_HTTP=1 on a trusted network.');
  }
  const path = url.pathname.replace(/\/+$/, '');
  url.pathname = path.endsWith('/v1') ? path : `${path}/v1`;
  return url.href.replace(/\/+$/, '');
}

export function codexArguments(baseUrl, catalogPath, model, forwarded = []) {
  // TOML basic strings accept JSON string escaping, even for Windows paths.
  const config = {
    model,
    model_provider: 'openllmrouter',
    model_catalog_json: catalogPath,
    'model_providers.openllmrouter.name': 'OpenLLMRouter',
    'model_providers.openllmrouter.base_url': baseUrl,
    'model_providers.openllmrouter.wire_api': 'responses',
    'model_providers.openllmrouter.env_key': 'OPENLLMROUTER_API_KEY',
    'model_providers.openllmrouter.requires_openai_auth': false,
  };
  return [...Object.entries(config).flatMap(([key, value]) => ['-c', `${key}=${JSON.stringify(value)}`]), ...forwarded];
}

export function chooseModel(catalog, preferred) {
  if (!catalog || !Array.isArray(catalog.models)) throw new Error('Router did not return a Codex model catalog.');
  const ids = catalog.models.filter(m => typeof m?.slug === 'string' && m.slug && Number.isFinite(m.context_window) && m.context_window > 0).map(m => m.slug);
  if (!ids.length) throw new Error('No visible models with a known context window and a connected provider. Add keys and enable models in the dashboard.');
  if (preferred && !ids.includes(preferred)) throw new Error(`Requested model ${preferred} is not in the visible Codex catalog.`);
  return preferred || (ids.includes('auto') ? 'auto' : ids[0]);
}

function codexCommand(env) {
  if (env.OPENLLMROUTER_CODEX_BIN) return [resolve(env.OPENLLMROUTER_CODEX_BIN), []];
  if (process.platform !== 'win32') return ['codex', []];
  const native = spawnSync('where.exe', ['codex.exe'], { encoding: 'utf8', windowsHide: true }).stdout?.trim().split(/\r?\n/)[0];
  if (native) return [native, []];
  const npmShim = spawnSync('where.exe', ['codex.cmd'], { encoding: 'utf8', windowsHide: true }).stdout?.trim().split(/\r?\n/)[0];
  if (npmShim) {
    const js = join(dirname(npmShim), 'node_modules', '@openai', 'codex', 'bin', 'codex.js');
    if (existsSync(js)) return [process.execPath, [js]];
  }
  throw new Error('Codex CLI was not found. Install Codex CLI, or set OPENLLMROUTER_CODEX_BIN to its executable path.');
}

export async function launch(env = process.env, forwarded = process.argv.slice(2)) {
  const key = env.OPENLLMROUTER_API_KEY?.trim();
  if (!key) throw new Error('Set OPENLLMROUTER_API_KEY to your router inference API key. It is not your ChatGPT access token.');
  const baseUrl = routerBaseUrl(env.OPENLLMROUTER_URL, env.OPENLLMROUTER_ALLOW_HTTP === '1');
  const response = await fetch(`${baseUrl}/codex/models`, {
    headers: { Authorization: `Bearer ${key}`, Accept: 'application/json' },
    redirect: 'error', signal: AbortSignal.timeout(15000),
  });
  if (!response.ok) throw new Error(`OpenLLMRouter catalog request failed (HTTP ${response.status}).`);
  const catalog = await response.json();
  const model = chooseModel(catalog, env.OPENLLMROUTER_MODEL);
  const [command, prefix] = codexCommand(env);
  const directory = await mkdtemp(join(tmpdir(), 'openllmrouter-codex-'));
  const catalogPath = join(directory, 'models.json');
  try {
    await writeFile(catalogPath, JSON.stringify(catalog), { mode: 0o600, flag: 'wx' });
    const args = [...prefix, ...codexArguments(baseUrl, catalogPath, model, forwarded)];
    console.log(`OpenLLMRouter: ${catalog.models.length} models, default ${model}`);
    // The router key stays in the child environment, not argv, the catalog,
    // or Codex's user config. Never forward a ChatGPT OAuth token to the router.
    return await new Promise((resolveExit, reject) => {
      const child = spawn(command, args, { stdio: 'inherit', env: { ...env, OPENLLMROUTER_API_KEY: key }, shell: false });
      child.once('error', reject);
      child.once('exit', (code, signal) => resolveExit(code ?? (signal === 'SIGINT' ? 130 : 1)));
    });
  } finally {
    await unlink(catalogPath).catch(() => {});
    await rmdir(directory).catch(() => {});
  }
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  try { process.exitCode = await launch(); }
  catch (error) { console.error(`OpenLLMRouter: ${error.message}`); process.exitCode = 1; }
}
