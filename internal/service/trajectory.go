package service

import (
	"context"
	"fmt"
	"time"

	"github.com/hualong/forest-patrol/internal/domain"
	"github.com/hualong/forest-patrol/internal/store"
)

// TrajectoryService handles trajectory reporting, deviation detection,
// and offline breakpoint-resume recovery.
type TrajectoryService struct {
	store *store.Store
	cfg   *Config
}

// NewTrajectoryService creates a TrajectoryService.
func NewTrajectoryService(s *store.Store, cfg *Config) *TrajectoryService {
	return &TrajectoryService{store: s, cfg: cfg}
}

// PointInput is a single trajectory reading received from a terminal.
type PointInput struct {
	Seq       int
	Lat       float64
	Lng       float64
	Timestamp time.Time
}

// TrajectoryReport is the input for reporting trajectory points.
type TrajectoryReport struct {
	TaskID     string
	TerminalID string
	Points     []PointInput
}

// TrajectoryResult is the outcome of a trajectory upload.
type TrajectoryResult struct {
	PointsAdded   int     `json:"points_added"`
	MaxDeviationM float64 `json:"max_deviation_m"`
	Deviated      bool    `json:"deviated"`
}

// Report processes incoming trajectory points, checks for grid
// deviation, and updates the task state accordingly.
func (svc *TrajectoryService) Report(ctx context.Context, req TrajectoryReport) (*TrajectoryResult, error) {
	task, ok := svc.store.GetTask(req.TaskID)
	if !ok {
		return nil, store.ErrTaskNotFound
	}
	if task.Status.IsTerminal() || task.Status == domain.StatusDisplaced {
		return nil, fmt.Errorf("cannot report trajectory for task in status %s", task.Status)
	}

	now := time.Now()
	svc.store.TouchTerminal(req.TerminalID, task.RangerID, now)

	grid, ok := svc.store.GetGrid(task.AreaID, task.GridID)
	if !ok {
		return nil, fmt.Errorf("grid %s/%s not found", task.AreaID, task.GridID)
	}

	var maxDev float64
	var domainPoints []*domain.TrajectoryPoint
	for _, p := range req.Points {
		dp := &domain.TrajectoryPoint{
			Seq:        p.Seq,
			TaskID:     req.TaskID,
			Lat:        p.Lat,
			Lng:        p.Lng,
			Timestamp:  p.Timestamp,
			UploadedAt: now,
		}
		dev := grid.DeviationMeters(p.Lat, p.Lng)
		if dev > maxDev {
			maxDev = dev
		}
		domainPoints = append(domainPoints, dp)
	}

	added := svc.store.AddTrajectory(req.TaskID, domainPoints...)

	deviated := false
	if maxDev > svc.cfg.DeviationLimitM {
		deviated = true
		_ = svc.store.MutateTask(req.TaskID, func(t *domain.PatrolTask) error {
			t.MarkDeviated(maxDev)
			return nil
		})
	}

	return &TrajectoryResult{PointsAdded: added, MaxDeviationM: maxDev, Deviated: deviated}, nil
}

// ResolveDeviation records the field explanation for a deviated task.
func (svc *TrajectoryService) ResolveDeviation(ctx context.Context, taskID, explanation string) error {
	return svc.store.MutateTask(taskID, func(t *domain.PatrolTask) error {
		return t.ResolveDeviation(explanation)
	})
}

// BatchRecover handles breakpoint-resume upload of buffered trajectory
// data after a terminal reconnects. Points are deduplicated by sequence
// number so that partial retransmissions do not create duplicates.
func (svc *TrajectoryService) BatchRecover(ctx context.Context, req TrajectoryReport) (*TrajectoryResult, error) {
	task, ok := svc.store.GetTask(req.TaskID)
	if !ok {
		return nil, store.ErrTaskNotFound
	}

	now := time.Now()
	svc.store.TouchTerminal(req.TerminalID, task.RangerID, now)

	grid, ok := svc.store.GetGrid(task.AreaID, task.GridID)
	if !ok {
		return nil, fmt.Errorf("grid %s/%s not found", task.AreaID, task.GridID)
	}

	var maxDev float64
	var domainPoints []*domain.TrajectoryPoint
	for _, p := range req.Points {
		dp := &domain.TrajectoryPoint{
			Seq:        p.Seq,
			TaskID:     req.TaskID,
			Lat:        p.Lat,
			Lng:        p.Lng,
			Timestamp:  p.Timestamp,
			UploadedAt: now,
			Recovered:  true,
		}
		dev := grid.DeviationMeters(p.Lat, p.Lng)
		if dev > maxDev {
			maxDev = dev
		}
		domainPoints = append(domainPoints, dp)
	}

	added := svc.store.AddTrajectory(req.TaskID, domainPoints...)

	if maxDev > svc.cfg.DeviationLimitM {
		_ = svc.store.MutateTask(req.TaskID, func(t *domain.PatrolTask) error {
			t.MarkDeviated(maxDev)
			return nil
		})
	}

	return &TrajectoryResult{PointsAdded: added, MaxDeviationM: maxDev}, nil
}

// OfflineStatus describes a terminal's connectivity state.
type OfflineStatus struct {
	Online       bool
	MustBackfill bool
	LastSeenAt   time.Time
	OfflineFor   time.Duration
}

// CheckOffline determines whether a terminal has exceeded the offline
// threshold and must backfill buffered data.
func (svc *TrajectoryService) CheckOffline(ctx context.Context, terminalID string) (*OfflineStatus, error) {
	term, ok := svc.store.GetTerminal(terminalID)
	if !ok {
		return &OfflineStatus{Online: true}, nil
	}
	now := time.Now()
	return &OfflineStatus{
		Online:       !term.IsOffline(now),
		MustBackfill: term.MustBackfill(now),
		LastSeenAt:   term.LastSeenAt,
		OfflineFor:   now.Sub(term.LastSeenAt),
	}, nil
}
