package fsrs

import "time"

// LogEntry represents a historical review log item used to reconstruct card state.
type LogEntry struct {
	Rating Rating    // Spaced repetition grade awarded (Again, Hard, Good, Easy)
	At     time.Time // Review timestamp in UTC
	Voided bool      // True if this log entry was rolled back or invalidated
}

// Replay deterministically re-evaluates a sequence of historical review logs from an initial
// blank card state up to the latest non-voided log.
func Replay(s *Scheduler, conceptSeed uint64, logs []LogEntry) (Card, []Info) {
	var card Card
	infos := make([]Info, 0, len(logs))

	for i, entry := range logs {
		if entry.Voided {
			continue
		}
		seed := conceptSeed ^ uint64(i)
		nextCard, info := s.Next(card, entry.Rating, entry.At, seed)
		infos = append(infos, info)
		card = nextCard
	}

	return card, infos
}
