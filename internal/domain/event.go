package domain

import (
	"errors"
	"fmt"
	"time"
)

// EventSeverity classifies the urgency of an abnormal event.
type EventSeverity string

const (
	SeverityLow    EventSeverity = "low"
	SeverityMedium EventSeverity = "medium"
	SeverityHigh   EventSeverity = "high"
)

// EventStatus represents the lifecycle of an abnormal event.
type EventStatus string

const (
	EventOpen       EventStatus = "open"
	EventReassigned EventStatus = "reassigned"
	EventResolved   EventStatus = "resolved"
	EventClosed     EventStatus = "closed"
)

// AbnormalEvent represents a problem detected during patrol that may
// need to be reassigned to another ranger or escalated.
type AbnormalEvent struct {
	ID           string        `json:"id"`
	TaskID       string        `json:"task_id"`
	AreaID       string        `json:"area_id"`
	GridID       string        `json:"grid_id"`
	ReportedBy   string        `json:"reported_by"`
	Type         string        `json:"type"`
	Description  string        `json:"description"`
	Severity     EventSeverity `json:"severity"`
	Status       EventStatus   `json:"status"`
	CreatedAt    time.Time     `json:"created_at"`
	ReassignedTo string        `json:"reassigned_to"`
	ReassignedAt time.Time     `json:"reassigned_at"`
	ResolvedAt   time.Time     `json:"resolved_at"`
	Resolution   string        `json:"resolution"`
}

// ErrEventClosed is returned when an action is attempted on a resolved event.
var ErrEventClosed = errors.New("event is already closed")

// ErrInvalidSeverity is returned for unknown severity strings.
var ErrInvalidSeverity = errors.New("invalid event severity")

// ParseEventSeverity converts a string to an EventSeverity value.
func ParseEventSeverity(s string) (EventSeverity, error) {
	switch s {
	case "low":
		return SeverityLow, nil
	case "medium":
		return SeverityMedium, nil
	case "high":
		return SeverityHigh, nil
	default:
		return "", fmt.Errorf("%w: %s", ErrInvalidSeverity, s)
	}
}

// Reassign transfers the event to another ranger.
func (e *AbnormalEvent) Reassign(to string, now time.Time) error {
	if e.Status == EventClosed || e.Status == EventResolved {
		return fmt.Errorf("%w: %s", ErrEventClosed, e.ID)
	}
	e.ReassignedTo = to
	e.ReassignedAt = now
	e.Status = EventReassigned
	return nil
}

// Resolve closes the event with a resolution note.
func (e *AbnormalEvent) Resolve(resolution string, now time.Time) error {
	if e.Status == EventClosed {
		return fmt.Errorf("%w: %s", ErrEventClosed, e.ID)
	}
	e.Resolution = resolution
	e.ResolvedAt = now
	e.Status = EventResolved
	return nil
}
