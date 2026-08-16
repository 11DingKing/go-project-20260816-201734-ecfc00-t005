package transport

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/hualong/forest-patrol/internal/domain"
	"github.com/hualong/forest-patrol/internal/service"
	"github.com/hualong/forest-patrol/internal/store"
)

func newTestHandler() (*Handler, *store.Store) {
	s := store.New()
	s.Seed()
	cfg := service.DefaultConfig()
	d := service.NewDispatchService(s, cfg)
	tr := service.NewTrajectoryService(s, cfg)
	eq := service.NewEquipmentService(s)
	as := service.NewAssessmentService(s, cfg)
	ev := service.NewEventService(s)
	return NewHandler(d, tr, eq, as, ev, s), s
}

func doRequest(t *testing.T, h http.Handler, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode body: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

func TestHTTP_DispatchStartComplete(t *testing.T) {
	h, _ := newTestHandler()
	router := h.Routes()

	rr := doRequest(t, router, "POST", "/api/v1/tasks", map[string]any{
		"area_id":   "area-north",
		"grid_id":   "grid-n1",
		"type":      "ground",
		"priority":  "normal",
		"ranger_id": "ranger-1",
	})
	if rr.Code != http.StatusCreated {
		t.Fatalf("create task: expected 201, got %d: %s", rr.Code, rr.Body.String())
	}
	var resp map[string]any
	json.Unmarshal(rr.Body.Bytes(), &resp)
	taskID := resp["id"].(string)

	rr2 := doRequest(t, router, "POST", "/api/v1/tasks/"+taskID+"/start", nil)
	if rr2.Code != http.StatusOK {
		t.Fatalf("start: expected 200, got %d: %s", rr2.Code, rr2.Body.String())
	}

	rr3 := doRequest(t, router, "POST", "/api/v1/tasks/"+taskID+"/complete", nil)
	if rr3.Code != http.StatusOK {
		t.Fatalf("complete: expected 200, got %d: %s", rr3.Code, rr3.Body.String())
	}
}

func TestHTTP_TrajectoryReportAndDeviation(t *testing.T) {
	h, _ := newTestHandler()
	router := h.Routes()

	rr := doRequest(t, router, "POST", "/api/v1/tasks", map[string]any{
		"area_id":   "area-north",
		"grid_id":   "grid-n1",
		"type":      "ground",
		"priority":  "normal",
		"ranger_id": "ranger-1",
	})
	var resp map[string]any
	json.Unmarshal(rr.Body.Bytes(), &resp)
	taskID := resp["id"].(string)

	doRequest(t, router, "POST", "/api/v1/tasks/"+taskID+"/start", nil)

	// In-grid point.
	rr2 := doRequest(t, router, "POST", "/api/v1/trajectory", map[string]any{
		"task_id":     taskID,
		"terminal_id": "term-1",
		"points": []map[string]any{
			{"seq": 1, "lat": 30.500, "lng": 102.100, "timestamp": time.Now().Format(time.RFC3339)},
		},
	})
	if rr2.Code != http.StatusOK {
		t.Fatalf("trajectory report: expected 200, got %d: %s", rr2.Code, rr2.Body.String())
	}
	var trajResp map[string]any
	json.Unmarshal(rr2.Body.Bytes(), &trajResp)
	if trajResp["deviated"] == true {
		t.Fatal("in-grid point should not be deviated")
	}

	// Out-of-grid point — triggers deviation.
	rr3 := doRequest(t, router, "POST", "/api/v1/trajectory", map[string]any{
		"task_id":     taskID,
		"terminal_id": "term-1",
		"points": []map[string]any{
			{"seq": 2, "lat": 30.60, "lng": 102.10, "timestamp": time.Now().Format(time.RFC3339)},
		},
	})
	var trajResp2 map[string]any
	json.Unmarshal(rr3.Body.Bytes(), &trajResp2)
	if trajResp2["deviated"] != true {
		t.Fatalf("expected deviation, got: %s", rr3.Body.String())
	}

	// Resolve deviation.
	rr4 := doRequest(t, router, "POST", "/api/v1/tasks/"+taskID+"/deviation", map[string]any{
		"explanation": "tracked wildlife beyond grid boundary",
	})
	if rr4.Code != http.StatusOK {
		t.Fatalf("resolve deviation: expected 200, got %d: %s", rr4.Code, rr4.Body.String())
	}
}

func TestHTTP_EquipmentIssueReturn(t *testing.T) {
	h, _ := newTestHandler()
	router := h.Routes()

	rr := doRequest(t, router, "POST", "/api/v1/equipment/issue", map[string]any{
		"equipment_id": "eq-1",
		"task_id":      "task-1",
		"ranger_id":    "ranger-1",
	})
	if rr.Code != http.StatusCreated {
		t.Fatalf("issue: expected 201, got %d: %s", rr.Code, rr.Body.String())
	}
	var resp map[string]any
	json.Unmarshal(rr.Body.Bytes(), &resp)
	recID := resp["id"].(string)

	rr2 := doRequest(t, router, "POST", "/api/v1/equipment/return", map[string]any{
		"record_id": recID,
	})
	if rr2.Code != http.StatusOK {
		t.Fatalf("return: expected 200, got %d: %s", rr2.Code, rr2.Body.String())
	}
}

func TestHTTP_EventReassignResolve(t *testing.T) {
	h, _ := newTestHandler()
	router := h.Routes()

	rr := doRequest(t, router, "POST", "/api/v1/events", map[string]any{
		"task_id":     "task-1",
		"area_id":     "area-north",
		"grid_id":     "grid-n1",
		"reported_by": "ranger-1",
		"type":        "illegal_logging",
		"description": "疑似盗伐",
		"severity":    "high",
	})
	if rr.Code != http.StatusCreated {
		t.Fatalf("create event: expected 201, got %d: %s", rr.Code, rr.Body.String())
	}
	var resp map[string]any
	json.Unmarshal(rr.Body.Bytes(), &resp)
	evID := resp["id"].(string)

	rr2 := doRequest(t, router, "POST", "/api/v1/events/"+evID+"/reassign", map[string]any{
		"to_ranger": "ranger-2",
	})
	if rr2.Code != http.StatusOK {
		t.Fatalf("reassign: expected 200, got %d: %s", rr2.Code, rr2.Body.String())
	}

	rr3 := doRequest(t, router, "POST", "/api/v1/events/"+evID+"/resolve", map[string]any{
		"resolution": "已核实处理",
	})
	if rr3.Code != http.StatusOK {
		t.Fatalf("resolve: expected 200, got %d: %s", rr3.Code, rr3.Body.String())
	}
}

func TestHTTP_DroneConflictReturns409(t *testing.T) {
	h, _ := newTestHandler()
	router := h.Routes()

	// First drone task with urgent priority.
	body1 := map[string]any{
		"area_id":  "area-north",
		"grid_id":  "grid-n1",
		"type":     "drone",
		"priority": "urgent",
		"drone_id": "drone-1",
		"pilot_id": "pilot-1",
		"flight_approval": map[string]any{
			"submitted_at":   time.Now().Add(-3 * time.Hour).Format(time.RFC3339),
			"airspace_clear": true,
			"weather_clear":  true,
		},
	}
	rr1 := doRequest(t, router, "POST", "/api/v1/tasks", body1)
	if rr1.Code != http.StatusCreated {
		t.Fatalf("first drone dispatch: expected 201, got %d: %s", rr1.Code, rr1.Body.String())
	}

	// Second drone task same day with normal priority — should conflict.
	body2 := map[string]any{
		"area_id":  "area-south",
		"grid_id":  "grid-s1",
		"type":     "drone",
		"priority": "normal",
		"drone_id": "drone-1",
		"pilot_id": "pilot-2",
		"flight_approval": map[string]any{
			"submitted_at":   time.Now().Add(-3 * time.Hour).Format(time.RFC3339),
			"airspace_clear": true,
			"weather_clear":  true,
		},
	}
	rr2 := doRequest(t, router, "POST", "/api/v1/tasks", body2)
	if rr2.Code != http.StatusConflict {
		t.Fatalf("drone conflict: expected 409, got %d: %s", rr2.Code, rr2.Body.String())
	}
}

func TestHTTP_Assessment(t *testing.T) {
	h, s := newTestHandler()
	router := h.Routes()

	// Create and complete a task for scoring.
	res, _ := h.dispatch.Dispatch(context.Background(), service.DispatchRequest{
		AreaID:   "area-north",
		GridID:   "grid-n1",
		Type:     domain.TaskTypeGround,
		Priority: domain.PriorityNormal,
		RangerID: "ranger-1",
	})
	h.dispatch.Start(context.Background(), res.TaskID)
	h.dispatch.Complete(context.Background(), res.TaskID)

	now := time.Now()
	rr := doRequest(t, router, "GET",
		"/api/v1/assessment?year="+itoa(now.Year())+"&month="+itoa(int(now.Month())), nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("assessment: expected 200, got %d: %s", rr.Code, rr.Body.String())
	}
	_ = s
}

func itoa(i int) string {
	return string(rune('0'+i/10)) + string(rune('0'+i%10))
}
