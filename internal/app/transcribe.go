package app

import (
	"fmt"

	"github.com/aleemkin/reka/internal/model"
	"github.com/aleemkin/reka/internal/persistence"
	"github.com/aleemkin/reka/internal/platform/jobs"
	"github.com/aleemkin/reka/internal/practice"
	"github.com/aleemkin/reka/internal/speech"
)

func (application *App) configureTranscription(cfg Config, persistence *store.Store, clock model.Clock) error {
	objects, err := cfg.openRecordingStore()
	if err != nil {
		return err
	}
	if cfg.ASR == nil {
		return fmt.Errorf("speech adapter is required")
	}
	queue := persistence.NewJobQueue()
	runner := jobs.NewRunner(queue)
	runner.Pools = [3]int{0, 0, cfg.AudioConcurrency}
	practice.RegisterTranscription(runner, persistence, queue, objects, speech.NewService(cfg.ASR), clock)
	application.runner = runner
	return nil
}
