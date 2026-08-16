package service

import (
	"context"
	"testing"
	"time"

	"github.com/hualong/forest-patrol/internal/domain"
	"github.com/hualong/forest-patrol/internal/store"
)

func newTestStore() *store.Store {
	s := store.New()
	s.Seed()
	return s
}

func TestDispatch_DroneRequiresFlightApproval(t *testing.T) {
	s := newTestStore()
	cfg := DefaultConfig()
	dsvc := NewDispatchService(s, cfg)

	// Drone task without approval.
	_, err := dsvc.Dispatch(context.Background(), DispatchRequest{
		AreaID:   "area-north",
		GridID:   "grid-n1",
		Type:     domain.TaskTypeDrone,
		Priority: domain.PriorityNormal,
		DroneID:  "drone-1",
		PilotID:  "pilot-1",
	})
	if err == nil {
		t.Fatal("expected error for drone task without approval")
	}
}

func TestDispatch_DroneLeadTimeEnforced(t *testing.T) {
	s := newTestStore()
	cfg := DefaultConfig()
	dsvc := NewDispatchService(s, cfg)

	now := time.Now()
	_, err := dsvc.Dispatch(context.Background(), DispatchRequest{
		AreaID:   "area-north",
		GridID:   "grid-n1",
		Type:     domain.TaskTypeDrone,
		Priority: domain.PriorityNormal,
		DroneID:  "drone-1",
		PilotID:  "pilot-1",
		FlightApproval: &domain.FlightApproval{
			SubmittedAt:   now.Add(-30 * time.Minute),
			AirspaceClear: true,
			WeatherClear:  true,
		},
	})
	if err == nil {
		t.Fatal("expected lead-time error for approval submitted <2h ago")
	}

	// With proper lead time.
	res, err := dsvc.Dispatch(context.Background(), DispatchRequest{
		AreaID:   "area-north",
		GridID:   "grid-n1",
		Type:     domain.TaskTypeDrone,
		Priority: domain.PriorityNormal,
		DroneID:  "drone-1",
		PilotID:  "pilot-1",
		FlightApproval: &domain.FlightApproval{
			SubmittedAt:   now.Add(-2 * time.Hour).Add(-time.Minute),
			AirspaceClear: true,
			WeatherClear:  true,
		},
	})
	if err != nil {
		t.Fatalf("dispatch with proper lead time: %v", err)
	}
	if res.Status != domain.StatusDispatched {
		t.Fatalf("expected dispatched, got %s", res.Status)
	}
}

func TestDispatch_GroundTaskSucceeds(t *testing.T) {
	s := newTestStore()
	cfg := DefaultConfig()
	dsvc := NewDispatchService(s, cfg)

	res, err := dsvc.Dispatch(context.Background(), DispatchRequest{
		AreaID:   "area-north",
		GridID:   "grid-n1",
		Type:     domain.TaskTypeGround,
		Priority: domain.PriorityNormal,
		RangerID: "ranger-1",
		Deadline: time.Now().Add(8 * time.Hour),
	})
	if err != nil {
		t.Fatalf("dispatch ground task: %v", err)
	}
	if err := dsvc.Start(context.Background(), res.TaskID); err != nil {
		t.Fatalf("start: %v", err)
	}
	if err := dsvc.Complete(context.Background(), res.TaskID); err != nil {
		t.Fatalf("complete: %v", err)
	}
	task, _ := s.GetTask(res.TaskID)
	if task.Status != domain.StatusCompleted {
		t.Fatalf("expected completed, got %s", task.Status)
	}
}

