// Package audio provides pure Go digital signal processing (DSP), RIFF WAV encoding
// and decoding, linear interpolation resampling, and acoustic conditioning utilities
// for the speech recognition subsystem.
//
// # Acoustic Conditioning Pipeline
//
// Raw audio ingested from web browsers or mobile devices (often encoded in WebM, Opus,
// or non-standard PCM) is processed through a strict conditioning pipeline:
//
//  1. Format Ingestion & Decoding: Direct pure-Go RIFF WAV decoding for standard PCM streams;
//     automatic fallback to FFmpeg subprocess transcoding for compressed formats (WebM, Opus, AAC).
//  2. Resampling: Pure Go linear interpolation resampling to 16,000 Hz mono float32,
//     the native sampling format required by Whisper speech recognition models.
//  3. DC Offset Removal (RemoveDC): Calculates the arithmetic mean across all samples and
//     subtracts it from each sample. This eliminates hardware bias voltages and ground loop
//     offsets that distort energy-based Voice Activity Detection (VAD).
//  4. Bounded Peak Normalization (PeakNormalize): Computes the maximum absolute sample amplitude
//     and scales the waveform to 0.95 peak amplitude (-0.45 dBFS headroom). A strict gain ceiling
//     of +12 dB (~3.981x) is enforced to prevent quiet room background noise or mic hiss from
//     being amplified to full scale, which would trigger false VAD detections and Whisper
//     hallucination loops. Hard clipping clamps samples to [-1.0, +1.0].
//
// # WAV RIFF Format
//
// Native encoding and decoding operate on canonical 16-bit linear signed PCM with little-endian
// byte layout and standard 44-byte RIFF headers.
//
// # Thread Safety
//
// Pure DSP conditioning functions (RemoveDC, PeakNormalize, Resample) mutate the provided
// sample slice in place and require caller synchronization if slices are shared across goroutines.
// StandardProcessor is stateless and safe for concurrent use across goroutines.
package audio
