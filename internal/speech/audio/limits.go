package audio

import "errors"

const DefaultMaxBytes int64 = 32 << 20
const DefaultMaxDurationMS = 300000

var (
	ErrAudioTooLarge          = errors.New("audio payload too large")
	ErrEmptyAudio             = errors.New("empty audio data")
	ErrAudioTooLong           = errors.New("audio exceeds maximum allowed duration")
	ErrUnsupportedAudioFormat = errors.New("unsupported audio format")
)
