package audio

import (
	"bytes"
	"encoding/binary"
	"math"
)

// EncodeWAV serializes a mono float32 audio stream into standard 16-bit PCM WAV bytes
// at the specified sample rate. Samples outside [-1.0, 1.0] are clamped.
func EncodeWAV(samples []float32, sampleRate int) ([]byte, error) {
	var buf bytes.Buffer

	numSamples := len(samples)
	dataSize := uint32(numSamples * 2) // 16-bit = 2 bytes per sample
	fileSize := 36 + dataSize          // 4 (WAVE) + 8 (fmt chunk header) + 16 (fmt body) + 8 (data chunk header) + dataSize

	// 1. RIFF Container Header
	buf.WriteString("RIFF")
	_ = binary.Write(&buf, binary.LittleEndian, fileSize)
	buf.WriteString("WAVE")

	// 2. fmt Chunk (Linear PCM, 1 channel, sampleRate, 16 bits/sample)
	buf.WriteString("fmt ")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(16))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(FormatPCM))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(sampleRate))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(sampleRate*2))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(2))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(16))

	// 3. data Chunk
	buf.WriteString("data")
	_ = binary.Write(&buf, binary.LittleEndian, dataSize)

	// 4. Sample Quantization and Serialization
	for _, s := range samples {
		val := s
		if val > 1.0 {
			val = 1.0
		} else if val < -1.0 {
			val = -1.0
		}
		sampleI16 := int16(math.Round(float64(val * 32767.0)))
		_ = binary.Write(&buf, binary.LittleEndian, sampleI16)
	}

	return buf.Bytes(), nil
}
