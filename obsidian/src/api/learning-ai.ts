import { ApiError, messageOf, object, text, type RekaApi } from './client';

export const aiTasks = {
  study: 'Concept extraction',
  question: 'Question generation',
  judge: 'Answer grading',
  chat: 'Follow-up chat',
} as const;
export type AiTask = keyof typeof aiTasks;
export interface AiSetting { model: string; reasoning: string }
export interface AiModel { id: string; name: string; reasoning: string[] }
export type AiMode = 'chatgpt_subscription' | 'custom_api_key';
export const apiProviders = {
  deepseek: { name: 'DeepSeek', model: 'deepseek-flash' },
  openrouter: { name: 'OpenRouter', model: 'deepseek/deepseek-r1-0528' },
  openai: { name: 'OpenAI', model: 'gpt-5.4-mini' },
} as const;
export type ApiProvider = keyof typeof apiProviders;
export interface AiProviderStatus { mode: AiMode; provider?: ApiProvider; model?: string }
export interface PendingAiRequest { id: string; model: string; createdAt: number; recoverAfter: number }
export type ChatSubject = { concept_id: string } | { evaluation_id: string };
export interface ChatThread { id: string; createdAt: number; expiresAt: number }
export interface ChatMessage { id: string; role: 'user' | 'assistant'; content: string }
export interface ChatInput { id: string; content: string }

export const interruptedAiRequest = 'request_outcome_unknown';

const aiErrors: Record<string, string> = {
  chatgpt_connection_required: 'Connect ChatGPT in Obsidian Settings → Reka → Account.',
  chatgpt_reconnect_required: 'Reconnect ChatGPT in Obsidian Settings → Reka → Account.',
  chatgpt_usage_limit: 'Your ChatGPT plan reached its usage limit. Check your allowance before trying again.',
  chat_expired_or_not_found: 'This conversation has expired or was deleted.',
  chat_request_in_progress: 'This conversation is already waiting for a reply. Check again shortly.',
  message_id_reused: 'This reply can only be retried with the original message.',
  model_unavailable: 'This model is unavailable on your ChatGPT account. Refresh the model list.',
  reasoning_unavailable: 'This model does not offer that reasoning level.',
  model_json_check_failed: 'Reka could not verify this model for learning tasks.',
  invalid_api_provider_or_model: 'Choose a supported provider and enter its exact model ID.',
  invalid_api_key: 'Enter a valid API key for the selected provider.',
  custom_api_key_required: 'Save an API key in Obsidian Settings → Reka → Account.',
  custom_api_key_rejected: 'The provider rejected this API key. Check or replace it in Reka settings.',
  custom_api_usage_limit: 'The API provider reached a usage or billing limit. Check the provider account.',
  custom_api_model_unavailable: 'The API provider rejected the model request. Check the model ID and your key’s access.',
  ai_provider_settings_changed: 'The API key settings changed on another device. Reopen this page and try again.',
  provider_unavailable: 'The AI provider is temporarily unavailable. Try again shortly.',
  request_not_found: 'This request has already been resolved.',
  request_not_recoverable: 'This request is still running or has already completed.',
  [interruptedAiRequest]: 'The outcome is unknown. Review interrupted AI requests before retrying.',
};

class ChatStreamError extends Error {
  constructor(readonly code: string) { super('Reka could not finish the reply.'); }
}

export function aiMessage(error: unknown): string {
  const code = error instanceof ChatStreamError ? error.code
    : error instanceof ApiError && typeof error.data?.error === 'string' ? error.data.error : undefined;
  return aiProblem(code) ?? messageOf(error);
}

export function aiProblem(code: unknown): string | undefined {
  return typeof code === 'string' && Object.hasOwn(aiErrors, code) ? aiErrors[code] : undefined;
}

function providerStatus(value: unknown): AiProviderStatus {
  if (value === undefined) return { mode: 'chatgpt_subscription' };
  const row = object(value);
  if (row.mode !== 'chatgpt_subscription' && row.mode !== 'custom_api_key') throw new Error('Reka returned an unknown learning provider mode.');
  const provider = typeof row.provider === 'string' && Object.hasOwn(apiProviders, row.provider) ? row.provider as ApiProvider : undefined;
  return { mode: row.mode, provider, model: provider ? text(row.model) : undefined };
}

function number(value: unknown): number {
  if (typeof value !== 'number' || !Number.isSafeInteger(value) || value < 0) throw new Error('Reka returned an invalid timestamp.');
  return value;
}

function list(value: unknown): unknown[] {
  if (!Array.isArray(value)) throw new Error('Reka returned an incomplete list.');
  return value;
}

function thread(value: unknown): ChatThread {
  const row = object(value);
  return { id: text(row.id), createdAt: number(row.created_at), expiresAt: number(row.expires_at) };
}

export class LearningAi {
  constructor(private api: RekaApi) {}