func TestTrajectory_DeviationDetection(t *testing.T) {
	s := newTestStore()
	cfg := DefaultConfig()
	dsvc := NewDispatchService(s, cfg)
	trsvc := NewTrajectoryService(s, cfg)

	res, _ := dsvc.Dispatch(context.Background(), DispatchRequest{
		AreaID:   "area-north",
		GridID:   "grid-n1",
		Type:     domain.TaskTypeGround,
		Priority: domain.PriorityNormal,
		RangerID: "ranger-1",
	})
	_ = dsvc.Start(context.Background(), res.TaskID)

	// Point near grid center (30.50, 102.10) — no deviation.
	result, err := trsvc.Report(context.Background(), TrajectoryReport{
		TaskID:     res.TaskID,
		TerminalID: "term-1",
		Points: []PointInput{
			{Seq: 1, Lat: 30.500, Lng: 102.100, Timestamp: time.Now()},
		},
	})
	if err != nil {
		t.Fatalf("report: %v", err)
	}
	if result.Deviated {
		t.Fatal("in-grid point should not trigger deviation")
	}

	// Point far outside the grid — ~11km north.
	result2, err := trsvc.Report(context.Background(), TrajectoryReport{
		TaskID:     res.TaskID,
		TerminalID: "term-1",
		Points: []PointInput{
			{Seq: 2, Lat: 30.60, Lng: 102.10, Timestamp: time.Now()},
		},
	})
	if err != nil {
		t.Fatalf("report 2: %v", err)
	}
	if !result2.Deviated {
		t.Fatal("out-of-grid point should trigger deviation")
	}

	// Resolve deviation.
	if err := trsvc.ResolveDeviation(context.Background(), res.TaskID, "pursued suspect vehicle beyond boundary"); err != nil {
		t.Fatalf("resolve deviation: %v", err)
	}
	task, _ := s.GetTask(res.TaskID)
	if task.Status != domain.StatusInProgress {
		t.Fatalf("expected back to in_progress, got %s", task.Status)
	}
}

func TestTrajectory_BatchRecover_Dedup(t *testing.T) {
	s := newTestStore()
	cfg := DefaultConfig()
	dsvc := NewDispatchService(s, cfg)
	trsvc := NewTrajectoryService(s, cfg)

	res, _ := dsvc.Dispatch(context.Background(), DispatchRequest{
		AreaID:   "area-north",
		GridID:   "grid-n1",
		Type:     domain.TaskTypeGround,
		Priority: domain.PriorityNormal,
		RangerID: "ranger-1",
	})
	_ = dsvc.Start(context.Background(), res.TaskID)

	now := time.Now()
	pts := []PointInput{
		{Seq: 1, Lat: 30.500, Lng: 102.100, Timestamp: now},
		{Seq: 2, Lat: 30.501, Lng: 102.100, Timestamp: now},
	}
	r1, _ := trsvc.BatchRecover(context.Background(), TrajectoryReport{
		TaskID: res.TaskID, TerminalID: "term-1", Points: pts,
	})
	if r1.PointsAdded != 2 {
		t.Fatalf("expected 2 added, got %d", r1.PointsAdded)
	}
	// Re-upload same points + one new — should dedup.
	pts2 := []PointInput{
		{Seq: 1, Lat: 30.500, Lng: 102.100, Timestamp: now},
		{Seq: 2, Lat: 30.501, Lng: 102.100, Timestamp: now},
		{Seq: 3, Lat: 30.502, Lng: 102.100, Timestamp: now},
	}
	r2, _ := trsvc.BatchRecover(context.Background(), TrajectoryReport{
		TaskID: res.TaskID, TerminalID: "term-1", Points: pts2,
	})
	if r2.PointsAdded != 1 {
		t.Fatalf("expected 1 new point after dedup, got %d", r2.PointsAdded)
	}
	traj := s.GetTrajectory(res.TaskID)
	if len(traj) != 3 {
		t.Fatalf("expected 3 total points, got %d", len(traj))
	}
}

func TestEquipment_IssueAndReturn(t *testing.T) {
	s := newTestStore()
	eqsvc := NewEquipmentService(s)

	rec, err := eqsvc.Issue(context.Background(), IssueRequest{
		EquipmentID: "eq-1",
		TaskID:      "task-1",
		RangerID:    "ranger-1",
	})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	if rec.Status != domain.RecordIssued {
		t.Fatalf("expected issued, got %s", rec.Status)
	}

	ret, err := eqsvc.Return(context.Background(), ReturnRequest{RecordID: rec.ID})
	if err != nil {
		t.Fatalf("return: %v", err)
	}
	if ret.Status != domain.RecordReturned {
		t.Fatalf("expected returned, got %s", ret.Status)
	}
}

