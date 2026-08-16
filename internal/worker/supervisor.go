package worker

import (
	"context"
	"log"
	"time"

	"github.com/hualong/forest-patrol/internal/domain"
	"github.com/hualong/forest-patrol/internal/store"
)

// Supervisor runs background checks for task timeout escalation and
// high-fire-risk compliance. It is designed to be cancelable via
// context cancellation.
type Supervisor struct {
	store           *store.Store
	highFireRisk    bool
	minDailyPatrols int
	interval        time.Duration
	stop            chan struct{}
}

// NewSupervisor creates a Supervisor.
func NewSupervisor(s *store.Store, highFireRisk bool, minDailyPatrols int) *Supervisor {
	return &Supervisor{
		store:           s,
		highFireRisk:    highFireRisk,
		minDailyPatrols: minDailyPatrols,
		interval:        10 * time.Second,
		stop:            make(chan struct{}),
	}
}

// SetInterval overrides the tick interval (useful for testing).
func (w *Supervisor) SetInterval(d time.Duration) {
	w.interval = d
}

// Start runs the supervisor loop until the context is cancelled or
// Stop is called.
func (w *Supervisor) Start(ctx context.Context) {
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-w.stop:
			return
		case <-ticker.C:
			w.CheckTimeouts()
			w.CheckFireRiskCompliance()
		}
	}
}

// Stop signals the supervisor to exit.
func (w *Supervisor) Stop() {
	select {
	case <-w.stop:
		// already closed
	default:
		close(w.stop)
	}
}

// CheckTimeouts scans active tasks for overdue deadlines and
// auto-escalates them to station master review.
func (w *Supervisor) CheckTimeouts() {
	now := time.Now()
	tasks := w.store.ListActiveTasks()
	for _, t := range tasks {
		if !t.IsOverdue(now) {
			continue
		}
		err := w.store.MutateTask(t.ID, func(task *domain.PatrolTask) error {
			if err := task.Transition(domain.StatusTimedOut, now); err != nil {
				return err
			}
			return task.Transition(domain.StatusEscalated, now)
		})
		if err != nil {
			log.Printf("supervisor: failed to escalate task %s: %v", t.ID, err)
		}
	}
}

// FireRiskReport summarizes per-area patrol compliance during high
// fire-risk periods.
type FireRiskReport struct {
	AreaID      string
	PatrolCount int
	Compliant   bool
}

// CheckFireRiskCompliance checks that each area has at least the
// minimum number of daily patrols during high-fire-risk periods.
func (w *Supervisor) CheckFireRiskCompliance() []FireRiskReport {
	if !w.highFireRisk {
		return nil
	}
	now := time.Now()
	var reports []FireRiskReport
	for _, area := range w.store.ListAreas() {
		count := w.store.CountPatrolsOnDay(area.ID, now, domain.TaskTypeGround)
		compliant := count >= w.minDailyPatrols
		reports = append(reports, FireRiskReport{
			AreaID:      area.ID,
			PatrolCount: count,
			Compliant:   compliant,
		})
		if !compliant {
			log.Printf("supervisor: area %s has %d patrols (need %d)", area.ID, count, w.minDailyPatrols)
		}
	}
	return reports
}

// FireRiskCompliance returns the current compliance report without
// waiting for a tick.
func (w *Supervisor) FireRiskCompliance() []FireRiskReport {
	return w.CheckFireRiskCompliance()
}
