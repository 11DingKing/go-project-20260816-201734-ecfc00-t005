package domain

import (
	"testing"
	"time"
)

func TestTaskTransition_ValidPath(t *testing.T) {
	now := time.Now()
	task := &PatrolTask{
		Type:     TaskTypeGround,
		Status:   StatusDraft,
		Priority: PriorityNormal,
	}
	if err := task.Transition(StatusDispatched, now); err != nil {
		t.Fatalf("draft -> dispatched: %v", err)
	}
	if task.Status != StatusDispatched || task.DispatchedAt.IsZero() {
		t.Fatalf("expected dispatched state with timestamp, got %s", task.Status)
	}
	if err := task.Transition(StatusInProgress, now.Add(time.Minute)); err != nil {
		t.Fatalf("dispatched -> in_progress: %v", err)
	}
	if err := task.Transition(StatusCompleted, now.Add(2*time.Minute)); err != nil {
		t.Fatalf("in_progress -> completed: %v", err)
	}
	if !task.Status.IsTerminal() {
		t.Fatalf("expected terminal status, got %s", task.Status)
	}
}

func TestTaskTransition_InvalidPath(t *testing.T) {
	now := time.Now()
	completed := &PatrolTask{Type: TaskTypeGround, Status: StatusCompleted}
	if err := completed.Transition(StatusInProgress, now); err == nil {
		t.Fatal("expected error transitioning from completed to in_progress")
	}
	draft := &PatrolTask{Type: TaskTypeGround, Status: StatusDraft}
	if err := draft.Transition(StatusCompleted, now); err == nil {
		t.Fatal("expected error transitioning from draft to completed")
	}
	if err := draft.Transition(StatusDispatched, now); err != nil {
		t.Fatalf("draft -> dispatched should succeed: %v", err)
	}
	if err := draft.Transition(StatusCompleted, now); err == nil {
		t.Fatal("expected error transitioning from dispatched to completed (must start first)")
	}
}

func TestFlightApproval_LeadTime(t *testing.T) {
	now := time.Now()
	fresh := &FlightApproval{
		SubmittedAt:   now.Add(-30 * time.Minute),
		AirspaceClear: true,
		WeatherClear:  true,
	}
	if fresh.MeetsLeadTime(now) {
		t.Fatal("approval submitted 30min ago should not meet 2h lead time")
	}
	old := &FlightApproval{
		SubmittedAt:   now.Add(-2 * time.Hour).Add(-time.Second),
		AirspaceClear: true,
		WeatherClear:  true,
	}
	if !old.MeetsLeadTime(now) {
		t.Fatal("approval submitted >2h ago should meet lead time")
	}
	task := &PatrolTask{
		Type:           TaskTypeDrone,
		Status:         StatusDraft,
		FlightApproval: fresh,
	}
	if err := task.Transition(StatusDispatched, now); err == nil {
		t.Fatal("drone task with fresh approval should fail dispatch")
	}
	task.FlightApproval = old
	if err := task.Transition(StatusDispatched, now); err != nil {
		t.Fatalf("drone task with old approval should dispatch: %v", err)
	}
}

func TestTaskDeviation_RequiresExplanation(t *testing.T) {

	task := &PatrolTask{Type: TaskTypeGround, Status: StatusInProgress}
	task.MarkDeviated(750)
	if task.Status != StatusDeviated || !task.HasDeviation {
		t.Fatalf("expected deviated status, got %s", task.Status)
	}
	if err := task.ResolveDeviation(""); err == nil {
		t.Fatal("empty explanation should fail")
	}
	if err := task.ResolveDeviation("crossed grid boundary to track suspicious vehicle"); err != nil {
		t.Fatalf("resolve deviation with explanation: %v", err)
	}
	if task.Status != StatusInProgress || task.HasDeviation {
		t.Fatal("expected task back to in_progress after resolving deviation")
	}
}

func TestHaversineDistance(t *testing.T) {
	// Distance between two points ~1 degree apart in latitude.
	d := HaversineMeters(30.0, 102.0, 31.0, 102.0)
	if d < 110000 || d > 112000 {
		t.Fatalf("expected ~111km, got %.1f", d)
	}
	// Same point should be zero.
	if d0 := HaversineMeters(30.0, 102.0, 30.0, 102.0); d0 > 1 {
		t.Fatalf("expected ~0m, got %.2f", d0)
	}
	grid := &ResponsibilityGrid{CenterLat: 30.0, CenterLng: 102.0, RadiusM: 1000}
	dev := grid.DeviationMeters(30.0, 102.0)
	if dev > 0 {
		t.Fatalf("point at center should have negative deviation, got %.1f", dev)
	}
	// Move ~111km north — well outside a 1km grid.
	dev2 := grid.DeviationMeters(31.0, 102.0)
	if dev2 < 100000 {
		t.Fatalf("expected large positive deviation, got %.1f", dev2)
	}
}

func TestTerminalOfflineDetection(t *testing.T) {
	now := time.Now()
	term := &Terminal{ID: "t1", LastSeenAt: now.Add(-10 * time.Minute)}
	if term.IsOffline(now) {
		t.Fatal("terminal seen 10min ago should be online")
	}
	term.LastSeenAt = now.Add(-45 * time.Minute)
	if !term.IsOffline(now) {
		t.Fatal("terminal seen 45min ago should be offline")
	}
	if !term.MustBackfill(now) {
		t.Fatal("offline terminal within recovery window must backfill")
	}
	term.LastSeenAt = now.Add(-2 * time.Hour)
	if term.MustBackfill(now) {
		t.Fatal("terminal offline >1h beyond threshold should not require backfill")
	}
}
