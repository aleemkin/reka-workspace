package audio

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math"
)

// AudioFormat represents the WAV format tag.
const (
	FormatPCM   = 1 // Linear Pulse Code Modulation (integer representation)
	FormatFloat = 3 // IEEE 754 32-bit floating-point representation
)

// DecodeWAV parses a RIFF/WAVE stream from r, downmixes all channels to mono,
// and returns normalized float32 samples in the range [-1.0, 1.0] with the native sample rate.
func DecodeWAV(r io.Reader) (samples []float32, sampleRate int, err error) {
	raw, err := io.ReadAll(io.LimitReader(r, DefaultMaxBytes+1))
	if err != nil {
		return nil, 0, err
	}
	if int64(len(raw)) > DefaultMaxBytes {
		return nil, 0, ErrAudioTooLarge
	}
	if len(raw) < 12 || string(raw[:4]) != "RIFF" || string(raw[8:12]) != "WAVE" {
		return nil, 0, errors.New("invalid WAV header")
	}
	declared := uint64(binary.LittleEndian.Uint32(raw[4:8])) + 8
	if declared > uint64(len(raw)) || declared < 12 {
		return nil, 0, errors.New("truncated WAV container")
	}
	raw = raw[:int(declared)]
	var format, channels, bits, align uint16
	var rate uint32
	foundFmt := false
	var data []byte
	for pos := 12; pos+8 <= len(raw); {
		id := string(raw[pos : pos+4])
		size := uint64(binary.LittleEndian.Uint32(raw[pos+4 : pos+8]))
		pos += 8
		if size > uint64(len(raw)-pos) {
			return nil, 0, errors.New("truncated WAV chunk")
		}
		chunk := raw[pos : pos+int(size)]
		switch id {
		case "fmt ":
			if foundFmt || len(chunk) < 16 {
				return nil, 0, errors.New("invalid WAV format chunk")
			}
			format = binary.LittleEndian.Uint16(chunk)
			channels = binary.LittleEndian.Uint16(chunk[2:])
			rate = binary.LittleEndian.Uint32(chunk[4:])
			align = binary.LittleEndian.Uint16(chunk[12:])
			bits = binary.LittleEndian.Uint16(chunk[14:])
			foundFmt = true
		case "data":
			if !foundFmt || data != nil {
				return nil, 0, errors.New("invalid WAV data ordering")
			}
			data = chunk
		}
		pos += int(size)
		if size%2 != 0 {
			pos++
			if pos > len(raw) {
				return nil, 0, errors.New("missing WAV chunk padding")
			}
		}
	}
	if !foundFmt || data == nil || channels == 0 || channels > 32 || rate == 0 || rate > 384000 {
		return nil, 0, errors.New("invalid WAV format")
	}
	if (format != FormatPCM && format != FormatFloat) || (bits != 16 && bits != 24 && bits != 32) || (format == FormatFloat && bits != 32) {
		return nil, 0, errors.New("unsupported WAV encoding")
	}
	frameBytes := int(channels) * int(bits) / 8
	if int(align) != frameBytes || len(data)%frameBytes != 0 {
		return nil, 0, errors.New("invalid WAV frame alignment")
	}
	frames := len(data) / frameBytes
	if int64(frames)*1000 > int64(DefaultMaxDurationMS)*int64(rate) {
		return nil, 0, ErrAudioTooLong
	}
	switch {
	case format == FormatFloat:
		samples, err = decodeFloat32(data, int(channels))
	case bits == 16:
		samples, err = decodePCM16(data, int(channels))
	case bits == 24:
		samples, err = decodePCM24(data, int(channels))
	case bits == 32:
		samples, err = decodePCM32(data, int(channels))
	}
	if err != nil {
		return nil, 0, err
	}
	for _, sample := range samples {
		if math.IsNaN(float64(sample)) || math.IsInf(float64(sample), 0) {
			return nil, 0, errors.New("nonfinite WAV sample")
		}
	}
	return samples, int(rate), nil
}

func decodePCM16(b []byte, channels int) ([]float32, error) {
	numSamples := len(b) / (2 * channels)
	out := make([]float32, numSamples)
	r := bytes.NewReader(b)
	for i := 0; i < numSamples; i++ {
		var sum float32
		for ch := 0; ch < channels; ch++ {
			var sample int16
			if err := binary.Read(r, binary.LittleEndian, &sample); err != nil {
				return nil, err
			}
			sum += float32(sample) / 32768.0
		}
		out[i] = sum / float32(channels)
	}
	return out, nil
}

func decodePCM24(b []byte, channels int) ([]float32, error) {
	numSamples := len(b) / (3 * channels)
	out := make([]float32, numSamples)
	idx := 0
	for i := 0; i < numSamples; i++ {
		var sum float32
		for ch := 0; ch < channels; ch++ {
			b0 := b[idx]
			b1 := b[idx+1]
			b2 := b[idx+2]
			idx += 3
			val := int32(b0) | (int32(b1) << 8) | (int32(b2) << 16)
			if val&0x800000 != 0 {
				val |= ^0xFFFFFF
			}
			sum += float32(val) / 8388608.0
		}
		out[i] = sum / float32(channels)
	}
	return out, nil
}

func decodePCM32(b []byte, channels int) ([]float32, error) {
	numSamples := len(b) / (4 * channels)
	out := make([]float32, numSamples)
	r := bytes.NewReader(b)
	for i := 0; i < numSamples; i++ {
		var sum float32
		for ch := 0; ch < channels; ch++ {
			var sample int32
			if err := binary.Read(r, binary.LittleEndian, &sample); err != nil {
				return nil, err
			}
			sum += float32(sample) / 2147483648.0
		}
		out[i] = sum / float32(channels)
	}
	return out, nil
}

func decodeFloat32(b []byte, channels int) ([]float32, error) {
	numSamples := len(b) / (4 * channels)
	out := make([]float32, numSamples)
	r := bytes.NewReader(b)
	for i := 0; i < numSamples; i++ {
		var sum float32
		for ch := 0; ch < channels; ch++ {
			var sample float32
			if err := binary.Read(r, binary.LittleEndian, &sample); err != nil {
				return nil, err
			}
			sum += sample
		}
		out[i] = sum / float32(channels)
	}
	return out, nil
}
