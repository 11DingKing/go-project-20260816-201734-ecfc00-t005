package transport

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/hualong/forest-patrol/internal/domain"
	"github.com/hualong/forest-patrol/internal/service"
	"github.com/hualong/forest-patrol/internal/store"
)

// Handler wires HTTP requests to service-layer methods.
type Handler struct {
	dispatch   *service.DispatchService
	trajectory *service.TrajectoryService
	equipment  *service.EquipmentService
	assessment *service.AssessmentService
	event      *service.EventService
	store      *store.Store
}

// NewHandler creates an HTTP Handler.
func NewHandler(
	d *service.DispatchService,
	tr *service.TrajectoryService,
	eq *service.EquipmentService,
	as *service.AssessmentService,
	ev *service.EventService,
	s *store.Store,
) *Handler {
	return &Handler{dispatch: d, trajectory: tr, equipment: eq, assessment: as, event: ev, store: s}
}

// Routes returns the configured HTTP handler with all API endpoints.
func (h *Handler) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/health", h.health)
	mux.HandleFunc("POST /api/v1/tasks", h.createTask)
	mux.HandleFunc("GET /api/v1/tasks/{id}", h.getTask)
	mux.HandleFunc("POST /api/v1/tasks/{id}/start", h.startTask)
	mux.HandleFunc("POST /api/v1/tasks/{id}/complete", h.completeTask)
	mux.HandleFunc("POST /api/v1/tasks/{id}/cancel", h.cancelTask)
	mux.HandleFunc("POST /api/v1/tasks/{id}/review", h.reviewTask)
	mux.HandleFunc("POST /api/v1/tasks/{id}/deviation", h.resolveDeviation)
	mux.HandleFunc("POST /api/v1/trajectory", h.reportTrajectory)
	mux.HandleFunc("POST /api/v1/trajectory/batch", h.batchTrajectory)
	mux.HandleFunc("POST /api/v1/events", h.createEvent)
	mux.HandleFunc("POST /api/v1/events/{id}/reassign", h.reassignEvent)
	mux.HandleFunc("POST /api/v1/events/{id}/resolve", h.resolveEvent)
	mux.HandleFunc("POST /api/v1/equipment/issue", h.issueEquipment)
	mux.HandleFunc("POST /api/v1/equipment/return", h.returnEquipment)
	mux.HandleFunc("GET /api/v1/assessment", h.getAssessment)
	mux.HandleFunc("GET /api/v1/fire-risk", h.fireRisk)
	return mux
}

// --- DTOs ---

type flightApprovalDTO struct {
	SubmittedAt   string `json:"submitted_at"`
	AirspaceClear bool   `json:"airspace_clear"`
	WeatherClear  bool   `json:"weather_clear"`
}

type createTaskRequest struct {
	AreaID         string             `json:"area_id"`
	GridID         string             `json:"grid_id"`
	Type           string             `json:"type"`
	Priority       string             `json:"priority"`
	VehicleID      string             `json:"vehicle_id"`
	DroneID        string             `json:"drone_id"`
	RangerID       string             `json:"ranger_id"`
	PilotID        string             `json:"pilot_id"`
	Deadline       string             `json:"deadline"`
	FlightApproval *flightApprovalDTO `json:"flight_approval"`
}

type taskResponse struct {
	ID             string              `json:"id"`
	AreaID         string              `json:"area_id"`
	GridID         string              `json:"grid_id"`
	Type           string              `json:"type"`
	Priority       string              `json:"priority"`
	VehicleID      string              `json:"vehicle_id"`
	DroneID        string              `json:"drone_id"`
	RangerID       string              `json:"ranger_id"`
	PilotID        string              `json:"pilot_id"`
	Status         string              `json:"status"`
	CreatedAt      string              `json:"created_at"`
	DispatchedAt   string              `json:"dispatched_at"`
	Deadline       string              `json:"deadline"`
	HasDeviation   bool                `json:"has_deviation"`
	DeviationDistM float64             `json:"deviation_dist_m"`
	Conflict       bool                `json:"conflict"`
	Displacement   *store.Displacement `json:"displacement,omitempty"`
}

