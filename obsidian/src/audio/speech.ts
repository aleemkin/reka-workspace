import { RekaApi, text } from '../api/client';

export const speechVoices = { alba: 'Alba', mary: 'Mary', vera: 'Vera', anna: 'Anna', marius: 'Marius', charles: 'Charles' };
const maxBytes = 12 * 1024 * 1024;
const sampleRate = 24000;

export class SpeechPlayback {
  private readonly cache = new Map<string, Uint8Array[]>();
  private bytes = 0;
  private stop?: () => void;

  constructor(private readonly api: RekaApi) {}

  clear(): void {
    this.stop?.();
    this.cache.clear();
    this.bytes = 0;
  }

  play = (target: string, rate: number, finish: (error?: Error) => void): (() => void) => {
    this.stop?.();
    const [kind, attempt] = target.split(':', 2);
    const route = `attempts/${encodeURIComponent(attempt ?? '')}/speech`;
    if (typeof AudioContext === 'undefined') throw new Error('This device does not support Web Audio playback.');
    const context = new AudioContext();
    const abort = new AbortController();
    const nodes = new Set<AudioBufferSourceNode>();
    let next = 0;
    let finished = false;
    let stopped = false;
    let timer: ReturnType<typeof setTimeout>;
    const stop = () => {
      if (stopped) return;
      stopped = true;
      clearTimeout(timer);
      abort.abort();
      for (const node of nodes) node.stop();
      nodes.clear();
      void context.close().catch(() => {});
      if (this.stop === interrupt) this.stop = undefined;
    };
    const end = (error?: Error) => {
      if (stopped) return;
      stop();
      finish(error);
    };
    const interrupt = () => end();
    this.stop = interrupt;
    timer = setTimeout(() => end(new Error('Read aloud timed out while receiving audio.')), 78000);

    const schedule = (bytes: Uint8Array) => {
      if (stopped || !bytes.length) return;
      const data = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
      const buffer = context.createBuffer(1, bytes.length / 2, sampleRate);
      const channel = buffer.getChannelData(0);
      for (let i = 0; i < channel.length; i++) channel[i] = data.getInt16(i * 2, true) / 32768;
      const node = context.createBufferSource();
      node.buffer = buffer;
      node.playbackRate.value = rate;
      node.connect(context.destination);
      node.onended = () => {
        nodes.delete(node);
        node.disconnect();
        if (finished && !nodes.size) end();
      };
      nodes.add(node);
      next = Math.max(next, context.currentTime + 0.04);
      node.start(next);
      next += buffer.duration / rate;
    };

    const run = async () => {
      await context.resume();
      if (stopped) return;
      context.onstatechange = () => {
        if (!stopped && context.state !== 'running') end(new Error('Device audio playback was interrupted.'));
      };
      const key = (revision: string) => `${target}:${revision}`;

      const currentRevision = await this.api.speechRevision(`${route}?kind=${kind}`, abort.signal);
      if (stopped) return;
      const cached = this.cache.get(key(currentRevision));
      if (cached) {
        for (const chunk of cached) schedule(chunk);
      } else {
        const response = await this.api.openSpeech(route, { kind }, abort.signal);
        const reader = response.body!.getReader();
        const decoder = new TextDecoder();
        const wav = new StreamingWav();
        let pending = '';
        let revision = '';
        let complete = false;
        let size = 0;
        const chunks: Uint8Array[] = [];
        try {
          while (!complete) {
            const frame = await reader.read();
            if (stopped) return;
            if (frame.done) break;
            pending += decoder.decode(frame.value, { stream: true });
            let newline = pending.indexOf('\n');
            while (newline >= 0 && !complete) {
              const event = JSON.parse(pending.slice(0, newline)) as { revision?: string; audio?: string; done?: boolean };
              pending = pending.slice(newline + 1);
              if (!revision) revision = text(event.revision);
              else if (event.audio) {
                const pcm = wav.push(Uint8Array.from(atob(event.audio), character => character.charCodeAt(0)));
                if (pcm.length) {
                  size += pcm.length;
                  if (size > maxBytes) throw new Error('Read aloud exceeded the playback limit.');
                  chunks.push(pcm);
                  schedule(pcm);
                }
              } else if (event.done) complete = true;
              newline = pending.indexOf('\n');
            }
            if (pending.length > 35000) throw new Error('Reka returned an invalid audio frame.');
          }
        } finally {
          await reader.cancel().catch(() => {});
        }
        if (!complete || !size || !wav.complete()) throw new Error('The audio stream ended before playback was ready. Try again.');
        this.remember(key(revision), chunks, size);
      }
      clearTimeout(timer);
      finished = true;
      if (!nodes.size) end();
    };
    void run().catch((error: unknown) => end(error instanceof Error ? error : new Error('Read aloud failed.')));
    return stop;
  };

