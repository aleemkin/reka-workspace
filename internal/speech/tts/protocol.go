package tts

const (
	ModelVersion = "english_2026-10"
	Dialogue     = "What should we do this afternoon? Let’s take the long way home. We can stop for coffee and see where the day takes us."
	MaxTextBytes = 4096
)

func ValidVoice(voice string) bool {
	switch voice {
	case "alba", "mary", "vera", "anna", "marius", "charles":
		return true
	default:
		return false
	}
}
