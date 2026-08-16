package service

import (
	"context"
	"fmt"
	"time"

	"github.com/hualong/forest-patrol/internal/domain"
	"github.com/hualong/forest-patrol/internal/store"
)

// EventService manages abnormal events: creation, reassignment, and
// resolution.
type EventService struct {
	store *store.Store
}

// NewEventService creates an EventService.
func NewEventService(s *store.Store) *EventService {
	return &EventService{store: s}
}

// CreateEventRequest is the input for reporting an abnormal event.
type CreateEventRequest struct {
	TaskID      string
	AreaID      string
	GridID      string
	ReportedBy  string
	Type        string
	Description string
	Severity    domain.EventSeverity
}

// Create records a new abnormal event.
func (svc *EventService) Create(ctx context.Context, req CreateEventRequest) (*domain.AbnormalEvent, error) {
	event := &domain.AbnormalEvent{
		ID:          svc.store.NextID("event"),
		TaskID:      req.TaskID,
		AreaID:      req.AreaID,
		GridID:      req.GridID,
		ReportedBy:  req.ReportedBy,
		Type:        req.Type,
		Description: req.Description,
		Severity:    req.Severity,
		Status:      domain.EventOpen,
		CreatedAt:   time.Now(),
	}
	svc.store.PutEvent(event)
	return event, nil
}

// Reassign transfers an event to another ranger for follow-up.
func (svc *EventService) Reassign(ctx context.Context, eventID, toRanger string) (*domain.AbnormalEvent, error) {
	var result *domain.AbnormalEvent
	err := svc.store.MutateEvent(eventID, func(e *domain.AbnormalEvent) error {
		if err := e.Reassign(toRanger, time.Now()); err != nil {
			return err
		}
		result = e
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("reassign event: %w", err)
	}
	return result, nil
}

// Resolve closes an event with a resolution note.
func (svc *EventService) Resolve(ctx context.Context, eventID, resolution string) (*domain.AbnormalEvent, error) {
	var result *domain.AbnormalEvent
	err := svc.store.MutateEvent(eventID, func(e *domain.AbnormalEvent) error {
		if err := e.Resolve(resolution, time.Now()); err != nil {
			return err
		}
		result = e
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("resolve event: %w", err)
	}
	return result, nil
}

// GetEvent retrieves an event by ID.
func (svc *EventService) GetEvent(eventID string) (*domain.AbnormalEvent, error) {
	e, ok := svc.store.GetEvent(eventID)
	if !ok {
		return nil, store.ErrEventNotFound
	}
	return e, nil
}
