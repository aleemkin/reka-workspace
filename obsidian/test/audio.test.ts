import test from 'node:test';
import assert from 'node:assert/strict';
import { StreamingWav } from '../src/audio/speech';
import { RekaApi } from '../src/api/client';

test('recording upload preserves bytes and only sends credentials to the Reka API', async () => {
  const prior = globalThis.fetch;
  const bytes = new Uint8Array([0, 255, 1]);
  const digest = Buffer.from(await crypto.subtle.digest('SHA-256', bytes)).toString('hex');
  const url = 'https://aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.r2.cloudflarestorage.com/bucket/key?X-Amz-Signature=test';
  const requests: string[] = [];
  globalThis.fetch = (async (input: URL, init: RequestInit) => {
    requests.push('PUT storage');
    assert.equal(String(input), url);
    assert.equal(init.credentials, 'omit');
    assert.equal(init.redirect, 'error');
    assert.deepEqual(init.headers, { 'If-None-Match': '*' });
    assert.deepEqual(new Uint8Array(init.body as ArrayBuffer), bytes);
    return new Response(null, { status: 412 });
  }) as typeof fetch;
  try {
    const api = new RekaApi(async request => {
      if (request.method === 'PUT') {
        requests.push('PUT transport');
        assert.equal(request.headers.Authorization, undefined);
        assert.deepEqual(request.headers, { 'If-None-Match': '*' });
        return { status: 200, json: null };
      }
      requests.push(new URL(request.url).pathname);
      assert.equal(request.headers.Authorization, 'Bearer token');
      if (request.url.endsWith('/confirm')) {
        assert.deepEqual(JSON.parse(request.body as string), { key: 'key' });
        return { status: 202, json: { pipeline_state: 'received' } };
      }
      assert.deepEqual(JSON.parse(request.body as string), { size: 3, sha256: digest });
      return { status: 200, json: { url, key: 'key' } };
    }, () => 'token');
    assert.deepEqual(await api.uploadRecording('attempts/attempt', new Blob([bytes])), { pipeline_state: 'received' });
    assert.deepEqual(requests, ['/api/v1/attempts/attempt/recording', 'PUT storage', '/api/v1/attempts/attempt/recording/confirm']);
    globalThis.fetch = (async () => { throw new TypeError('CORS'); }) as typeof fetch;
    assert.deepEqual(await api.uploadRecording('attempts/attempt', new Blob([bytes])), { pipeline_state: 'received' });
    assert.deepEqual(requests.slice(-3), ['/api/v1/attempts/attempt/recording', 'PUT transport', '/api/v1/attempts/attempt/recording/confirm']);
    const unsafe = new RekaApi(async () => ({ status: 200, json: { url: 'https://other.example/key?X-Amz-Signature=test', key: 'key' } }), () => 'token');
    await assert.rejects(unsafe.uploadRecording('attempts/attempt', new Blob([bytes])), /Invalid recording upload/);
    assert.equal(requests.length, 6);
  } finally {
    globalThis.fetch = prior;
  }
});

test('streaming WAV emits samples as they arrive across split headers and odd chunks', () => {
  const bytes = Buffer.alloc(50);
  bytes.write('RIFF', 0); bytes.write('WAVEfmt ', 8); bytes.writeUInt32LE(16, 16);
  bytes.writeUInt16LE(1, 20); bytes.writeUInt16LE(1, 22); bytes.writeUInt32LE(24000, 24);
  bytes.writeUInt16LE(16, 34); bytes.write('data', 36);
  bytes.set([1, 2, 3, 4, 5, 6], 44);
  const input = new Uint8Array(bytes.buffer, bytes.byteOffset, bytes.byteLength);
  const wav = new StreamingWav();
  assert.deepEqual([...wav.push(input.subarray(0, 39))], []);
  assert.deepEqual([...wav.push(input.subarray(39, 47))], [1, 2]);
  assert.equal(wav.complete(), false);
  assert.deepEqual([...wav.push(input.subarray(47))], [3, 4, 5, 6]);
  assert.equal(wav.complete(), true);
  bytes.writeUInt16LE(2, 22);
  assert.throws(() => new StreamingWav().push(input), /unsupported audio format/);
});