type trajectoryRequest struct {
	TaskID     string            `json:"task_id"`
	TerminalID string            `json:"terminal_id"`
	Points     []trajectoryPoint `json:"points"`
}

type trajectoryPoint struct {
	Seq       int     `json:"seq"`
	Lat       float64 `json:"lat"`
	Lng       float64 `json:"lng"`
	Timestamp string  `json:"timestamp"`
}

type equipmentIssueRequest struct {
	EquipmentID string `json:"equipment_id"`
	TaskID      string `json:"task_id"`
	RangerID    string `json:"ranger_id"`
}

type equipmentReturnRequest struct {
	RecordID string `json:"record_id"`
}

type createEventRequest struct {
	TaskID      string `json:"task_id"`
	AreaID      string `json:"area_id"`
	GridID      string `json:"grid_id"`
	ReportedBy  string `json:"reported_by"`
	Type        string `json:"type"`
	Description string `json:"description"`
	Severity    string `json:"severity"`
}

type reassignEventRequest struct {
	ToRanger string `json:"to_ranger"`
}

type resolveEventRequest struct {
	Resolution string `json:"resolution"`
}

type reviewRequest struct {
	Approve bool `json:"approve"`
}

type deviationRequest struct {
	Explanation string `json:"explanation"`
}

// --- Handlers ---

func (h *Handler) health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "time": time.Now().UTC()})
}

func (h *Handler) createTask(w http.ResponseWriter, r *http.Request) {
	var req createTaskRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	tt, ok := domain.ParseTaskType(req.Type)
	if !ok {
		writeError(w, http.StatusBadRequest, errors.New("unknown task type"))
		return
	}
	priority, _ := domain.ParsePriority(req.Priority)

	var deadline time.Time
	if req.Deadline != "" {
		t, err := time.Parse(time.RFC3339, req.Deadline)
		if err != nil {
			writeError(w, http.StatusBadRequest, errors.New("invalid deadline format, use RFC3339"))
			return
		}
		deadline = t
	}

	var fa *domain.FlightApproval
	if req.FlightApproval != nil {
		submitted, err := time.Parse(time.RFC3339, req.FlightApproval.SubmittedAt)
		if err != nil {
			writeError(w, http.StatusBadRequest, errors.New("invalid submitted_at format, use RFC3339"))
			return
		}
		fa = &domain.FlightApproval{
			SubmittedAt:   submitted,
			AirspaceClear: req.FlightApproval.AirspaceClear,
			WeatherClear:  req.FlightApproval.WeatherClear,
		}
	}

	result, err := h.dispatch.Dispatch(r.Context(), service.DispatchRequest{
		AreaID:         req.AreaID,
		GridID:         req.GridID,
		Type:           tt,
		Priority:       priority,
		VehicleID:      req.VehicleID,
		DroneID:        req.DroneID,
		RangerID:       req.RangerID,
		PilotID:        req.PilotID,
		Deadline:       deadline,
		FlightApproval: fa,
	})
	if err != nil {
		if errors.Is(err, store.ErrResourceConflict) {
			writeJSON(w, http.StatusConflict, taskResponse{
				ID:       result.TaskID,
				Conflict: true,
			})
			return
		}
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusCreated, taskResponse{
		ID:           result.TaskID,
		AreaID:       req.AreaID,
		GridID:       req.GridID,
		Type:         req.Type,
		Priority:     priority.String(),
		VehicleID:    req.VehicleID,
		DroneID:      req.DroneID,
		RangerID:     req.RangerID,
		PilotID:      req.PilotID,
		Status:       string(result.Status),
		DispatchedAt: time.Now().UTC().Format(time.RFC3339),
		Conflict:     result.Conflict,
		Displacement: result.Displacement,
	})
}