  preview(voice: string, finish: (error?: Error) => void): () => void {
    this.stop?.();
    if (typeof AudioContext === 'undefined') throw new Error('This device does not support Web Audio playback.');
    const context = new AudioContext();
    const abort = new AbortController();
    const timer = setTimeout(() => end(new Error('The voice preview timed out.')), 15000);
    const end = (error?: Error) => {
      if (abort.signal.aborted) return;
      abort.abort();
      clearTimeout(timer);
      if (this.stop === interrupt) this.stop = undefined;
      void context.close().catch(() => {});
      finish(error);
    };
    const interrupt = () => end();
    this.stop = interrupt;
    void (async () => {
      await context.resume();
      const audio = await this.api.speechPreview(voice, abort.signal);
      const buffer = await context.decodeAudioData(await audio.arrayBuffer());
      if (abort.signal.aborted) return;
      const source = context.createBufferSource();
      source.buffer = buffer;
      source.connect(context.destination);
      source.onended = interrupt;
      context.onstatechange = () => {
        if (!abort.signal.aborted && context.state !== 'running') end(new Error('Device audio playback was interrupted.'));
      };
      clearTimeout(timer);
      source.start();
    })().catch((error: unknown) => end(error instanceof Error ? error : new Error('Could not play the voice preview.')));
    return interrupt;
  }

  private remember(key: string, chunks: Uint8Array[], size: number): void {
    const previous = this.cache.get(key);
    if (previous) this.bytes -= previous.reduce((total, chunk) => total + chunk.length, 0);
    this.cache.delete(key);
    while (this.bytes + size > maxBytes) {
      const first = this.cache.keys().next().value as string;
      this.bytes -= this.cache.get(first)!.reduce((total, chunk) => total + chunk.length, 0);
      this.cache.delete(first);
    }
    this.cache.set(key, chunks);
    this.bytes += size;
  }
}

export class StreamingWav {
  private header = true;
  private tail: Uint8Array = new Uint8Array();
  push(bytes: Uint8Array): Uint8Array {
    const combined = new Uint8Array(this.tail.length + bytes.length);
    combined.set(this.tail);
    combined.set(bytes, this.tail.length);
    let offset = 0;
    if (this.header) {
      if (combined.length < 44) {
        this.tail = combined;
        return new Uint8Array();
      }
      const data = new DataView(combined.buffer);
      if (data.getUint32(0) !== 0x52494646 || data.getUint32(8) !== 0x57415645 ||
        data.getUint32(12) !== 0x666d7420 || data.getUint32(16, true) !== 16 ||
        data.getUint16(20, true) !== 1 || data.getUint16(22, true) !== 1 ||
        data.getUint32(24, true) !== sampleRate || data.getUint16(34, true) !== 16 ||
        data.getUint32(36) !== 0x64617461) throw new Error('Reka returned an unsupported audio format.');
      offset = 44;
      this.header = false;
    }
    const end = combined.length - (combined.length - offset) % 2;
    this.tail = combined.slice(end);
    return combined.slice(offset, end);
  }
  complete(): boolean { return !this.header && this.tail.length === 0; }
}
