package service

import (
	"context"
	"fmt"
	"time"

	"github.com/hualong/forest-patrol/internal/domain"
	"github.com/hualong/forest-patrol/internal/store"
)

// EquipmentService manages equipment issue and return transactions.
type EquipmentService struct {
	store *store.Store
}

// NewEquipmentService creates an EquipmentService.
func NewEquipmentService(s *store.Store) *EquipmentService {
	return &EquipmentService{store: s}
}

// IssueRequest is the input for issuing equipment.
type IssueRequest struct {
	EquipmentID string
	TaskID      string
	RangerID    string
}

// Issue issues an equipment item to a ranger for a task.
func (svc *EquipmentService) Issue(ctx context.Context, req IssueRequest) (*domain.EquipmentRecord, error) {
	rec, err := svc.store.IssueEquipment(req.EquipmentID, req.TaskID, req.RangerID, time.Now())
	if err != nil {
		return nil, fmt.Errorf("issue equipment: %w", err)
	}
	return rec, nil
}

// ReturnRequest is the input for returning equipment.
type ReturnRequest struct {
	RecordID string
}

// Return completes an equipment return transaction.
func (svc *EquipmentService) Return(ctx context.Context, req ReturnRequest) (*domain.EquipmentRecord, error) {
	rec, err := svc.store.ReturnEquipment(req.RecordID, time.Now())
	if err != nil {
		return nil, fmt.Errorf("return equipment: %w", err)
	}
	return rec, nil
}

// ListRecords returns all equipment records.
func (svc *EquipmentService) ListRecords() []*domain.EquipmentRecord {
	return svc.store.ListEquipmentRecords()
}
