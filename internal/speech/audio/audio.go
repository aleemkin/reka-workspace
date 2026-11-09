package audio

import "errors"

const MaxBytes = 32 << 20

func Format(data []byte) (mediaType, extension string, err error) {
	if len(data) < 12 || len(data) > MaxBytes {
		return "", "", errors.New("empty or oversized recording")
	}
	switch {
	case string(data[:4]) == "RIFF" && string(data[8:12]) == "WAVE":
		return "audio/wav", "wav", nil
	case string(data[:4]) == "\x1a\x45\xdf\xa3":
		return "audio/webm", "webm", nil
	case string(data[:4]) == "OggS":
		return "audio/ogg", "ogg", nil
	case string(data[4:8]) == "ftyp":
		return "audio/mp4", "m4a", nil
	case string(data[:4]) == "fLaC":
		return "audio/flac", "flac", nil
	case string(data[:3]) == "ID3" || data[0] == 0xff && data[1]&0xe0 == 0xe0:
		return "audio/mpeg", "mp3", nil
	default:
		return "", "", errors.New("unsupported recording container")
	}
}
