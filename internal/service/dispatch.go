package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/hualong/forest-patrol/internal/domain"
	"github.com/hualong/forest-patrol/internal/store"
)

// Config holds tunable business-rule parameters.
type Config struct {
	Port             string
	HighFireRisk     bool
	DeviationLimitM  float64
	OfflineThreshold time.Duration
	RecoveryWindow   time.Duration
	FlightLeadTime   time.Duration
	MinDailyPatrols  int
}

// DefaultConfig returns production defaults matching the business rules.
func DefaultConfig() *Config {
	return &Config{
		Port:             "52976",
		HighFireRisk:     true,
		DeviationLimitM:  domain.DeviationLimitM,
		OfflineThreshold: domain.OfflineThreshold,
		RecoveryWindow:   domain.RecoveryWindow,
		FlightLeadTime:   domain.RequiredFlightLeadTime,
		MinDailyPatrols:  domain.MinDailyPatrols,
	}
}

// DispatchService orchestrates task creation, dispatch, conflict
// resolution, and lifecycle transitions.
type DispatchService struct {
	store *store.Store
	cfg   *Config
}

// NewDispatchService creates a DispatchService.
func NewDispatchService(s *store.Store, cfg *Config) *DispatchService {
	return &DispatchService{store: s, cfg: cfg}
}

// DispatchRequest is the input for creating and dispatching a task.
type DispatchRequest struct {
	AreaID         string
	GridID         string
	Type           domain.TaskType
	Priority       domain.Priority
	VehicleID      string
	DroneID        string
	RangerID       string
	PilotID        string
	Deadline       time.Time
	FlightApproval *domain.FlightApproval
}

// DispatchResult is the outcome of a dispatch attempt.
type DispatchResult struct {
	TaskID       string
	Status       domain.TaskStatus
	Conflict     bool
	Displacement *store.Displacement
}

// Dispatch creates a task, validates it, acquires resources atomically,
// and transitions it to the dispatched state.
func (svc *DispatchService) Dispatch(ctx context.Context, req DispatchRequest) (*DispatchResult, error) {
	now := time.Now()

	task := &domain.PatrolTask{
		ID:             svc.store.NextID("task"),
		StationID:      "hualong",
		AreaID:         req.AreaID,
		GridID:         req.GridID,
		Type:           req.Type,
		Priority:       req.Priority,
		VehicleID:      req.VehicleID,
		DroneID:        req.DroneID,
		RangerID:       req.RangerID,
		PilotID:        req.PilotID,
		Status:         domain.StatusDraft,
		CreatedAt:      now,
		Deadline:       req.Deadline,
		FlightApproval: req.FlightApproval,
		IsHighFireRisk: svc.cfg.HighFireRisk,
		Version:        1,
	}

	// Pre-validate flight approval before attempting resource acquisition.
	if task.RequiresDrone() {
		if !task.FlightApproval.IsApproved() {
			return nil, domain.ErrFlightApprovalMissing
		}
		if !task.FlightApproval.MeetsLeadTime(now) {
			return nil, domain.ErrFlightLeadTime
		}
	}

	result, err := svc.store.AcquireAndDispatch(task, now)
	if err != nil {
		if errors.Is(err, store.ErrResourceConflict) {
			return &DispatchResult{Conflict: true}, err
		}
		return nil, err
	}

	return &DispatchResult{
		TaskID:       task.ID,
		Status:       task.Status,
		Conflict:     result.Conflict,
		Displacement: result.Displacement,
	}, nil
}

// Start transitions a dispatched task to in-progress.
func (svc *DispatchService) Start(ctx context.Context, taskID string) error {
	return svc.store.MutateTask(taskID, func(t *domain.PatrolTask) error {
		return t.Transition(domain.StatusInProgress, time.Now())
	})
}

// Complete transitions a task to completed.
func (svc *DispatchService) Complete(ctx context.Context, taskID string) error {
	return svc.store.MutateTask(taskID, func(t *domain.PatrolTask) error {
		return t.Transition(domain.StatusCompleted, time.Now())
	})
}

// Cancel transitions a task to cancelled.
func (svc *DispatchService) Cancel(ctx context.Context, taskID string) error {
	return svc.store.MutateTask(taskID, func(t *domain.PatrolTask) error {
		return t.Transition(domain.StatusCancelled, time.Now())
	})
}

// Review allows the station master to resolve an escalated task.
func (svc *DispatchService) Review(ctx context.Context, taskID string, approve bool) error {
	return svc.store.MutateTask(taskID, func(t *domain.PatrolTask) error {
		if t.Status != domain.StatusEscalated {
			return fmt.Errorf("%w: only escalated tasks can be reviewed", domain.ErrInvalidTransition)
		}
		if approve {
			return t.Transition(domain.StatusCompleted, time.Now())
		}
		return t.Transition(domain.StatusCancelled, time.Now())
	})
}

// GetTask returns a task by ID.
func (svc *DispatchService) GetTask(taskID string) (*domain.PatrolTask, error) {
	t, ok := svc.store.GetTask(taskID)
	if !ok {
		return nil, store.ErrTaskNotFound
	}
	return t, nil
}
