import type {
  ChatMessage,
  ChatCompletionResponse,
  ChatCompletionChunk,
  ChatToolCall,
  ChatToolChoice,
  ChatToolDefinition,
  ChatContentBlock,
} from '@openllmrouter/shared/types.js';
import { BaseProvider, providerHttpError, readErrorBody, type CompletionOptions, type KeyValidationResult } from './base.js';
import { contentToString } from '../lib/content.js';
import { resolveMaxTokens } from '../lib/sampling-params.js';
import { recordQuotaObservationsFromResponse, type QuotaObservationContext } from '../services/provider-quota.js';
import { providerTimeoutMs } from '../lib/provider-timeout.js';

const API_BASE = 'https://api.anthropic.com/v1';
const ANTHROPIC_VERSION = '2023-06-01';
const DEFAULT_ANTHROPIC_MAX_TOKENS = 4096;

type AnthropicContentBlock =
  | { type: 'text'; text: string }
  | { type: 'image'; source: { type: 'base64'; media_type: string; data: string } | { type: 'url'; url: string } }
  | { type: 'tool_use'; id: string; name: string; input: Record<string, unknown> }
  | { type: 'tool_result'; tool_use_id: string; content: string };

interface AnthropicMessage {
  role: 'user' | 'assistant';
  content: string | AnthropicContentBlock[];
}

function parseJsonObject(raw: string | undefined): Record<string, unknown> {
  if (!raw) return {};
  try {
    const parsed = JSON.parse(raw);
    return parsed && typeof parsed === 'object' && !Array.isArray(parsed)
      ? parsed as Record<string, unknown>
      : { value: parsed };
  } catch {
    return { raw };
  }
}

function imagePartToBlock(part: ChatContentBlock): AnthropicContentBlock | null {
  if (typeof part === 'string') {
    return part ? { type: 'text', text: part } : null;
  }
  if (part.type === 'text' || (!part.type && typeof part.text === 'string')) {
    return typeof part.text === 'string' && part.text ? { type: 'text', text: part.text } : null;
  }
  const imageUrl = (part as { image_url?: { url?: unknown } }).image_url;
  if (part.type === 'image_url' && typeof imageUrl?.url === 'string' && imageUrl.url) {
    const url = imageUrl.url;
    const match = /^data:([^;]+);base64,(.+)$/s.exec(url);
    if (match) {
      return {
        type: 'image',
        source: { type: 'base64', media_type: match[1]!, data: match[2]! },
      };
    }
    return {
      type: 'image',
      source: { type: 'url', url },
    };
  }
  return null;
}

function appendMessage(target: AnthropicMessage[], role: 'user' | 'assistant', blocks: AnthropicContentBlock[]): void {
  if (blocks.length === 0) return;
  const last = target[target.length - 1];
  if (last && last.role === role) {
    const existing: AnthropicContentBlock[] = typeof last.content === 'string'
      ? [{ type: 'text', text: last.content }]
      : last.content;
    last.content = [...existing, ...blocks];
    return;
  }
  target.push({ role, content: blocks });
}

function toAnthropicMessages(messages: ChatMessage[]): { system?: string; messages: AnthropicMessage[] } {
  const systemParts: string[] = [];
  const out: AnthropicMessage[] = [];

  for (const msg of messages) {
    if (msg.role === 'system' || (msg.role as string) === 'developer') {
      const text = contentToString(msg.content).trim();
      if (text) systemParts.push(text);
      continue;
    }

    if (msg.role === 'tool') {
      const text = contentToString(msg.content);
      appendMessage(out, 'user', [{
        type: 'tool_result',
        tool_use_id: msg.tool_call_id || 'tool_call',
        content: text,
      }]);
      continue;
    }

    if (msg.role === 'assistant') {
      const blocks: AnthropicContentBlock[] = [];
      const text = contentToString(msg.content);
      if (text) blocks.push({ type: 'text', text });
      if (Array.isArray(msg.tool_calls)) {
        for (const call of msg.tool_calls) {
          blocks.push({
            type: 'tool_use',
            id: call.id || `toolu_${blocks.length}`,
            name: call.function.name,
            input: parseJsonObject(call.function.arguments),
          });
        }
      }
      appendMessage(out, 'assistant', blocks);
      continue;
    }

    // User turn: preserve text + image parts when multipart.
    if (Array.isArray(msg.content)) {
      const blocks = msg.content.map(imagePartToBlock).filter((b): b is AnthropicContentBlock => b !== null);
      appendMessage(out, 'user', blocks.length > 0 ? blocks : [{ type: 'text', text: '' }]);
    } else {
      appendMessage(out, 'user', [{ type: 'text', text: msg.content ?? '' }]);
    }
  }

  return {
    ...(systemParts.length > 0 ? { system: systemParts.join('\n\n') } : {}),
    messages: out,
  };
}

