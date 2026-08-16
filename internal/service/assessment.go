package service

import (
	"context"
	"time"

	"github.com/hualong/forest-patrol/internal/domain"
	"github.com/hualong/forest-patrol/internal/store"
)

// AssessmentService computes monthly performance statistics for rangers.
type AssessmentService struct {
	store *store.Store
	cfg   *Config
}

// NewAssessmentService creates an AssessmentService.
func NewAssessmentService(s *store.Store, cfg *Config) *AssessmentService {
	return &AssessmentService{store: s, cfg: cfg}
}

// RangerAssessment is the monthly scorecard for a single ranger.
type RangerAssessment struct {
	RangerID             string  `json:"ranger_id"`
	TasksCompleted       int     `json:"tasks_completed"`
	TasksTimedOut        int     `json:"tasks_timed_out"`
	TasksEscalated       int     `json:"tasks_escalated"`
	Deviations           int     `json:"deviations"`
	UnresolvedDeviations int     `json:"unresolved_deviations"`
	EquipmentIssued      int     `json:"equipment_issued"`
	EquipmentReturned    int     `json:"equipment_returned"`
	EquipmentOverdue     int     `json:"equipment_overdue"`
	EventsReported       int     `json:"events_reported"`
	EventsResolved       int     `json:"events_resolved"`
	Score                float64 `json:"score"`
}

// MonthlyAssessment aggregates all ranger activities for a given month
// and computes a performance score. Scoring starts at 100 and deducts
// points for timeouts, unresolved deviations, and overdue equipment,
// while awarding bonus points for resolved events.
func (svc *AssessmentService) MonthlyAssessment(ctx context.Context, year, month int) ([]RangerAssessment, error) {
	tasks := svc.store.ListTasks()
	records := svc.store.ListEquipmentRecords()
	events := svc.store.ListEvents()

	assessments := make(map[string]*RangerAssessment)

	get := func(rangerID string) *RangerAssessment {
		if rangerID == "" {
			return nil
		}
		a, ok := assessments[rangerID]
		if !ok {
			a = &RangerAssessment{RangerID: rangerID, Score: 100}
			assessments[rangerID] = a
		}
		return a
	}

	for _, t := range tasks {
		if !inMonth(t.CreatedAt, year, month) {
			continue
		}
		a := get(t.RangerID)
		if a == nil {
			continue
		}
		switch t.Status {
		case domain.StatusCompleted:
			a.TasksCompleted++
		case domain.StatusTimedOut, domain.StatusEscalated:
			a.TasksTimedOut++
			a.TasksEscalated++
			a.Score -= 5
		}
		if t.HasDeviation {
			a.Deviations++
			if t.FieldExplanation == "" {
				a.UnresolvedDeviations++
				a.Score -= 3
			}
		}
	}

	for _, r := range records {
		if !inMonth(r.IssuedAt, year, month) {
			continue
		}
		a := get(r.RangerID)
		if a == nil {
			continue
		}
		a.EquipmentIssued++
		if r.Status == domain.RecordReturned {
			a.EquipmentReturned++
		} else {
			a.EquipmentOverdue++
			a.Score -= 2
		}
	}

	for _, e := range events {
		if !inMonth(e.CreatedAt, year, month) {
			continue
		}
		a := get(e.ReportedBy)
		if a == nil {
			continue
		}
		a.EventsReported++
		if e.Status == domain.EventResolved {
			a.EventsResolved++
			a.Score += 1
		}
	}

	result := make([]RangerAssessment, 0, len(assessments))
	for _, a := range assessments {
		if a.Score < 0 {
			a.Score = 0
		}
		result = append(result, *a)
	}
	return result, nil
}

func inMonth(t time.Time, year, month int) bool {
	y, m, _ := t.Date()
	return y == year && int(m) == month
}
