import test from 'node:test';
import assert from 'node:assert/strict';
import { smokeRouter } from './smoke-router.mjs';

const env = { OPENLLMROUTER_URL: 'http://127.0.0.1:3001', OPENLLMROUTER_API_KEY: 'test-secret' };
function fixture() {
  const calls = [];
  const logs = [];
  const request = async (url, options) => {
    assert.equal(options.headers.Authorization, 'Bearer test-secret');
    assert.equal(options.redirect, 'error');
    calls.push({ url, options });
    if (url.includes('/models?')) return Response.json({ data: [{ id: 'provider/example' }] });
    if (url.endsWith('/codex/models')) return Response.json({ models: [{ slug: 'example', context_window: 8192 }] });
    if (url.endsWith('/responses')) return Response.json({ status: 'completed', output: [] });
    throw new Error('Unexpected request');
  };
  return { calls, logs, request, log: message => logs.push(message) };
}

test('default smoke test is read-only and never logs credentials', async () => {
  const f = fixture();
  assert.deepEqual(await smokeRouter(env, [], f.request, f.log), { available: 1, codex: 1, inference: false });
  assert.equal(f.calls.length, 2);
  assert.ok(f.calls.every(c => c.options.method === 'GET'));
  assert.ok(!f.logs.join('\n').includes(env.OPENLLMROUTER_API_KEY));
});

test('inference requires a confirmed explicit model, never automatic chains', async () => {
  const f = fixture();
  await assert.rejects(smokeRouter(env, ['--model', 'provider/example'], f.request, f.log), /confirm-free/);
  await assert.rejects(smokeRouter(env, ['--model', 'auto:test', '--confirm-free'], f.request, f.log), /Automatic chains/);
  assert.equal(f.calls.length, 0);
});

test('unknown model is never probed; confirmed model sends one bounded request', async () => {
  const f = fixture();
  await assert.rejects(smokeRouter(env, ['--model', 'not-listed', '--confirm-free'], f.request, f.log), /No inference sent/);
  assert.equal(f.calls.length, 2);
  const result = await smokeRouter(env, ['--model', 'provider/example', '--confirm-free'], f.request, f.log);
  assert.equal(result.inference, true);
  const posts = f.calls.filter(c => c.options.method === 'POST');
  assert.equal(posts.length, 1);
  assert.deepEqual(JSON.parse(posts[0].options.body), { model: 'provider/example', input: 'Reply with OK.', max_output_tokens: 64, stream: false });
});
