// Package vad implements Voice Activity Detection (VAD) using frame-level
// RMS energy thresholds, zero-crossing rates (ZCR), adaptive noise floor calibration,
// and hangover bridging.
package vad

import "math"

// Segment marks an active speech interval with millisecond offsets.
type Segment struct {
	StartMS int `json:"start_ms"`
	EndMS   int `json:"end_ms"`
}

// Result holds the output of the voice activity detection pipeline.
type Result struct {
	Segments         []Segment `json:"segments"`
	SpeechMS         int       `json:"speech_ms"`
	LeadingSilenceMS int       `json:"leading_silence_ms"`
	TrimmedSamples   []float32 `json:"-"`
}

// Config contains parameters for energy and zero-crossing rate VAD.
type Config struct {
	SampleRate   int     // Typically 16000 Hz
	FrameSizeMS  int     // Window duration in ms (typically 30 ms)
	HangoverMS   int     // Hangover bridging window in ms (typically 300 ms)
	MinSpeechMS  int     // Minimum utterance duration threshold (typically 250 ms)
	PaddingMS    int     // Audio padding retained around speech (typically 200 ms)
	MinEnergyThr float32 // Minimum RMS energy floor (typically 0.012)
}

// DefaultConfig returns the baseline voice activity detection configuration.
func DefaultConfig() Config {
	return Config{
		SampleRate:   16000,
		FrameSizeMS:  30,
		HangoverMS:   300,
		MinSpeechMS:  250,
		PaddingMS:    200,
		MinEnergyThr: 0.012,
	}
}

// Detect analyzes 16 kHz mono float32 audio and segments contiguous speech intervals.
func Detect(samples []float32, cfg Config) Result {
	if cfg.SampleRate <= 0 {
		cfg.SampleRate = 16000
	}
	if cfg.FrameSizeMS <= 0 {
		cfg.FrameSizeMS = 30
	}
	if cfg.HangoverMS <= 0 {
		cfg.HangoverMS = 300
	}
	if cfg.MinSpeechMS <= 0 {
		cfg.MinSpeechMS = 250
	}
	if cfg.PaddingMS <= 0 {
		cfg.PaddingMS = 200
	}
	if cfg.MinEnergyThr <= 0 {
		cfg.MinEnergyThr = 0.012
	}

	frameLen := cfg.SampleRate * cfg.FrameSizeMS / 1000
	if frameLen <= 0 || len(samples) < frameLen {
		return Result{
			Segments:         nil,
			SpeechMS:         0,
			LeadingSilenceMS: len(samples) * 1000 / cfg.SampleRate,
			TrimmedSamples:   samples,
		}
	}

	numFrames := len(samples) / frameLen
	isSpeech := make([]bool, numFrames)

	// Step 1: Noise floor calibration over the initial ~150 ms
	initFrames := 5
	if initFrames > numFrames {
		initFrames = numFrames
	}
	var initEnergy float64
	for i := 0; i < initFrames; i++ {
		start := i * frameLen
		initEnergy += frameRMS(samples[start : start+frameLen])
	}
	noiseFloor := float32(initEnergy / float64(initFrames))
	if noiseFloor < 0.002 {
		noiseFloor = 0.002
	}

	speechEnergyThr := noiseFloor * 2.5
	if speechEnergyThr < cfg.MinEnergyThr {
		speechEnergyThr = cfg.MinEnergyThr
	}

	// Step 2: Per-frame RMS energy and ZCR classification
	for i := 0; i < numFrames; i++ {
		start := i * frameLen
		frame := samples[start : start+frameLen]
		rms := float32(frameRMS(frame))
		zcr := frameZCR(frame)

		if rms > speechEnergyThr || (rms > speechEnergyThr*0.65 && zcr > 0.15) {
			isSpeech[i] = true
		} else {
			noiseFloor = noiseFloor*0.95 + rms*0.05
			speechEnergyThr = noiseFloor * 2.5
			if speechEnergyThr < cfg.MinEnergyThr {
				speechEnergyThr = cfg.MinEnergyThr
			}
		}
	}

	// Step 3: Hangover bridging for intra-word stop consonants
	hangoverFrames := cfg.HangoverMS / cfg.FrameSizeMS
	hangoverCounter := 0
	for i := 0; i < numFrames; i++ {
		if isSpeech[i] {
			hangoverCounter = hangoverFrames
		} else if hangoverCounter > 0 {
			isSpeech[i] = true
			hangoverCounter--
		}
	}

	// Step 4: Extract contiguous candidate segments and filter by MinSpeechMS
	minFrames := cfg.MinSpeechMS / cfg.FrameSizeMS
	var segments []Segment
	inSegment := false
	segStart := 0

	for i := 0; i < numFrames; i++ {
		if isSpeech[i] {
			if !inSegment {
				inSegment = true
				segStart = i
			}
		} else {
			if inSegment {
				inSegment = false
				if (i - segStart) >= minFrames {
					segments = append(segments, Segment{
						StartMS: segStart * cfg.FrameSizeMS,
						EndMS:   i * cfg.FrameSizeMS,
					})
				}
			}
		}
	}
	if inSegment && (numFrames-segStart) >= minFrames {
		segments = append(segments, Segment{
			StartMS: segStart * cfg.FrameSizeMS,
			EndMS:   numFrames * cfg.FrameSizeMS,
		})
	}

	totalSpeechMS := 0
	leadingSilenceMS := len(samples) * 1000 / cfg.SampleRate
	if len(segments) > 0 {
		leadingSilenceMS = segments[0].StartMS
		for _, seg := range segments {
			totalSpeechMS += (seg.EndMS - seg.StartMS)
		}
	}

	// Step 5: Trim samples with safety padding
	trimmed := samples
	if len(segments) > 0 {
		firstMS := max(0, segments[0].StartMS-cfg.PaddingMS)
		lastMS := min(len(samples)*1000/cfg.SampleRate, segments[len(segments)-1].EndMS+cfg.PaddingMS)
		startSample := max(0, firstMS*cfg.SampleRate/1000)
		endSample := min(len(samples), lastMS*cfg.SampleRate/1000)
		if endSample > startSample {
			trimmed = samples[startSample:endSample]
		}
	}

	return Result{
		Segments:         segments,
		SpeechMS:         totalSpeechMS,
		LeadingSilenceMS: leadingSilenceMS,
		TrimmedSamples:   trimmed,
	}
}

func frameRMS(frame []float32) float64 {
	if len(frame) == 0 {
		return 0
	}
	var sum float64
	for _, s := range frame {
		sum += float64(s * s)
	}
	return math.Sqrt(sum / float64(len(frame)))
}

func frameZCR(frame []float32) float64 {
	if len(frame) < 2 {
		return 0
	}
	crossings := 0
	for i := 1; i < len(frame); i++ {
		if (frame[i] >= 0 && frame[i-1] < 0) || (frame[i] < 0 && frame[i-1] >= 0) {
			crossings++
		}
	}
	return float64(crossings) / float64(len(frame)-1)
}