func TestEvent_CreateReassignResolve(t *testing.T) {
	s := newTestStore()
	evsvc := NewEventService(s)

	ev, err := evsvc.Create(context.Background(), CreateEventRequest{
		TaskID:      "task-1",
		AreaID:      "area-north",
		GridID:      "grid-n1",
		ReportedBy:  "ranger-1",
		Type:        "illegal_logging",
		Description: "发现疑似盗伐痕迹",
		Severity:    domain.SeverityHigh,
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if ev.Status != domain.EventOpen {
		t.Fatalf("expected open, got %s", ev.Status)
	}

	reassigned, err := evsvc.Reassign(context.Background(), ev.ID, "ranger-2")
	if err != nil {
		t.Fatalf("reassign: %v", err)
	}
	if reassigned.Status != domain.EventReassigned || reassigned.ReassignedTo != "ranger-2" {
		t.Fatalf("unexpected reassigned state: %+v", reassigned)
	}

	resolved, err := evsvc.Resolve(context.Background(), ev.ID, "已核实为合法采伐")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if resolved.Status != domain.EventResolved {
		t.Fatalf("expected resolved, got %s", resolved.Status)
	}
}

func TestAssessment_MonthlyScoring(t *testing.T) {
	s := newTestStore()
	cfg := DefaultConfig()
	dsvc := NewDispatchService(s, cfg)
	eqsvc := NewEquipmentService(s)
	evsvc := NewEventService(s)
	asvc := NewAssessmentService(s, cfg)

	// Dispatch and complete a task.
	res, _ := dsvc.Dispatch(context.Background(), DispatchRequest{
		AreaID:   "area-north",
		GridID:   "grid-n1",
		Type:     domain.TaskTypeGround,
		Priority: domain.PriorityNormal,
		RangerID: "ranger-1",
	})
	_ = dsvc.Start(context.Background(), res.TaskID)
	_ = dsvc.Complete(context.Background(), res.TaskID)

	// Issue and return equipment.
	rec, _ := eqsvc.Issue(context.Background(), IssueRequest{
		EquipmentID: "eq-1", TaskID: res.TaskID, RangerID: "ranger-1",
	})
	_, _ = eqsvc.Return(context.Background(), ReturnRequest{RecordID: rec.ID})

	// Report and resolve an event.
	ev, _ := evsvc.Create(context.Background(), CreateEventRequest{
		TaskID: res.TaskID, AreaID: "area-north", GridID: "grid-n1",
		ReportedBy: "ranger-1", Type: "fire_risk", Severity: domain.SeverityMedium,
	})
	_, _ = evsvc.Resolve(context.Background(), ev.ID, "false alarm")

	now := time.Now()
	assessments, err := asvc.MonthlyAssessment(context.Background(), now.Year(), int(now.Month()))
	if err != nil {
		t.Fatalf("assessment: %v", err)
	}
	var found bool
	for _, a := range assessments {
		if a.RangerID == "ranger-1" {
			found = true
			if a.TasksCompleted != 1 {
				t.Fatalf("expected 1 completed task, got %d", a.TasksCompleted)
			}
			if a.EquipmentReturned != 1 {
				t.Fatalf("expected 1 returned equipment, got %d", a.EquipmentReturned)
			}
			if a.EventsResolved != 1 {
				t.Fatalf("expected 1 resolved event, got %d", a.EventsResolved)
			}
			if a.Score != 101 { // 100 base + 1 bonus for resolved event
				t.Fatalf("expected score 101, got %.1f", a.Score)
			}
		}
	}
	if !found {
		t.Fatal("ranger-1 assessment not found")
	}
}
