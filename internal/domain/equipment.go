package domain

import (
	"errors"
	"fmt"
	"time"
)

// EquipmentStatus represents whether an item is available or in use.
type EquipmentStatus string

const (
	EquipmentAvailable EquipmentStatus = "available"
	EquipmentInUse     EquipmentStatus = "in_use"
	EquipmentRetired   EquipmentStatus = "retired"
)

// Equipment is a physical asset that can be issued to a ranger.
type Equipment struct {
	ID     string
	Name   string
	Status EquipmentStatus
}

// EquipmentRecordStatus tracks the lifecycle of a single issue transaction.
type EquipmentRecordStatus string

const (
	RecordIssued   EquipmentRecordStatus = "issued"
	RecordReturned EquipmentRecordStatus = "returned"
)

// EquipmentRecord links equipment to a task and ranger for issue/return.
type EquipmentRecord struct {
	ID          string                `json:"id"`
	EquipmentID string                `json:"equipment_id"`
	TaskID      string                `json:"task_id"`
	RangerID    string                `json:"ranger_id"`
	IssuedAt    time.Time             `json:"issued_at"`
	ReturnedAt  time.Time             `json:"returned_at"`
	Status      EquipmentRecordStatus `json:"status"`
}

// ErrEquipmentUnavailable is returned when equipment is already in use.
var ErrEquipmentUnavailable = errors.New("equipment is not available")

// ErrAlreadyReturned is returned when return is attempted twice.
var ErrAlreadyReturned = errors.New("equipment already returned")

// Issue marks the equipment as in use and populates the record.
func (e *Equipment) Issue(record *EquipmentRecord, now time.Time) error {
	if e.Status != EquipmentAvailable {
		return fmt.Errorf("%w: %s", ErrEquipmentUnavailable, e.ID)
	}
	e.Status = EquipmentInUse
	record.IssuedAt = now
	record.Status = RecordIssued
	return nil
}

// Return marks the equipment as available and completes the record.
func (e *Equipment) Return(record *EquipmentRecord, now time.Time) error {
	if e.Status != EquipmentInUse {
		return ErrAlreadyReturned
	}
	e.Status = EquipmentAvailable
	record.ReturnedAt = now
	record.Status = RecordReturned
	return nil
}
