import test from 'node:test';
import assert from 'node:assert/strict';
import { Speaker, Recorder } from '../src/audio';
import { RekaApi, ApiError } from '../src/api';

test('recording uses a supported format and releases device tracks', async () => {
  let stopped = 0;
  const navigatorDescriptor = Object.getOwnPropertyDescriptor(globalThis, 'navigator');
  const recorderDescriptor = Object.getOwnPropertyDescriptor(globalThis, 'MediaRecorder');
  class FakeRecorder {
    static isTypeSupported(type: string) { return type === 'audio/mp4'; }
    state = 'inactive'; mimeType = 'audio/mp4';
    ondataavailable?: (event: { data: Blob }) => void; onstop?: () => void;
    constructor(_stream: unknown, options: { mimeType: string }) { assert.equal(options.mimeType, 'audio/mp4'); }
    start() { this.state = 'recording'; }
    stop() { this.state = 'inactive'; this.ondataavailable?.({ data: new Blob(['recording']) }); this.onstop?.(); }
  }
  Object.defineProperty(globalThis, 'navigator', { configurable: true, value: { mediaDevices: { getUserMedia: async () => ({ getTracks: () => [{ stop: () => { stopped++; } }] }) } } });
  Object.defineProperty(globalThis, 'MediaRecorder', { configurable: true, value: FakeRecorder });
  try {
    const recorder = new Recorder(); await recorder.start(); const audio = await recorder.stop();
    assert.equal(audio.type, 'audio/mp4'); assert.equal(await audio.text(), 'recording'); assert.equal(stopped, 1);
  } finally {
    if (navigatorDescriptor) Object.defineProperty(globalThis, 'navigator', navigatorDescriptor); else Reflect.deleteProperty(globalThis, 'navigator');
    if (recorderDescriptor) Object.defineProperty(globalThis, 'MediaRecorder', recorderDescriptor); else Reflect.deleteProperty(globalThis, 'MediaRecorder');
  }
});

test('TTS cannot select a remote voice without consent', () => {
  const descriptor = Object.getOwnPropertyDescriptor(globalThis, 'speechSynthesis');
  let spoken = false;
  Object.defineProperty(globalThis, 'speechSynthesis', { configurable: true, value: { cancel() {}, getVoices: () => [{ voiceURI: 'remote', localService: false, lang: 'en' }], speak() { spoken = true; } } });
  try { assert.throws(() => new Speaker().speak('Question', 'remote', 1, false), /No permitted voice/); assert.equal(spoken, false); }
  finally { if (descriptor) Object.defineProperty(globalThis, 'speechSynthesis', descriptor); else Reflect.deleteProperty(globalThis, 'speechSynthesis'); }
});

test('audio transport preserves bytes, content type and submission identity', async () => {
  const bytes = new Uint8Array([0, 255, 1]).buffer;
  const api = new RekaApi(async request => {
    assert.equal(request.body, bytes); assert.equal(request.headers['Content-Type'], 'audio/webm');
    assert.equal(request.headers['Idempotency-Key'], 'attempt'); assert.equal(request.headers.Authorization, 'Bearer token');
    return { status: 202, json: { status: 'processing' } };
  }, () => 'token');
  await api.request('POST', 'attempts/attempt/audio', undefined, true, { data: bytes, type: 'audio/webm', key: 'attempt' });
});

test('scope conflicts preserve the authorized pending identity for explicit resolution', async () => {
  const api = new RekaApi(async () => ({ status: 409, json: { scope_conflict: true, attempt_id: 'pending' } }), () => 'token');
  await assert.rejects(api.request('POST', 'vaults/v/practice/acquire', {}), (error: unknown) => error instanceof ApiError && error.data?.attempt_id === 'pending');
});