function toAnthropicTools(tools?: ChatToolDefinition[]) {
  if (!tools || tools.length === 0) return undefined;
  return tools.map(tool => ({
    name: tool.function.name,
    ...(tool.function.description ? { description: tool.function.description } : {}),
    input_schema: tool.function.parameters && typeof tool.function.parameters === 'object'
      ? tool.function.parameters
      : { type: 'object', properties: {} },
  }));
}

function toAnthropicToolChoice(choice?: ChatToolChoice) {
  if (!choice) return undefined;
  if (choice === 'auto') return { type: 'auto' };
  if (choice === 'required') return { type: 'any' };
  if (choice === 'none') return { type: 'none' };
  if (typeof choice === 'object' && choice.type === 'function' && choice.function?.name) {
    return { type: 'tool', name: choice.function.name };
  }
  return undefined;
}

function mapStopReason(reason: string | null | undefined): string {
  switch (reason) {
    case 'tool_use':
      return 'tool_calls';
    case 'max_tokens':
      return 'length';
    case 'end_turn':
    case 'stop_sequence':
    default:
      return 'stop';
  }
}

/**
 * Native Anthropic Messages API provider (`https://api.anthropic.com/v1`).
 * Speaks Anthropic's `/v1/messages` wire format (`x-api-key`, `anthropic-version`),
 * translates tool calls, vision inputs, thinking blocks, and SSE streams into
 * OpenLLMRouter's unified OpenAI shape, and supports `/v1/models` discovery.
 */
export class AnthropicProvider extends BaseProvider {
  readonly platform = 'anthropic' as const;
  readonly name = 'Anthropic';
  private readonly defaultTimeoutMs: number;

  constructor(options?: { timeoutMs?: number }) {
    super();
    this.defaultTimeoutMs = options?.timeoutMs ?? 120_000;
  }

  override get apiBaseUrl(): string { return API_BASE; }
  get modelsUrl(): string { return `${API_BASE}/models`; }

  private headers(apiKey: string): Record<string, string> {
    return {
      'x-api-key': apiKey,
      'anthropic-version': ANTHROPIC_VERSION,
      'Content-Type': 'application/json',
    };
  }

  private buildBody(messages: ChatMessage[], modelId: string, options: CompletionOptions | undefined, stream: boolean): Record<string, unknown> {
    const converted = toAnthropicMessages(messages);
    const maxTokens = resolveMaxTokens(this.platform, options?.max_tokens, options?.contextBudget) ?? DEFAULT_ANTHROPIC_MAX_TOKENS;
    const stopSequences = typeof options?.stop === 'string'
      ? [options.stop]
      : Array.isArray(options?.stop) ? options.stop : undefined;
    const tools = toAnthropicTools(options?.tools);
    const toolChoice = tools ? toAnthropicToolChoice(options?.tool_choice) : undefined;

    const body: Record<string, unknown> = {
      model: modelId,
      messages: converted.messages,
      max_tokens: maxTokens,
      stream,
    };
    if (converted.system) body.system = converted.system;
    if (options?.temperature !== undefined) body.temperature = options.temperature;
    if (options?.top_p !== undefined) body.top_p = options.top_p;
    if (stopSequences && stopSequences.length > 0) body.stop_sequences = stopSequences;
    if (tools) body.tools = tools;
    if (toolChoice) body.tool_choice = toolChoice;
    return body;
  }

