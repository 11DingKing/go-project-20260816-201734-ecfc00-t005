package store

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/hualong/forest-patrol/internal/domain"
)

// Sentinel errors returned by the store.
var (
	ErrTaskNotFound      = errors.New("task not found")
	ErrResourceConflict  = errors.New("resource conflict: lower priority task rejected")
	ErrEquipmentNotFound = errors.New("equipment not found")
	ErrRecordNotFound    = errors.New("equipment record not found")
	ErrEventNotFound     = errors.New("event not found")
	ErrDuplicateTask     = errors.New("task already exists")
)

// Displacement records that an existing task was bumped so that a
// higher-priority task could take over its resources.
type Displacement struct {
	TaskID    string `json:"task_id"`
	RangerID  string `json:"ranger_id"`
	PilotID   string `json:"pilot_id"`
	Reason    string `json:"reason"`
	NewTaskID string `json:"new_task_id"`
}

// AcquireResult describes the outcome of attempting to lock resources
// for a task.
type AcquireResult struct {
	Conflict     bool
	Displacement *Displacement
}

// Store is a concurrency-safe in-memory persistence layer.
type Store struct {
	mu           sync.Mutex
	tasks        map[string]*domain.PatrolTask
	areas        map[string]*domain.PatrolArea
	drones       map[string]*domain.Drone
	vehicles     map[string]*domain.PatrolVehicle
	equipment    map[string]*domain.Equipment
	eqRecords    map[string]*domain.EquipmentRecord
	events       map[string]*domain.AbnormalEvent
	trajectories map[string][]*domain.TrajectoryPoint
	terminals    map[string]*domain.Terminal
	seq          atomic.Int64
}

// New creates a new empty Store.
func New() *Store {
	return &Store{
		tasks:        make(map[string]*domain.PatrolTask),
		areas:        make(map[string]*domain.PatrolArea),
		drones:       make(map[string]*domain.Drone),
		vehicles:     make(map[string]*domain.PatrolVehicle),
		equipment:    make(map[string]*domain.Equipment),
		eqRecords:    make(map[string]*domain.EquipmentRecord),
		events:       make(map[string]*domain.AbnormalEvent),
		trajectories: make(map[string][]*domain.TrajectoryPoint),
		terminals:    make(map[string]*domain.Terminal),
	}
}

// NextID generates a unique monotonically increasing identifier.
func (s *Store) NextID(prefix string) string {
	n := s.seq.Add(1)
	return fmt.Sprintf("%s-%d", prefix, n)
}

// --- Seed ---

// Seed populates the store with demo data for the Hualong protection
// station, including areas, grids, drones, vehicles, and equipment.
func (s *Store) Seed() {
	area1 := &domain.PatrolArea{ID: "area-north", Name: "华隆北片区", Grids: make(map[string]*domain.ResponsibilityGrid)}
	area1.Grids["grid-n1"] = &domain.ResponsibilityGrid{ID: "grid-n1", AreaID: "area-north", Name: "北一网格", CenterLat: 30.50, CenterLng: 102.10, RadiusM: 1000}
	area1.Grids["grid-n2"] = &domain.ResponsibilityGrid{ID: "grid-n2", AreaID: "area-north", Name: "北二网格", CenterLat: 30.52, CenterLng: 102.12, RadiusM: 1000}
	s.PutArea(area1)

	area2 := &domain.PatrolArea{ID: "area-south", Name: "华隆南片区", Grids: make(map[string]*domain.ResponsibilityGrid)}
	area2.Grids["grid-s1"] = &domain.ResponsibilityGrid{ID: "grid-s1", AreaID: "area-south", Name: "南一网格", CenterLat: 30.40, CenterLng: 102.00, RadiusM: 1000}
	s.PutArea(area2)

	s.PutDrone(&domain.Drone{ID: "drone-1", Name: "巡护无人机1号", Model: "DJI-M300"})
	s.PutDrone(&domain.Drone{ID: "drone-2", Name: "巡护无人机2号", Model: "DJI-M350"})

	s.PutVehicle(&domain.PatrolVehicle{ID: "vehicle-1", Name: "巡护车1号", Plate: "华A12345"})
	s.PutVehicle(&domain.PatrolVehicle{ID: "vehicle-2", Name: "巡护车2号", Plate: "华A67890"})

	for _, eq := range []*domain.Equipment{
		{ID: "eq-1", Name: "对讲机", Status: domain.EquipmentAvailable},
		{ID: "eq-2", Name: "GPS终端", Status: domain.EquipmentAvailable},
		{ID: "eq-3", Name: "灭火器", Status: domain.EquipmentAvailable},
		{ID: "eq-4", Name: "急救包", Status: domain.EquipmentAvailable},
	} {
		s.PutEquipment(eq)
	}
}

