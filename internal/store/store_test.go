package store

import (
	"sync"
	"testing"
	"time"

	"github.com/hualong/forest-patrol/internal/domain"
)

func makeTask(id, areaID string, priority domain.Priority, status domain.TaskStatus, dispatchedAt time.Time) *domain.PatrolTask {
	return &domain.PatrolTask{
		ID:           id,
		AreaID:       areaID,
		Type:         domain.TaskTypeGround,
		Priority:     priority,
		Status:       status,
		DispatchedAt: dispatchedAt,
	}
}

func TestAcquireAndDispatch_AreaConflict_LowerPriorityRejected(t *testing.T) {
	s := New()
	now := time.Now()
	existing := makeTask("t1", "area-1", domain.PriorityHigh, domain.StatusDispatched, now)
	s.tasks["t1"] = existing

	newTask := makeTask("t2", "area-1", domain.PriorityNormal, domain.StatusDraft, now)
	result, err := s.AcquireAndDispatch(newTask, now)
	if err == nil {
		t.Fatal("expected resource conflict error")
	}
	if !result.Conflict {
		t.Fatal("expected conflict flag")
	}
	if _, ok := s.GetTask("t2"); ok {
		t.Fatal("rejected task should not be stored")
	}
}

func TestAcquireAndDispatch_AreaConflict_HigherPriorityDisplaces(t *testing.T) {
	s := New()
	now := time.Now()
	existing := makeTask("t1", "area-1", domain.PriorityNormal, domain.StatusDispatched, now)
	s.tasks["t1"] = existing

	newTask := makeTask("t2", "area-1", domain.PriorityUrgent, domain.StatusDraft, now)
	result, err := s.AcquireAndDispatch(newTask, now)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Displacement == nil {
		t.Fatal("expected displacement")
	}
	if result.Displacement.TaskID != "t1" {
		t.Fatalf("expected t1 displaced, got %s", result.Displacement.TaskID)
	}
	ex, _ := s.GetTask("t1")
	if ex.Status != domain.StatusDisplaced {
		t.Fatalf("expected existing task displaced, got %s", ex.Status)
	}
	got, ok := s.GetTask("t2")
	if !ok || got.Status != domain.StatusDispatched {
		t.Fatalf("expected t2 dispatched, got %v", got)
	}
}

func TestAcquireAndDispatch_DroneSameDayConflict(t *testing.T) {
	s := New()
	now := time.Now()
	existing := &domain.PatrolTask{
		ID:           "t1",
		AreaID:       "area-1",
		Type:         domain.TaskTypeDrone,
		Priority:     domain.PriorityUrgent,
		Status:       domain.StatusDispatched,
		DroneID:      "drone-1",
		DispatchedAt: now,
		FlightApproval: &domain.FlightApproval{
			SubmittedAt:   now.Add(-3 * time.Hour),
			AirspaceClear: true,
			WeatherClear:  true,
		},
	}
	s.tasks["t1"] = existing

	// Lower priority on same drone same day — rejected.
	low := &domain.PatrolTask{
		ID: "t2", AreaID: "area-2", Type: domain.TaskTypeDrone, Priority: domain.PriorityNormal,
		Status: domain.StatusDraft, DroneID: "drone-1",
	}
	if _, err := s.AcquireAndDispatch(low, now); err == nil {
		t.Fatal("expected drone conflict error")
	}

	// Different day — allowed (simulated by using a far-future approval).
	future := now.Add(25 * time.Hour)
	high := &domain.PatrolTask{
		ID: "t3", AreaID: "area-2", Type: domain.TaskTypeDrone, Priority: domain.PriorityNormal,
		Status: domain.StatusDraft, DroneID: "drone-1",
		FlightApproval: &domain.FlightApproval{
			SubmittedAt:   future.Add(-3 * time.Hour),
			AirspaceClear: true,
			WeatherClear:  true,
		},
	}
	if _, err := s.AcquireAndDispatch(high, future); err != nil {
		t.Fatalf("expected no conflict on different day: %v", err)
	}
}

func TestAddTrajectory_IdempotentBackfill(t *testing.T) {
	s := New()
	now := time.Now()
	pts := []*domain.TrajectoryPoint{
		{Seq: 1, TaskID: "t1", Lat: 30, Lng: 102, Timestamp: now, UploadedAt: now},
		{Seq: 2, TaskID: "t1", Lat: 30.001, Lng: 102, Timestamp: now, UploadedAt: now},
	}
	added := s.AddTrajectory("t1", pts...)
	if added != 2 {
		t.Fatalf("expected 2 added, got %d", added)
	}
	// Duplicate seq — should be skipped.
	dup := []*domain.TrajectoryPoint{
		{Seq: 2, TaskID: "t1", Lat: 30.001, Lng: 102, Timestamp: now, UploadedAt: now},
		{Seq: 3, TaskID: "t1", Lat: 30.002, Lng: 102, Timestamp: now, UploadedAt: now},
	}
	added2 := s.AddTrajectory("t1", dup...)
	if added2 != 1 {
		t.Fatalf("expected 1 added (seq 3), got %d", added2)
	}
	trajectory := s.GetTrajectory("t1")
	if len(trajectory) != 3 {
		t.Fatalf("expected 3 total points, got %d", len(trajectory))
	}
}

func TestIssueReturnEquipment_Atomic(t *testing.T) {
	s := New()
	s.PutEquipment(&domain.Equipment{ID: "eq-1", Name: "对讲机", Status: domain.EquipmentAvailable})
	now := time.Now()

	rec, err := s.IssueEquipment("eq-1", "task-1", "ranger-1", now)
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	if rec.Status != domain.RecordIssued {
		t.Fatalf("expected issued record, got %s", rec.Status)
	}
	eq, _ := s.GetEquipment("eq-1")
	if eq.Status != domain.EquipmentInUse {
		t.Fatalf("expected equipment in use, got %s", eq.Status)
	}
	// Double-issue should fail.
	if _, err := s.IssueEquipment("eq-1", "task-2", "ranger-2", now); err == nil {
		t.Fatal("expected double-issue to fail")
	}
	// Return.
	ret, err := s.ReturnEquipment(rec.ID, now.Add(time.Hour))
	if err != nil {
		t.Fatalf("return: %v", err)
	}
	if ret.Status != domain.RecordReturned {
		t.Fatalf("expected returned record, got %s", ret.Status)
	}
	eq2, _ := s.GetEquipment("eq-1")
	if eq2.Status != domain.EquipmentAvailable {
		t.Fatalf("expected equipment available after return, got %s", eq2.Status)
	}
	// Double-return should fail.
	if _, err := s.ReturnEquipment(rec.ID, now.Add(2*time.Hour)); err == nil {
		t.Fatal("expected double-return to fail")
	}
}

func TestAcquireAndDispatch_ConcurrentSafety(t *testing.T) {
	s := New()
	now := time.Now()
	var wg sync.WaitGroup
	dispatched := make([]string, 0)
	var mu sync.Mutex
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			task := makeTask(
				"task-"+string(rune('A'+idx)),
				"area-1",
				domain.Priority(idx%3),
				domain.StatusDraft,
				now,
			)
			_, err := s.AcquireAndDispatch(task, now)
			if err == nil {
				mu.Lock()
				dispatched = append(dispatched, task.ID)
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	// At most one task of the highest priority should have acquired the area.
	activeCount := 0
	for _, t := range s.ListTasks() {
		if t.Status.IsActive() {
			activeCount++
		}
	}
	if activeCount != 1 {
		t.Fatalf("expected exactly 1 active task on area-1, got %d (dispatched=%v)", activeCount, dispatched)
	}
}
