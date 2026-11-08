package audio_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"github.com/aleemkin/reka/internal/core/speech/audio"
	"testing"
)

func TestWAVBoundsBeforeAllocation(t *testing.T) {
	valid, _ := audio.EncodeWAV(make([]float32, 1600), 16000)
	for _, offset := range []int{4, 16, 40} {
		t.Run(string(rune(offset)), func(t *testing.T) {
			bad := bytes.Clone(valid)
			binary.LittleEndian.PutUint32(bad[offset:], 0xffffffff)
			if _, _, err := audio.DecodeWAV(bytes.NewReader(bad)); err == nil {
				t.Fatal("accepted oversized declared chunk")
			}
		})
	}
	bad := bytes.Clone(valid)
	binary.LittleEndian.PutUint32(bad[24:], 1)
	if _, _, err := audio.DecodeWAV(bytes.NewReader(bad)); !errors.Is(err, audio.ErrAudioTooLong) {
		t.Fatalf("low sample rate: %v", err)
	}
}
func TestReaderLimit(t *testing.T) {
	reader := &infiniteReader{}
	if _, _, err := audio.NewStandardProcessor().Process(context.Background(), nil, reader, "missing-ffmpeg"); !errors.Is(err, audio.ErrAudioTooLarge) {
		t.Fatal(err)
	}
	if reader.read > audio.DefaultMaxBytes+1 {
		t.Fatalf("unbounded read %d", reader.read)
	}
}

type infiniteReader struct{ read int64 }

func (r *infiniteReader) Read(p []byte) (int, error) {
	clear(p)
	r.read += int64(len(p))
	return len(p), nil
}
func FuzzDecodeWAV(f *testing.F) {
	valid, _ := audio.EncodeWAV([]float32{0, 0.1, -0.1}, 16000)
	f.Add(valid)
	f.Add([]byte("RIFF"))
	f.Fuzz(func(t *testing.T, b []byte) {
		if len(b) > 1<<20 {
			t.Skip()
		}
		_, _, _ = audio.DecodeWAV(bytes.NewReader(b))
	})
}

func TestResampleRejectsExpansionBeforeAllocation(t *testing.T) {
	if _, err := audio.Resample(make([]float32, 300), 1, 384000); !errors.Is(err, audio.ErrAudioTooLarge) {
		t.Fatalf("unbounded projected output: %v", err)
	}
}
