package domain

import (
	"errors"
	"fmt"
	"time"
)

// TaskType defines the kind of patrol a task represents.
type TaskType string

const (
	TaskTypeGround   TaskType = "ground"   // 实地巡护
	TaskTypeDrone    TaskType = "drone"    // 无人机巡护
	TaskTypeCombined TaskType = "combined" // 巡护车与无人机组合
)

// Priority determines which task wins a resource conflict.
type Priority int

const (
	PriorityNormal Priority = iota
	PriorityHigh
	PriorityUrgent
)

func (p Priority) String() string {
	switch p {
	case PriorityHigh:
		return "high"
	case PriorityUrgent:
		return "urgent"
	default:
		return "normal"
	}
}

// ParsePriority converts a string to a Priority value.
func ParsePriority(s string) (Priority, bool) {
	switch s {
	case "", "normal":
		return PriorityNormal, true
	case "high":
		return PriorityHigh, true
	case "urgent":
		return PriorityUrgent, true
	default:
		return PriorityNormal, false
	}
}

// ParseTaskType converts a string to a TaskType value.
func ParseTaskType(s string) (TaskType, bool) {
	switch s {
	case "ground":
		return TaskTypeGround, true
	case "drone":
		return TaskTypeDrone, true
	case "combined":
		return TaskTypeCombined, true
	default:
		return "", false
	}
}

// TaskStatus represents the lifecycle state of a patrol task.
type TaskStatus string

const (
	StatusDraft      TaskStatus = "draft"
	StatusDispatched TaskStatus = "dispatched"
	StatusInProgress TaskStatus = "in_progress"
	StatusDeviated   TaskStatus = "deviated"
	StatusDisplaced  TaskStatus = "displaced" // bumped due to priority conflict
	StatusTimedOut   TaskStatus = "timed_out"
	StatusEscalated  TaskStatus = "escalated"
	StatusCompleted  TaskStatus = "completed"
	StatusCancelled  TaskStatus = "cancelled"
)

// IsActive reports whether a task currently holds resources.
func (s TaskStatus) IsActive() bool {
	switch s {
	case StatusDispatched, StatusInProgress, StatusDeviated:
		return true
	default:
		return false
	}
}

// IsTerminal reports whether the task has reached a final state.
func (s TaskStatus) IsTerminal() bool {
	return s == StatusCompleted || s == StatusCancelled
}

// FlightApproval captures the mandatory airspace and weather clearance
// that must be submitted at least two hours before a drone takes off.
type FlightApproval struct {
	SubmittedAt   time.Time
	ApprovedAt    time.Time
	AirspaceClear bool
	WeatherClear  bool
}

// RequiredFlightLeadTime is the minimum gap between approval submission
// and drone dispatch (takeoff).
const RequiredFlightLeadTime = 2 * time.Hour

// IsApproved reports whether both airspace and weather are cleared.
func (f *FlightApproval) IsApproved() bool {
	return f != nil && f.AirspaceClear && f.WeatherClear
}

// MeetsLeadTime reports whether the approval was submitted far enough
// in advance relative to the given reference time (dispatch/takeoff).
func (f *FlightApproval) MeetsLeadTime(reference time.Time) bool {
	if f == nil || f.SubmittedAt.IsZero() {
		return false
	}
	return reference.Sub(f.SubmittedAt) >= RequiredFlightLeadTime
}

// PatrolTask is the central aggregate of the patrol dispatch system.
type PatrolTask struct {
	ID           string
	StationID    string
	AreaID       string
	GridID       string
	Type         TaskType
	Priority     Priority
	VehicleID    string
	DroneID      string
	RangerID     string
	PilotID      string
	Status       TaskStatus
	CreatedAt    time.Time
	DispatchedAt time.Time
	StartedAt    time.Time
	CompletedAt  time.Time
	Deadline     time.Time

	FlightApproval *FlightApproval
	IsHighFireRisk bool

	// deviation tracking
	HasDeviation     bool
	DeviationDistM   float64
	FieldExplanation string

	// terminal / offline tracking
	TerminalID string
	LastSeenAt time.Time

	Version int
}

// RequiresDrone reports whether the task involves a drone.
func (t *PatrolTask) RequiresDrone() bool {
	return t.Type == TaskTypeDrone || t.Type == TaskTypeCombined
}

