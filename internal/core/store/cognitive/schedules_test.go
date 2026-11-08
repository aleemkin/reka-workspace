package cognitive_test

import (
	"math"
	"testing"

	"github.com/aleemkin/reka/internal/core/store/testdb"
	"github.com/aleemkin/reka/internal/core/testkit"
)

// PostgreSQL float round trips affect FSRS calculations. Keep exact precision
// and mastery rollups covered even though routine CRUD is covered by workflows.
func TestSchedulePrecisionAndKnowledgeRollup(t *testing.T) {
	database := testdb.Open(t)
	for _, scenario := range []struct {
		name          string
		stability     float64
		reps          int
		misconception bool
		want          string
	}{
		{"unseen", 0, 0, false, "unseen"},
		{"learning", 2, 1, false, "learning"},
		{"familiar", math.Nextafter(15.5, 16), 3, false, "familiar"},
		{"mastered", 60, 3, false, "mastered"},
		{"misconception", 60, 3, true, "familiar"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			fixture := testkit.NewLearning(t, database)
			fixture.Schedule.Stability, fixture.Schedule.Reps = scenario.stability, scenario.reps
			fixture.Schedule.ActiveMisconception = scenario.misconception
			fixture.BuildConcept()
			concepts := fixture.Store.Concepts()
			schedule, err := concepts.GetSchedule(fixture.Context, fixture.Concept.ID)
			if err != nil || schedule == nil {
				t.Fatalf("schedule: %+v %v", schedule, err)
			}
			if math.Float64bits(schedule.Stability) != math.Float64bits(scenario.stability) {
				t.Fatalf("stability lost precision: %.18g", schedule.Stability)
			}
			state, err := concepts.RecomputeKnowledgeState(fixture.Context, fixture.Note.ID, fixture.Note.UpdatedAt)
			if err != nil || string(state) != scenario.want {
				t.Fatalf("knowledge state=%s want=%s: %v", state, scenario.want, err)
			}
		})
	}
}
