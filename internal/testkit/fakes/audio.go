package fakes

import (
	"bytes"
	"encoding/binary"
	"math"
)

func ToneWAV() []byte {
	const sampleRate = 16000
	samples := make([]float32, 24000)
	for i := 4000; i < 20000; i++ {
		samples[i] = float32(.5 * math.Sin(2*math.Pi*400*float64(i)/sampleRate))
	}
	var buf bytes.Buffer

	numSamples := len(samples)
	dataSize := uint32(numSamples * 2)
	fileSize := 36 + dataSize

	buf.WriteString("RIFF")
	_ = binary.Write(&buf, binary.LittleEndian, fileSize)
	buf.WriteString("WAVE")

	buf.WriteString("fmt ")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(16))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(sampleRate))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(sampleRate*2))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(2))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(16))

	buf.WriteString("data")
	_ = binary.Write(&buf, binary.LittleEndian, dataSize)

	for _, s := range samples {
		_ = binary.Write(&buf, binary.LittleEndian, int16(s*32767))
	}

	return buf.Bytes()
}