// --- Area / Grid ---

func (s *Store) PutArea(a *domain.PatrolArea) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.areas[a.ID] = a
}

func (s *Store) GetArea(id string) (*domain.PatrolArea, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.areas[id]
	return a, ok
}

func (s *Store) ListAreas() []*domain.PatrolArea {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := make([]*domain.PatrolArea, 0, len(s.areas))
	for _, a := range s.areas {
		result = append(result, a)
	}
	return result
}

func (s *Store) GetGrid(areaID, gridID string) (*domain.ResponsibilityGrid, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.areas[areaID]
	if !ok {
		return nil, false
	}
	g, ok := a.Grids[gridID]
	return g, ok
}

// --- Drone / Vehicle ---

func (s *Store) PutDrone(d *domain.Drone) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.drones[d.ID] = d
}

func (s *Store) PutVehicle(v *domain.PatrolVehicle) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.vehicles[v.ID] = v
}

// --- Task ---

// AcquireAndDispatch atomically checks for area, drone, and vehicle
// conflicts, transitions the task to dispatched, and stores it. When a
// conflict is found and the new task has strictly higher priority, the
// existing task is displaced (moved to StatusDisplaced). Otherwise the
// new task is rejected with ErrResourceConflict.
func (s *Store) AcquireAndDispatch(task *domain.PatrolTask, now time.Time) (*AcquireResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.tasks[task.ID]; exists {
		return nil, fmt.Errorf("%w: %s", ErrDuplicateTask, task.ID)
	}

	var displacement *Displacement

	// 1. Area concurrent-occupation conflict
	for _, existing := range s.tasks {
		if existing.ID == task.ID || existing.AreaID != task.AreaID {
			continue
		}
		if !existing.Status.IsActive() {
			continue
		}
		if task.Priority > existing.Priority {
			displacement = s.displaceLocked(existing, task.ID, "area concurrent conflict")
		} else {
			return &AcquireResult{Conflict: true}, ErrResourceConflict
		}
	}

	// 2. Drone same-day double-booking
	if task.DroneID != "" {
		for _, existing := range s.tasks {
			if existing.ID == task.ID || existing.DroneID != task.DroneID {
				continue
			}
			if !existing.ActiveOnSameDay(now) {
				continue
			}
			if task.Priority > existing.Priority {
				displacement = s.displaceLocked(existing, task.ID, "drone double-booked")
			} else {
				return &AcquireResult{Conflict: true}, ErrResourceConflict
			}
		}
	}

	// 3. Vehicle same-day double-booking
	if task.VehicleID != "" {
		for _, existing := range s.tasks {
			if existing.ID == task.ID || existing.VehicleID != task.VehicleID {
				continue
			}
			if !existing.ActiveOnSameDay(now) {
				continue
			}
			if task.Priority > existing.Priority {
				displacement = s.displaceLocked(existing, task.ID, "vehicle double-booked")
			} else {
				return &AcquireResult{Conflict: true}, ErrResourceConflict
			}
		}
	}

	if err := task.Transition(domain.StatusDispatched, now); err != nil {
		return nil, err
	}

	s.tasks[task.ID] = task
	return &AcquireResult{Conflict: displacement != nil, Displacement: displacement}, nil
}

// displaceLocked moves an existing task to StatusDisplaced.
func (s *Store) displaceLocked(existing *domain.PatrolTask, newTaskID, reason string) *Displacement {
	existing.Status = domain.StatusDisplaced
	existing.Version++
	return &Displacement{
		TaskID:    existing.ID,
		RangerID:  existing.RangerID,
		PilotID:   existing.PilotID,
		Reason:    reason,
		NewTaskID: newTaskID,
	}
}

func (s *Store) GetTask(id string) (*domain.PatrolTask, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tasks[id]
	return t, ok
}

// MutateTask performs an atomic read-modify-write on a task.
func (s *Store) MutateTask(id string, fn func(*domain.PatrolTask) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tasks[id]
	if !ok {
		return ErrTaskNotFound
	}
	return fn(t)
}

func (s *Store) ListTasks() []*domain.PatrolTask {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := make([]*domain.PatrolTask, 0, len(s.tasks))
	for _, t := range s.tasks {
		result = append(result, t)
	}
	return result
}

// ListActiveTasks returns all tasks that currently hold resources.
func (s *Store) ListActiveTasks() []*domain.PatrolTask {
	s.mu.Lock()
	defer s.mu.Unlock()
	var result []*domain.PatrolTask
	for _, t := range s.tasks {
		if t.Status.IsActive() {
			result = append(result, t)
		}
	}
	return result
}