  async chatCompletion(
    apiKey: string,
    messages: ChatMessage[],
    modelId: string,
    options?: CompletionOptions,
    quotaContext?: QuotaObservationContext,
  ): Promise<ChatCompletionResponse> {
    const timeoutMs = options?.timeoutMs ?? providerTimeoutMs(this.platform, this.defaultTimeoutMs);
    const res = await this.fetchWithTimeout(`${API_BASE}/messages`, {
      method: 'POST',
      headers: this.headers(apiKey),
      body: JSON.stringify(this.buildBody(messages, modelId, options, false)),
    }, timeoutMs, { signal: options?.signal, timeoutBounds: 'request' });

    recordQuotaObservationsFromResponse(res, {
      platform: this.platform,
      keyId: quotaContext?.keyId,
      providerAccountId: quotaContext?.providerAccountId,
      modelId,
      quotaPoolKey: quotaContext?.quotaPoolKey,
      endpoint: 'messages',
    });

    if (!res.ok) {
      const err = await readErrorBody(res);
      throw providerHttpError(res, `Anthropic API error ${res.status}: ${err?.error?.message ?? res.statusText}`, err);
    }

    const payload = await res.json() as {
      id?: string;
      model?: string;
      content?: Array<Record<string, unknown>>;
      stop_reason?: string | null;
      usage?: { input_tokens?: number; output_tokens?: number };
    };

    const textParts: string[] = [];
    const thinkingParts: string[] = [];
    const toolCalls: ChatToolCall[] = [];

    for (const block of payload.content ?? []) {
      if (block.type === 'text' && typeof block.text === 'string') {
        textParts.push(block.text);
      } else if (block.type === 'thinking' && typeof block.thinking === 'string') {
        thinkingParts.push(block.thinking);
      } else if (block.type === 'tool_use' && typeof block.name === 'string') {
        toolCalls.push({
          id: typeof block.id === 'string' ? block.id : `call_${toolCalls.length}`,
          type: 'function',
          function: {
            name: block.name,
            arguments: JSON.stringify(block.input ?? {}),
          },
        });
      }
    }

    const promptTokens = payload.usage?.input_tokens ?? 0;
    const completionTokens = payload.usage?.output_tokens ?? 0;
    const message: ChatCompletionResponse['choices'][number]['message'] = {
      role: 'assistant',
      content: textParts.length > 0 ? textParts.join('') : (toolCalls.length > 0 ? null : ''),
      ...(thinkingParts.length > 0 ? { reasoning_content: thinkingParts.join('') } : {}),
      ...(toolCalls.length > 0 ? { tool_calls: toolCalls } : {}),
    };

    return {
      id: payload.id || `msg_${Date.now()}`,
      object: 'chat.completion',
      created: Math.floor(Date.now() / 1000),
      model: payload.model || modelId,
      choices: [{
        index: 0,
        message,
        finish_reason: mapStopReason(payload.stop_reason),
      }],
      usage: {
        prompt_tokens: promptTokens,
        completion_tokens: completionTokens,
        total_tokens: promptTokens + completionTokens,
      },
      _routed_via: { platform: 'anthropic', model: modelId },
    };
  }

