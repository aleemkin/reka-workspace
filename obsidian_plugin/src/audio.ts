/** Device audio only. No provider credentials or persistent recordings. */
export class Recorder {
  private recorder?: MediaRecorder;
  private stream?: MediaStream;
  private pending?: Promise<Blob>;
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
      void this.pending.catch(() => {}); // stop() still receives the error; avoid an unhandled rejection before then.
      // The view handles the duration limit and invokes stop, so it can display the saved recording.
      recorder.start(1000);
    } catch (error) { stream.getTracks().forEach(track => track.stop()); throw error; }
  }
  async stop(): Promise<Blob> {
    if (!this.recorder || !this.pending) throw new Error('No recording is active.');
    const pending = this.pending;
    if (this.recorder.state !== 'inactive') this.recorder.stop();
    return pending;
  }
  cancel(): void {
    if (this.recorder && this.recorder.state !== 'inactive') this.recorder.stop();
    this.release(); this.recorder = undefined; this.pending = undefined;
  }
  private release(): void {
    this.stream?.getTracks().forEach(track => track.stop()); this.stream = undefined;
  }
}
export class Speaker {
  stop(): void { globalThis.speechSynthesis?.cancel(); }
  speak(text: string, voiceURI: string, rate: number, allowRemote: boolean): void {
    this.stop();
    if (!globalThis.speechSynthesis) throw new Error('Speech playback is unavailable on this device.');
    const voices = speechSynthesis.getVoices();
    const allowed = voices.filter(voice => allowRemote || voice.localService);
    const voice = allowed.find(voice => voice.voiceURI === voiceURI) ?? allowed.find(voice => voice.lang.startsWith(navigator.language.split('-')[0]!)) ?? allowed[0];
    if (!voice) throw new Error('No permitted voice is available yet. Install a device voice, or enable remote voices in speech settings.');
    const utterance = new SpeechSynthesisUtterance(text);
    utterance.voice = voice; utterance.rate = Math.max(.5, Math.min(2, rate));
    speechSynthesis.speak(utterance);
  }
}