// CountPatrolsOnDay returns the number of completed or in-progress
// patrols of the given type for the given area on the given day.
func (s *Store) CountPatrolsOnDay(areaID string, day time.Time, taskType domain.TaskType) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	count := 0
	for _, t := range s.tasks {
		if t.AreaID != areaID || t.Type != taskType {
			continue
		}
		ref := t.CompletedAt
		if ref.IsZero() {
			ref = t.StartedAt
		}
		if ref.IsZero() {
			ref = t.DispatchedAt
		}
		if ref.IsZero() {
			continue
		}
		if sameDay(ref, day) && (t.Status == domain.StatusCompleted || t.Status == domain.StatusInProgress) {
			count++
		}
	}
	return count
}

// --- Trajectory ---

// AddTrajectory stores trajectory points for a task. Points with a
// sequence number that already exists are skipped (idempotent backfill).
func (s *Store) AddTrajectory(taskID string, points ...*domain.TrajectoryPoint) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	existing := s.trajectories[taskID]
	seen := make(map[int]bool, len(existing))
	for _, p := range existing {
		seen[p.Seq] = true
	}
	added := 0
	for _, p := range points {
		if p == nil || seen[p.Seq] {
			continue
		}
		seen[p.Seq] = true
		existing = append(existing, p)
		added++
	}
	s.trajectories[taskID] = existing
	return added
}

func (s *Store) GetTrajectory(taskID string) []*domain.TrajectoryPoint {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]*domain.TrajectoryPoint(nil), s.trajectories[taskID]...)
}

// --- Terminal ---

func (s *Store) TouchTerminal(terminalID, rangerID string, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.terminals[terminalID]
	if !ok {
		t = &domain.Terminal{ID: terminalID, RangerID: rangerID}
		s.terminals[terminalID] = t
	}
	t.LastSeenAt = now
}

func (s *Store) GetTerminal(id string) (*domain.Terminal, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.terminals[id]
	return t, ok
}

// --- Equipment ---

func (s *Store) PutEquipment(e *domain.Equipment) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.equipment[e.ID] = e
}

func (s *Store) GetEquipment(id string) (*domain.Equipment, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.equipment[id]
	return e, ok
}

// IssueEquipment atomically issues an equipment item to a ranger.
func (s *Store) IssueEquipment(eqID, taskID, rangerID string, now time.Time) (*domain.EquipmentRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	eq, ok := s.equipment[eqID]
	if !ok {
		return nil, ErrEquipmentNotFound
	}
	record := &domain.EquipmentRecord{
		ID:          s.NextID("eqrec"),
		EquipmentID: eqID,
		TaskID:      taskID,
		RangerID:    rangerID,
	}
	if err := eq.Issue(record, now); err != nil {
		return nil, err
	}
	s.eqRecords[record.ID] = record
	return record, nil
}

// ReturnEquipment atomically returns an equipment item.
func (s *Store) ReturnEquipment(recordID string, now time.Time) (*domain.EquipmentRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	record, ok := s.eqRecords[recordID]
	if !ok {
		return nil, ErrRecordNotFound
	}
	eq, ok := s.equipment[record.EquipmentID]
	if !ok {
		return nil, ErrEquipmentNotFound
	}
	if err := eq.Return(record, now); err != nil {
		return nil, err
	}
	return record, nil
}

func (s *Store) GetEquipmentRecord(id string) (*domain.EquipmentRecord, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.eqRecords[id]
	return r, ok
}

func (s *Store) ListEquipmentRecords() []*domain.EquipmentRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := make([]*domain.EquipmentRecord, 0, len(s.eqRecords))
	for _, r := range s.eqRecords {
		result = append(result, r)
	}
	return result
}

// --- Events ---

func (s *Store) PutEvent(e *domain.AbnormalEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.events[e.ID] = e
}

func (s *Store) GetEvent(id string) (*domain.AbnormalEvent, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.events[id]
	return e, ok
}

// MutateEvent performs an atomic read-modify-write on an event.
func (s *Store) MutateEvent(id string, fn func(*domain.AbnormalEvent) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.events[id]
	if !ok {
		return ErrEventNotFound
	}
	return fn(e)
}

func (s *Store) ListEvents() []*domain.AbnormalEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := make([]*domain.AbnormalEvent, 0, len(s.events))
	for _, e := range s.events {
		result = append(result, e)
	}
	return result
}

func sameDay(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}

// PutTaskForTest directly inserts a task into the store, bypassing the
// normal dispatch flow. Intended for test setup only.
func (s *Store) PutTaskForTest(t *domain.PatrolTask) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tasks[t.ID] = t
}