  async *streamChatCompletion(
    apiKey: string,
    messages: ChatMessage[],
    modelId: string,
    options?: CompletionOptions,
    quotaContext?: QuotaObservationContext,
  ): AsyncGenerator<ChatCompletionChunk> {
    const timeoutMs = options?.timeoutMs ?? providerTimeoutMs(this.platform, this.defaultTimeoutMs);
    const res = await this.fetchWithTimeout(`${API_BASE}/messages`, {
      method: 'POST',
      headers: this.headers(apiKey),
      body: JSON.stringify(this.buildBody(messages, modelId, options, true)),
    }, timeoutMs, { signal: options?.signal });

    recordQuotaObservationsFromResponse(res, {
      platform: this.platform,
      keyId: quotaContext?.keyId,
      providerAccountId: quotaContext?.providerAccountId,
      modelId,
      quotaPoolKey: quotaContext?.quotaPoolKey,
      endpoint: 'messages',
    });

    if (!res.ok) {
      const err = await readErrorBody(res);
      throw providerHttpError(res, `Anthropic API error ${res.status}: ${err?.error?.message ?? res.statusText}`, err);
    }

    const reader = res.body?.getReader();
    if (!reader) throw new Error('No response body');
    const read = this.watchedStreamRead(reader, timeoutMs);
    const decoder = new TextDecoder();
    let buffer = '';
    let id = `msg_${Date.now()}`;
    let model = modelId;
    const created = Math.floor(Date.now() / 1000);
    let inputTokens = 0;
    let outputTokens = 0;
    let sawStop = false;
    let toolIndex = -1;
    const blockToToolIndex = new Map<number, number>();

    try {
      while (true) {
        const { done, value } = await read();
        if (done) break;
        buffer += decoder.decode(value, { stream: true });
        const lines = buffer.split('\n');
        buffer = lines.pop() ?? '';

        for (const rawLine of lines) {
          const line = rawLine.trim();
          if (!line.startsWith('data:')) continue;
          const payloadText = line.slice(5).trim();
          if (!payloadText || payloadText === '[DONE]') continue;

          let event: Record<string, any>;
          try { event = JSON.parse(payloadText); } catch { continue; }

          if (event.type === 'message_start') {
            id = event.message?.id || id;
            model = event.message?.model || model;
            inputTokens = event.message?.usage?.input_tokens ?? inputTokens;
            yield {
              id,
              object: 'chat.completion.chunk',
              created,
              model,
              choices: [{ index: 0, delta: { role: 'assistant' }, finish_reason: null }],
            };
          } else if (event.type === 'content_block_start') {
            const block = event.content_block;
            if (block?.type === 'tool_use') {
              toolIndex += 1;
              blockToToolIndex.set(Number(event.index ?? toolIndex), toolIndex);
              yield {
                id,
                object: 'chat.completion.chunk',
                created,
                model,
                choices: [{
                  index: 0,
                  delta: {
                    tool_calls: [{
                      index: toolIndex,
                      id: block.id || `call_${toolIndex}`,
                      type: 'function',
                      function: { name: block.name || '', arguments: '' },
                    }] as unknown as ChatToolCall[],
                  },
                  finish_reason: null,
                }],
              };
            }
          } else if (event.type === 'content_block_delta') {
            const delta = event.delta;
            if (delta?.type === 'text_delta' && typeof delta.text === 'string') {
              yield {
                id,
                object: 'chat.completion.chunk',
                created,
                model,
                choices: [{ index: 0, delta: { content: delta.text }, finish_reason: null }],
              };
            } else if (delta?.type === 'thinking_delta' && typeof delta.thinking === 'string') {
              yield {
                id,
                object: 'chat.completion.chunk',
                created,
                model,
                choices: [{ index: 0, delta: { reasoning_content: delta.thinking }, finish_reason: null }],
              };
            } else if (delta?.type === 'input_json_delta' && typeof delta.partial_json === 'string') {
              const idx = blockToToolIndex.get(Number(event.index)) ?? Math.max(0, toolIndex);
              yield {
                id,
                object: 'chat.completion.chunk',
                created,
                model,
                choices: [{
                  index: 0,
                  delta: {
                    tool_calls: [{
                      index: idx,
                      function: { arguments: delta.partial_json },
                    }] as unknown as ChatToolCall[],
                  },
                  finish_reason: null,
                }],
              };
            }
          } else if (event.type === 'message_delta') {
            outputTokens = event.usage?.output_tokens ?? outputTokens;
            sawStop = true;
            yield {
              id,
              object: 'chat.completion.chunk',
              created,
              model,
              choices: [{
                index: 0,
                delta: {},
                finish_reason: mapStopReason(event.delta?.stop_reason),
              }],
              usage: {
                prompt_tokens: inputTokens,
                completion_tokens: outputTokens,
                total_tokens: inputTokens + outputTokens,
              },
            };
          } else if (event.type === 'message_stop') {
            sawStop = true;
          } else if (event.type === 'error') {
            throw new Error(`Anthropic stream error: ${event.error?.message ?? 'unknown error'}`);
          }
        }
      }
    } finally {
      reader.cancel().catch(() => {});
    }

    if (!sawStop) {
      throw new Error('Anthropic stream ended unexpectedly before message_stop');
    }
  }

  async fetchModelCatalog(apiKey: string, quotaContext?: QuotaObservationContext, pageToken?: string): Promise<Response> {
    const url = new URL(this.modelsUrl);
    url.searchParams.set('limit', '100');
    if (pageToken) url.searchParams.set('after_id', pageToken);
    const res = await this.fetchWithTimeout(url.toString(), {
      method: 'GET',
      headers: {
        'x-api-key': apiKey,
        'anthropic-version': ANTHROPIC_VERSION,
      },
      redirect: 'error',
    }, 10_000, { timeoutBounds: 'request' });
    recordQuotaObservationsFromResponse(res, { ...quotaContext, platform: this.platform, endpoint: 'models' });
    return res;
  }

  nextModelCatalogPage(payload: unknown): string | undefined {
    const record = payload as { has_more?: unknown; last_id?: unknown } | null;
    if (record?.has_more === true && typeof record.last_id === 'string' && record.last_id.length > 0) {
      return record.last_id;
    }
    return undefined;
  }

  async validateKey(apiKey: string, quotaContext?: QuotaObservationContext): Promise<KeyValidationResult> {
    const res = await this.fetchWithTimeout(`${API_BASE}/models?limit=1`, {
      method: 'GET',
      headers: {
        'x-api-key': apiKey,
        'anthropic-version': ANTHROPIC_VERSION,
      },
    }, 10_000, { timeoutBounds: 'request' });
    recordQuotaObservationsFromResponse(res, {
      platform: this.platform,
      keyId: quotaContext?.keyId,
      providerAccountId: quotaContext?.providerAccountId,
      modelId: quotaContext?.modelId,
      quotaPoolKey: quotaContext?.quotaPoolKey,
      endpoint: 'models',
    });
    return this.validationResult(res);
  }
}
