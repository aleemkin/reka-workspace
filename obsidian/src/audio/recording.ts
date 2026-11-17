/**
 * Recorder wraps the browser MediaRecorder and Web Audio API AnalyserNode
 * to capture spoken answers and provide real-time waveform visualization data.
 */
export class Recorder {
  private recorder?: MediaRecorder;
  private stream?: MediaStream;
  private pending?: Promise<Blob>;
  private meter?: { context: AudioContext; analyser: AnalyserNode; samples: Float32Array<ArrayBuffer> };
  async start(): Promise<void> {
    if (!navigator.mediaDevices?.getUserMedia || typeof MediaRecorder === 'undefined') throw new Error('This Obsidian device does not support microphone recording.');
    const stream = await navigator.mediaDevices.getUserMedia({ audio: { channelCount: 1, echoCancellation: true } });
    try {
      const mime = ['audio/webm;codecs=opus', 'audio/mp4', 'audio/ogg;codecs=opus'].find(type => MediaRecorder.isTypeSupported(type));
      if (!mime) throw new Error('No supported recording format is available.');
      const recorder = new MediaRecorder(stream, { mimeType: mime });
      this.stream = stream; this.recorder = recorder;
      const chunks: Blob[] = [];
      this.pending = new Promise<Blob>((resolve, reject) => {
        recorder.ondataavailable = event => { if (event.data.size) chunks.push(event.data); };
        recorder.onerror = () => { this.release(); reject(new Error('Recording failed. Try again.')); };
        recorder.onstop = () => { this.release(); resolve(new Blob(chunks, { type: recorder.mimeType })); };
      });
      void this.pending.catch(() => {});

      recorder.start(1000);
    } catch (error) { stream.getTracks().forEach(track => track.stop()); throw error; }
  }
  async stop(): Promise<Blob> {
    if (!this.recorder || !this.pending) throw new Error('No recording is active.');
    const pending = this.pending;
    if (this.recorder.state !== 'inactive') this.recorder.stop();
    return pending;
  }
  startMeter(): void {
    if (!this.stream || this.meter || typeof AudioContext === 'undefined') return;
    let context: AudioContext | undefined;
    try {
      context = new AudioContext();
      const analyser = context.createAnalyser();
      analyser.fftSize = 512;
      context.createMediaStreamSource(this.stream).connect(analyser);
      this.meter = { context, analyser, samples: new Float32Array(analyser.fftSize) };
      void context.resume().catch(() => {});
    } catch {
      if (context) void context.close().catch(() => {});
    }
  }
  waveform(): Float32Array<ArrayBuffer> | undefined {
    const meter = this.meter;
    if (!meter || meter.context.state !== 'running') return;
    meter.analyser.getFloatTimeDomainData(meter.samples);
    return meter.samples;
  }
  cancel(): void {
    if (this.recorder && this.recorder.state !== 'inactive') this.recorder.stop();
    this.release(); this.recorder = undefined; this.pending = undefined;
  }
  private release(): void {
    const meter = this.meter;
    this.meter = undefined;
    if (meter) void meter.context.close().catch(() => {});
    this.stream?.getTracks().forEach(track => track.stop()); this.stream = undefined;
  }
}
type SpeechEngine = (target: string, rate: number, finish: (error?: Error) => void) => () => void;

export class Speaker {
  private current?: { text: string; stop: () => void };
  constructor(private onChange: (() => void) | undefined, private onError: (error: Error) => void, private engine: SpeechEngine) {}

  isPlaying(text: string): boolean { return this.current?.text === text; }
  stop(): void {
    const current = this.current;
    if (!current) return;
    this.current = undefined;
    current.stop();
    this.onChange?.();
  }

  speak(text: string, rate: number): void {
    this.stop();
    const playback = { text, stop: () => {} };
    this.current = playback;
    try {
      playback.stop = this.engine(text, Math.max(.5, Math.min(2, rate)), error => {
        if (this.current !== playback) return;
        this.current = undefined;
        this.onChange?.();
        if (error) this.onError(error);
      });
    } catch (error) {
      if (this.current === playback) this.current = undefined;
      throw error;
    }
    if (this.current === playback) this.onChange?.();
  }
}