// RequiresVehicle reports whether the task involves a patrol vehicle.
func (t *PatrolTask) RequiresVehicle() bool {
	return t.Type == TaskTypeCombined
}

// ErrInvalidTransition is returned when a status change is not allowed.
var ErrInvalidTransition = errors.New("invalid task status transition")

// ErrFlightApprovalMissing is returned when a drone task lacks approval.
var ErrFlightApprovalMissing = errors.New("drone task requires flight approval")

// ErrFlightLeadTime is returned when approval was not submitted 2h ahead.
var ErrFlightLeadTime = errors.New("flight approval must be submitted at least 2 hours before takeoff")

// ErrEmptyExplanation is returned when a deviation lacks a field note.
var ErrEmptyExplanation = errors.New("field explanation is required to resolve deviation")

var transitionTable = map[TaskStatus]map[TaskStatus]bool{
	StatusDraft: {
		StatusDispatched: true,
		StatusCancelled:  true,
	},
	StatusDispatched: {
		StatusInProgress: true,
		StatusTimedOut:   true,
		StatusDisplaced:  true,
		StatusCancelled:  true,
	},
	StatusInProgress: {
		StatusDeviated:  true,
		StatusCompleted: true,
		StatusTimedOut:  true,
		StatusCancelled: true,
	},
	StatusDeviated: {
		StatusInProgress: true,
		StatusCompleted:  true,
		StatusCancelled:  true,
	},
	StatusDisplaced: {
		StatusDispatched: true,
		StatusCancelled:  true,
	},
	StatusTimedOut: {
		StatusEscalated: true,
	},
	StatusEscalated: {
		StatusCompleted: true,
		StatusCancelled: true,
	},
	StatusCompleted: {},
	StatusCancelled: {},
}

// CanTransitionTo reports whether moving from the current status to the
// target status is permitted by the state machine.
func (t *PatrolTask) CanTransitionTo(target TaskStatus) bool {
	allowed, ok := transitionTable[t.Status]
	if !ok {
		return false
	}
	return allowed[target]
}

// Transition performs a validated status change and returns an error if
// the transition is not allowed or preconditions are unmet.
func (t *PatrolTask) Transition(target TaskStatus, now time.Time) error {
	if !t.CanTransitionTo(target) {
		return fmt.Errorf("%w: %s -> %s", ErrInvalidTransition, t.Status, target)
	}
	switch target {
	case StatusDispatched:
		if t.RequiresDrone() {
			if !t.FlightApproval.IsApproved() {
				return ErrFlightApprovalMissing
			}
			if !t.FlightApproval.MeetsLeadTime(now) {
				return ErrFlightLeadTime
			}
		}
		t.DispatchedAt = now
	case StatusInProgress:
		t.StartedAt = now
	case StatusCompleted:
		t.CompletedAt = now
	}
	t.Status = target
	t.Version++
	return nil
}

// ResolveDeviation records the field explanation and returns the task
// to in-progress state.
func (t *PatrolTask) ResolveDeviation(explanation string) error {
	if t.Status != StatusDeviated {
		return fmt.Errorf("%w: cannot resolve deviation from %s", ErrInvalidTransition, t.Status)
	}
	if explanation == "" {
		return ErrEmptyExplanation
	}
	t.FieldExplanation = explanation
	t.HasDeviation = false
	t.Status = StatusInProgress
	t.Version++
	return nil
}

// MarkDeviated flags the task as having exceeded the grid boundary.
func (t *PatrolTask) MarkDeviated(distM float64) {
	t.HasDeviation = true
	t.DeviationDistM = distM
	if t.Status == StatusInProgress {
		t.Status = StatusDeviated
		t.Version++
	}
}

// IsOverdue reports whether the task deadline has passed while active.
func (t *PatrolTask) IsOverdue(now time.Time) bool {
	return !t.Deadline.IsZero() && now.After(t.Deadline) && t.Status.IsActive()
}

// ActiveOnSameDay reports whether the task is active and its dispatch
// falls on the same calendar day as the given time.
func (t *PatrolTask) ActiveOnSameDay(day time.Time) bool {
	if !t.Status.IsActive() {
		return false
	}
	ref := t.DispatchedAt
	if ref.IsZero() {
		ref = t.CreatedAt
	}
	return sameDay(ref, day)
}

func sameDay(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}
