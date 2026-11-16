import assert from 'node:assert/strict';
import { test } from 'node:test';
import { RekaApi } from '../src/api/client';
import { LearningAi, readReply } from '../src/api/learning-ai';

function stream(data: string, stride = 7): ReadableStream<Uint8Array> {
  const bytes = new TextEncoder().encode(data);
  return new ReadableStream({
    start(controller) {
      for (let offset = 0; offset < bytes.length; offset += stride) controller.enqueue(bytes.slice(offset, offset + stride));
      controller.close();
    },
  });
}

test('chat reads split UTF-8 event frames, ignores heartbeats and waits for saved reply', async () => {
  const deltas: string[] = [];
  const reply = await readReply(stream('event: ready\r\ndata: {"id":"msg"}\r\n\r\n' +
    'event: heartbeat\ndata: {"waiting":true}\n\nevent: delta\ndata: {"text":"Recall あ"}\n\n' +
    'event: delta\ndata: {"text":" aloud."}\n\nevent: done\ndata: {"id":"msg:answer"}\n\n', 1),
  delta => deltas.push(delta));
  assert.deepEqual(deltas, ['Recall あ', ' aloud.']);
  assert.deepEqual(reply, { id: 'msg:answer', role: 'assistant', content: 'Recall あ aloud.' });
});

test('chat rejects an incomplete stream', async () => {
  await assert.rejects(readReply(stream('event: delta\ndata: {"text":"partial"}\n\n'), () => {}), /interrupted/);
});

test('chat stream carries the Reka token only to its API and disallows redirecting', async t => {
  const mock = t.mock.method(globalThis, 'fetch', async (url: URL, options: RequestInit) => {
    assert.match(url.pathname, /^\/api\/v1\/chats\/thread\/messages$/);
    assert.equal(options.redirect, 'error');
    assert.equal(options.credentials, 'omit');
    assert.deepEqual(options.headers, { Accept: 'text/event-stream', 'Content-Type': 'application/json', Authorization: 'Bearer fixture' });
    assert.deepEqual(JSON.parse(String(options.body)), { id: 'original', content: 'Explain spacing.' });
    return new Response(stream('event: delta\ndata: {"text":"Reply"}\n\nevent: done\ndata: {"id":"msg:answer"}\n\n'),
      { headers: { 'Content-Type': 'text/event-stream' } });
  });
  const api = new RekaApi(async () => { throw new Error('Expected streaming transport'); }, () => 'fixture');
  const controller = new AbortController();
  const client = new LearningAi(api);
  const reply = await client.reply('thread', { id: 'original', content: 'Explain spacing.' }, controller.signal, () => {});
  assert.equal(reply.content, 'Reply');
  await assert.rejects(api.openStream('https://elsewhere.invalid/', {}, controller.signal), /invalid api route/i);
  assert.equal(mock.mock.callCount(), 1);
});

test('recovery posts the selected request ID with explicit usage acknowledgement and picks only eligible task models', async () => {
  const ai = new LearningAi(new RekaApi(async request => {
    const path = new URL(request.url).pathname;
    if (path.endsWith('/ai/models')) {
      return { status: 200, json: { models: [
        { slug: 'available', display_name: 'Available', supported: true, capabilities: { reasoning_levels: ['low', 'high'] } },
        { slug: 'unavailable', supported: false },
      ] } };
    }
    assert.equal(path, '/api/v1/ai/requests/request%2Fid/recover');
    assert.equal(request.method, 'POST');
    assert.deepEqual(JSON.parse(String(request.body)), { accept_duplicate_usage: true });
    return { status: 200, json: { recovered: true } };
  }, () => 'fixture'));
  assert.deepEqual(await ai.models(), [{ id: 'available', name: 'Available', reasoning: ['low', 'high'] }]);
  await ai.recover('request/id');
});
