package audio

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os/exec"
	"sync"
	"time"
)

func IsFFmpegAvailable(path string) bool {
	if path == "" {
		path = "ffmpeg"
	}
	_, err := exec.LookPath(path)
	return err == nil
}

type cappedOutput struct {
	mu       sync.Mutex
	data     bytes.Buffer
	limit    int
	overflow bool
	cancel   context.CancelFunc
}

func (b *cappedOutput) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	remaining := b.limit - b.data.Len()
	if len(p) > remaining {
		b.data.Write(p[:remaining])
		b.overflow = true
		b.cancel()
		return remaining, ErrAudioTooLong
	}
	return b.data.Write(p)
}
func DecodeWithFFmpeg(ctx context.Context, path string, input io.Reader) ([]float32, error) {
	if path == "" {
		path = "ffmpeg"
	}
	execCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(execCtx, path, "-nostdin", "-hide_banner", "-loglevel", "error", "-protocol_whitelist", "pipe", "-i", "pipe:0", "-vn", "-f", "f32le", "-ac", "1", "-ar", "16000", "pipe:1")
	cmd.WaitDelay = time.Second
	cmd.Stdin = io.LimitReader(input, DefaultMaxBytes+1)
	stdout := &cappedOutput{limit: 16000 * DefaultMaxDurationMS / 1000 * 4, cancel: cancel}
	stderr := &cappedOutput{limit: 64 << 10, cancel: cancel}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	err := cmd.Run()
	if stdout.overflow {
		return nil, ErrAudioTooLong
	}
	if stderr.overflow {
		return nil, errors.New("ffmpeg diagnostic limit exceeded")
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if execCtx.Err() != nil {
		return nil, execCtx.Err()
	}
	if err != nil {
		return nil, fmt.Errorf("ffmpeg conversion failed: %w", err)
	}
	raw := stdout.data.Bytes()
	if len(raw)%4 != 0 {
		return nil, errors.New("incomplete PCM output")
	}
	samples := make([]float32, len(raw)/4)
	for i := range samples {
		samples[i] = math.Float32frombits(binary.LittleEndian.Uint32(raw[4*i:]))
		if math.IsNaN(float64(samples[i])) || math.IsInf(float64(samples[i]), 0) {
			return nil, errors.New("nonfinite PCM sample")
		}
	}
	return samples, nil
}