  async settings(): Promise<{ status: string; tasks: Record<AiTask, AiSetting>; provider: AiProviderStatus }> {
    const data = await this.api.request('GET', 'ai/connection');
    const settings = object(data.settings);
    const tasks = {} as Record<AiTask, AiSetting>;
    for (const task of Object.keys(aiTasks) as AiTask[]) {
      const row = object(settings[task]);
      tasks[task] = { model: text(row.model), reasoning: text(row.reasoning) };
    }
    return { status: text(data.status), tasks, provider: providerStatus(data.provider) };
  }

  async saveProvider(mode: AiMode, config?: { provider: ApiProvider; model: string; api_key: string }): Promise<AiProviderStatus> {
    return providerStatus(await this.api.request('PUT', 'ai/provider', { mode, ...config }));
  }

  async removeApiKey(): Promise<AiProviderStatus> {
    return providerStatus(await this.api.request('DELETE', 'ai/provider/key'));
  }

  async models(): Promise<AiModel[]> {
    const data = await this.api.request('GET', 'ai/models');
    return list(data.models).map(object).flatMap(row => {
      if (row.supported !== true || !row.capabilities) return [];
      const levels = list(object(row.capabilities).reasoning_levels).map(text);
      const id = text(row.slug);
      return levels.length ? [{ id, name: typeof row.display_name === 'string' && row.display_name ? row.display_name : id, reasoning: levels }] : [];
    });
  }

  async saveSetting(task: AiTask, setting: AiSetting): Promise<void> {
    await this.api.request('PATCH', `ai/settings/${task}`, setting);
  }

  async pending(): Promise<PendingAiRequest[]> {
    const data = await this.api.request('GET', 'ai/requests');
    return list(data.requests).map(value => {
      const row = object(value);
      return { id: text(row.id), model: text(row.model), createdAt: number(row.created_at), recoverAfter: number(row.recover_after) };
    });
  }

  async recover(id: string): Promise<void> {
    await this.api.request('POST', `ai/requests/${encodeURIComponent(id)}/recover`, { accept_duplicate_usage: true });
  }

  async threads(subject: ChatSubject): Promise<ChatThread[]> {
    const data = await this.api.request('GET', 'chats');
    return list(data.threads).filter(item => {
      const row = object(item);
      return 'concept_id' in subject ? row.concept_id === subject.concept_id : row.evaluation_id === subject.evaluation_id;
    }).map(thread);
  }

  async createThread(subject: ChatSubject): Promise<ChatThread> {
    return thread(await this.api.request('POST', 'chats', subject));
  }

  async readThread(id: string): Promise<ChatMessage[]> {
    const data = await this.api.request('GET', `chats/${encodeURIComponent(id)}`);
    return list(data.messages).map(value => {
      const row = object(value);
      if (row.role !== 'user' && row.role !== 'assistant') throw new Error('Reka returned an unknown chat message.');
      return { id: text(row.id), role: row.role, content: text(row.content) };
    });
  }

  async deleteThread(id: string): Promise<void> {
    await this.api.request('DELETE', `chats/${encodeURIComponent(id)}`);
  }

  async reply(id: string, input: ChatInput, signal: AbortSignal, onDelta: (text: string) => void): Promise<ChatMessage> {
    const response = await this.api.openStream(`chats/${encodeURIComponent(id)}/messages`, input, signal);
    return readReply(response.body!, onDelta);
  }
}

export async function readReply(body: ReadableStream<Uint8Array>, onDelta: (text: string) => void): Promise<ChatMessage> {
  const reader = body.getReader();
  const decoder = new TextDecoder();
  let buffer = '';
  let kind = '';
  let data: string[] = [];
  let content = '';
  try {
    for (;;) {
      const chunk = await reader.read();
      if (chunk.done) break;
      buffer += decoder.decode(chunk.value, { stream: true });
      let end: number;
      while ((end = buffer.indexOf('\n')) >= 0) {
        const line = buffer.slice(0, end).replace(/\r$/, '');
        buffer = buffer.slice(end + 1);
        if (line.startsWith('event:')) kind = line.slice(6).trim();
        else if (line.startsWith('data:')) data.push(line.slice(5).trimStart());
        else if (!line) {
          if (kind === 'delta' || kind === 'error' || kind === 'done') {
            const payload = object(JSON.parse(data.join('\n')));
            if (kind === 'error') throw new ChatStreamError(text(payload.code));
            if (kind === 'done') return { role: 'assistant', id: text(payload.id), content };
            const delta = text(payload.text);
            content += delta;
            onDelta(delta);
          }
          kind = '';
          data = [];
        }
      }
    }
    throw new Error('The reply was interrupted. Check the conversation before trying again.');
  } finally {
    void reader.cancel().catch(() => {});
    reader.releaseLock();
  }
}
