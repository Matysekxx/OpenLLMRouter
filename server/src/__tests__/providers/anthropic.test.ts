import { afterEach, describe, expect, it, vi } from 'vitest';
import { AnthropicProvider } from '../../providers/anthropic.js';
import { discoverProviderModels } from '../../services/model-discovery.js';

const realFetch = globalThis.fetch;

describe('AnthropicProvider', () => {
  afterEach(() => {
    globalThis.fetch = realFetch;
    vi.restoreAllMocks();
  });

  it('validates keys with x-api-key and anthropic-version headers', async () => {
    const mock = vi.fn(async () => new Response(JSON.stringify({ data: [] }), { status: 200 }));
    globalThis.fetch = mock as unknown as typeof fetch;

    const provider = new AnthropicProvider();
    const result = await provider.validateKey('sk-ant-test-key');

    expect(result).toBe(true);
    const [url, init] = mock.mock.calls[0] as [string, RequestInit];
    expect(url).toBe('https://api.anthropic.com/v1/models?limit=1');
    expect((init.headers as Record<string, string>)['x-api-key']).toBe('sk-ant-test-key');
    expect((init.headers as Record<string, string>)['anthropic-version']).toBe('2023-06-01');
  });

  it('discovers paginated models via /v1/models', async () => {
    const mock = vi.fn()
      .mockResolvedValueOnce(new Response(JSON.stringify({
        data: [{ type: 'model', id: 'claude-sonnet-4-20250514', display_name: 'Claude Sonnet 4' }],
        has_more: true,
        last_id: 'claude-sonnet-4-20250514',
      }), { status: 200 }))
      .mockResolvedValueOnce(new Response(JSON.stringify({
        data: [{ type: 'model', id: 'claude-haiku-4-5-20251001', display_name: 'Claude Haiku 4.5' }],
        has_more: false,
      }), { status: 200 }));
    globalThis.fetch = mock as unknown as typeof fetch;

    const provider = new AnthropicProvider();
    const models = await discoverProviderModels(provider, 'sk-ant-test-key', provider.apiBaseUrl, 'anthropic', true);

    expect(models.map(m => m.id)).toEqual(['claude-haiku-4-5-20251001', 'claude-sonnet-4-20250514']);
    expect(models.every(m => m.freeEvidence === 'unverified')).toBe(true);
    expect(String(mock.mock.calls[1]![0])).toContain('after_id=claude-sonnet-4-20250514');
  });

  it('translates non-streaming chat completion with system prompt, thinking, and tool calls', async () => {
    const mock = vi.fn(async () => new Response(JSON.stringify({
      id: 'msg_123',
      model: 'claude-sonnet-4-20250514',
      content: [
        { type: 'thinking', thinking: 'Checking weather tool.' },
        { type: 'text', text: 'Let me check.' },
        { type: 'tool_use', id: 'toolu_1', name: 'get_weather', input: { city: 'Prague' } },
      ],
      stop_reason: 'tool_use',
      usage: { input_tokens: 18, output_tokens: 12 },
    }), { status: 200 }));
    globalThis.fetch = mock as unknown as typeof fetch;

    const provider = new AnthropicProvider();
    const res = await provider.chatCompletion(
      'sk-ant-test-key',
      [
        { role: 'system', content: 'Be helpful.' },
        { role: 'user', content: 'Weather in Prague?' },
      ],
      'claude-sonnet-4-20250514',
      {
        tools: [{ type: 'function', function: { name: 'get_weather', parameters: { type: 'object', properties: { city: { type: 'string' } } } } }],
        tool_choice: 'auto',
      },
    );

    const body = JSON.parse(String((mock.mock.calls[0]![1] as RequestInit).body));
    expect(body.system).toBe('Be helpful.');
    expect(body.tools[0].input_schema.type).toBe('object');
    expect(res.choices[0]!.finish_reason).toBe('tool_calls');
    expect(res.choices[0]!.message.content).toBe('Let me check.');
    expect(res.choices[0]!.message.reasoning_content).toBe('Checking weather tool.');
    expect(res.choices[0]!.message.tool_calls?.[0]?.function.name).toBe('get_weather');
    expect(res.usage?.total_tokens).toBe(30);
  });

  it('translates SSE streaming events into OpenAI chunks', async () => {
    const sse = [
      'event: message_start',
      'data: {"type":"message_start","message":{"id":"msg_s1","model":"claude-sonnet-4-20250514","usage":{"input_tokens":10}}}',
      '',
      'event: content_block_delta',
      'data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Hello"}}',
      '',
      'event: content_block_delta',
      'data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":" world"}}',
      '',
      'event: message_delta',
      'data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":4}}',
      '',
      'event: message_stop',
      'data: {"type":"message_stop"}',
      '',
    ].join('\n');
    const stream = new ReadableStream({
      start(controller) {
        controller.enqueue(new TextEncoder().encode(sse));
        controller.close();
      },
    });
    globalThis.fetch = vi.fn(async () => new Response(stream, { status: 200, headers: { 'content-type': 'text/event-stream' } })) as unknown as typeof fetch;

    const provider = new AnthropicProvider();
    const chunks = [];
    for await (const chunk of provider.streamChatCompletion('sk-ant-test-key', [{ role: 'user', content: 'Hi' }], 'claude-sonnet-4-20250514')) {
      chunks.push(chunk);
    }

    const text = chunks.map(c => c.choices[0]?.delta?.content ?? '').join('');
    expect(text).toBe('Hello world');
    expect(chunks.at(-1)?.choices[0]?.finish_reason).toBe('stop');
    expect(chunks.at(-1)?.usage).toEqual({ prompt_tokens: 10, completion_tokens: 4, total_tokens: 14 });
  });
});