func (h *Handler) getTask(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	task, err := h.dispatch.GetTask(id)
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, taskResponse{
		ID:             task.ID,
		AreaID:         task.AreaID,
		GridID:         task.GridID,
		Type:           string(task.Type),
		Priority:       task.Priority.String(),
		VehicleID:      task.VehicleID,
		DroneID:        task.DroneID,
		RangerID:       task.RangerID,
		PilotID:        task.PilotID,
		Status:         string(task.Status),
		CreatedAt:      task.CreatedAt.UTC().Format(time.RFC3339),
		DispatchedAt:   task.DispatchedAt.UTC().Format(time.RFC3339),
		Deadline:       task.Deadline.UTC().Format(time.RFC3339),
		HasDeviation:   task.HasDeviation,
		DeviationDistM: task.DeviationDistM,
	})
}

func (h *Handler) startTask(w http.ResponseWriter, r *http.Request) {
	if err := h.dispatch.Start(r.Context(), r.PathValue("id")); err != nil {
		writeError(w, statusForError(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "in_progress"})
}

func (h *Handler) completeTask(w http.ResponseWriter, r *http.Request) {
	if err := h.dispatch.Complete(r.Context(), r.PathValue("id")); err != nil {
		writeError(w, statusForError(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "completed"})
}

func (h *Handler) cancelTask(w http.ResponseWriter, r *http.Request) {
	if err := h.dispatch.Cancel(r.Context(), r.PathValue("id")); err != nil {
		writeError(w, statusForError(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "cancelled"})
}

func (h *Handler) reviewTask(w http.ResponseWriter, r *http.Request) {
	var req reviewRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := h.dispatch.Review(r.Context(), r.PathValue("id"), req.Approve); err != nil {
		writeError(w, statusForError(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"approved": req.Approve})
}

func (h *Handler) resolveDeviation(w http.ResponseWriter, r *http.Request) {
	var req deviationRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := h.trajectory.ResolveDeviation(r.Context(), r.PathValue("id"), req.Explanation); err != nil {
		writeError(w, statusForError(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deviation_resolved"})
}

func (h *Handler) reportTrajectory(w http.ResponseWriter, r *http.Request) {
	var req trajectoryRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	result, err := h.trajectory.Report(r.Context(), service.TrajectoryReport{
		TaskID:     req.TaskID,
		TerminalID: req.TerminalID,
		Points:     convertPoints(req.Points),
	})
	if err != nil {
		writeError(w, statusForError(err), err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *Handler) batchTrajectory(w http.ResponseWriter, r *http.Request) {
	var req trajectoryRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	result, err := h.trajectory.BatchRecover(r.Context(), service.TrajectoryReport{
		TaskID:     req.TaskID,
		TerminalID: req.TerminalID,
		Points:     convertPoints(req.Points),
	})
	if err != nil {
		writeError(w, statusForError(err), err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *Handler) createEvent(w http.ResponseWriter, r *http.Request) {
	var req createEventRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	severity, err := domain.ParseEventSeverity(req.Severity)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	ev, err := h.event.Create(r.Context(), service.CreateEventRequest{
		TaskID:      req.TaskID,
		AreaID:      req.AreaID,
		GridID:      req.GridID,
		ReportedBy:  req.ReportedBy,
		Type:        req.Type,
		Description: req.Description,
		Severity:    severity,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusCreated, ev)
}

func (h *Handler) reassignEvent(w http.ResponseWriter, r *http.Request) {
	var req reassignEventRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	ev, err := h.event.Reassign(r.Context(), r.PathValue("id"), req.ToRanger)
	if err != nil {
		writeError(w, statusForError(err), err)
		return
	}
	writeJSON(w, http.StatusOK, ev)
}

func (h *Handler) resolveEvent(w http.ResponseWriter, r *http.Request) {
	var req resolveEventRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	ev, err := h.event.Resolve(r.Context(), r.PathValue("id"), req.Resolution)
	if err != nil {
		writeError(w, statusForError(err), err)
		return
	}
	writeJSON(w, http.StatusOK, ev)
}

func (h *Handler) issueEquipment(w http.ResponseWriter, r *http.Request) {
	var req equipmentIssueRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	rec, err := h.equipment.Issue(r.Context(), service.IssueRequest{
		EquipmentID: req.EquipmentID,
		TaskID:      req.TaskID,
		RangerID:    req.RangerID,
	})
	if err != nil {
		writeError(w, statusForError(err), err)
		return
	}
	writeJSON(w, http.StatusCreated, rec)
}

func (h *Handler) returnEquipment(w http.ResponseWriter, r *http.Request) {
	var req equipmentReturnRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	rec, err := h.equipment.Return(r.Context(), service.ReturnRequest{RecordID: req.RecordID})
	if err != nil {
		writeError(w, statusForError(err), err)
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (h *Handler) getAssessment(w http.ResponseWriter, r *http.Request) {
	now := time.Now()
	yearStr := r.URL.Query().Get("year")
	monthStr := r.URL.Query().Get("month")
	year := now.Year()
	month := int(now.Month())
	if yearStr != "" {
		if v, err := strconv.Atoi(yearStr); err == nil {
			year = v
		}
	}
	if monthStr != "" {
		if v, err := strconv.Atoi(monthStr); err == nil {
			month = v
		}
	}
	assessments, err := h.assessment.MonthlyAssessment(r.Context(), year, month)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"year":        year,
		"month":       month,
		"assessments": assessments,
	})
}

func (h *Handler) fireRisk(w http.ResponseWriter, r *http.Request) {
	areas := h.store.ListAreas()
	type areaReport struct {
		AreaID      string `json:"area_id"`
		Name        string `json:"name"`
		PatrolCount int    `json:"patrol_count"`
		Required    int    `json:"required"`
		Compliant   bool   `json:"compliant"`
	}
	reports := make([]areaReport, 0, len(areas))
	for _, a := range areas {
		count := h.store.CountPatrolsOnDay(a.ID, time.Now(), domain.TaskTypeGround)
		reports = append(reports, areaReport{
			AreaID:      a.ID,
			Name:        a.Name,
			PatrolCount: count,
			Required:    domain.MinDailyPatrols,
			Compliant:   count >= domain.MinDailyPatrols,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"high_fire_risk": true, "areas": reports})
}

// --- Helpers ---

func convertPoints(pts []trajectoryPoint) []service.PointInput {
	out := make([]service.PointInput, 0, len(pts))
	for _, p := range pts {
		ts, _ := time.Parse(time.RFC3339, p.Timestamp)
		if p.Timestamp == "" {
			ts = time.Now()
		}
		out = append(out, service.PointInput{
			Seq: p.Seq, Lat: p.Lat, Lng: p.Lng, Timestamp: ts,
		})
	}
	return out
}

func decodeJSON(r *http.Request, v any) error {
	if r.Body == nil {
		return errors.New("empty request body")
	}
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(data); err != nil {
		slog.Error("write json", "error", err)
	}
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}

func statusForError(err error) int {
	switch {
	case errors.Is(err, store.ErrTaskNotFound), errors.Is(err, store.ErrEventNotFound),
		errors.Is(err, store.ErrRecordNotFound), errors.Is(err, store.ErrEquipmentNotFound):
		return http.StatusNotFound
	case errors.Is(err, domain.ErrInvalidTransition), errors.Is(err, domain.ErrEmptyExplanation):
		return http.StatusConflict
	case errors.Is(err, domain.ErrFlightApprovalMissing), errors.Is(err, domain.ErrFlightLeadTime):
		return http.StatusBadRequest
	default:
		return http.StatusBadRequest
	}
}
