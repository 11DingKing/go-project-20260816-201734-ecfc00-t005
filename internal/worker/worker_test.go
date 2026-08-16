package worker

import (
	"testing"
	"time"

	"github.com/hualong/forest-patrol/internal/domain"
	"github.com/hualong/forest-patrol/internal/store"
)

func TestCheckTimeouts_EscalatesOverdueTask(t *testing.T) {
	s := store.New()
	s.Seed()
	now := time.Now()

	task := &domain.PatrolTask{
		ID:           "task-overdue",
		AreaID:       "area-north",
		GridID:       "grid-n1",
		Type:         domain.TaskTypeGround,
		Priority:     domain.PriorityNormal,
		Status:       domain.StatusInProgress,
		DispatchedAt: now.Add(-2 * time.Hour),
		StartedAt:    now.Add(-90 * time.Minute),
		Deadline:     now.Add(-10 * time.Minute),
	}
	s.PutTaskForTest(task)

	sup := NewSupervisor(s, true, 2)
	sup.CheckTimeouts()

	esc, ok := s.GetTask("task-overdue")
	if !ok {
		t.Fatal("task not found")
	}
	if esc.Status != domain.StatusEscalated {
		t.Fatalf("expected escalated status, got %s", esc.Status)
	}
}

func TestCheckTimeouts_SkipsNonOverdueTask(t *testing.T) {
	s := store.New()
	s.Seed()
	now := time.Now()

	task := &domain.PatrolTask{
		ID:           "task-active",
		AreaID:       "area-north",
		GridID:       "grid-n1",
		Type:         domain.TaskTypeGround,
		Priority:     domain.PriorityNormal,
		Status:       domain.StatusInProgress,
		DispatchedAt: now.Add(-30 * time.Minute),
		StartedAt:    now.Add(-20 * time.Minute),
		Deadline:     now.Add(2 * time.Hour),
	}
	s.PutTaskForTest(task)

	sup := NewSupervisor(s, true, 2)
	sup.CheckTimeouts()

	t2, _ := s.GetTask("task-active")
	if t2.Status != domain.StatusInProgress {
		t.Fatalf("expected task still in_progress, got %s", t2.Status)
	}
}

func TestCheckFireRiskCompliance_DetectsNonCompliance(t *testing.T) {
	s := store.New()
	s.Seed()
	sup := NewSupervisor(s, true, 2)

	reports := sup.FireRiskCompliance()
	if len(reports) == 0 {
		t.Fatal("expected at least one area report")
	}
	for _, r := range reports {
		if r.Compliant {
			t.Fatalf("area %s should be non-compliant (0 patrols)", r.AreaID)
		}
	}

	now := time.Now()
	for i := 0; i < 2; i++ {
		task := &domain.PatrolTask{
			ID:           "patrol-" + string(rune('A'+i)),
			AreaID:       "area-north",
			Type:         domain.TaskTypeGround,
			Status:       domain.StatusCompleted,
			DispatchedAt: now,
			StartedAt:    now,
			CompletedAt:  now,
		}
		s.PutTaskForTest(task)
	}

	reports2 := sup.FireRiskCompliance()
	for _, r := range reports2 {
		if r.AreaID == "area-north" && !r.Compliant {
			t.Fatalf("area-north should be compliant with 2 patrols, got %d", r.PatrolCount)
		}
	}
}

func TestSupervisor_StopIsIdempotent(t *testing.T) {
	sup := NewSupervisor(store.New(), false, 2)
	sup.Stop()
	sup.Stop()
}
