package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"clockmaintenance/internal/domain"
	"clockmaintenance/internal/service"
)

// Handler HTTP 处理器。
type Handler struct {
	svc *service.Service
}

// NewHandler 创建处理器。
func NewHandler(svc *service.Service) *Handler {
	return &Handler{svc: svc}
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/movements":
		h.createMovement(w, r)
	case r.Method == http.MethodGet && r.URL.Path == "/movements":
		h.listMovements(w, r)
	case r.Method == http.MethodPost && r.URL.Path == "/batches":
		h.createBatch(w)
	case r.Method == http.MethodPost && isBatchAssignmentPath(r.URL.Path):
		h.assignMovementToBatch(w, r)
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/batches/"):
		h.getBatch(w, r)
	case r.Method == http.MethodPost && movementActionPath(r.URL.Path, "/inspection"):
		h.recordInspection(w, r)
	case r.Method == http.MethodPost && movementActionPath(r.URL.Path, "/process"):
		h.recordProcess(w, r)
	case r.Method == http.MethodPost && movementActionPath(r.URL.Path, "/timing-test"):
		h.addTimingReading(w, r)
	case r.Method == http.MethodPost && movementActionPath(r.URL.Path, "/rework"):
		h.rework(w, r)
	case r.Method == http.MethodGet && r.URL.Path == "/delivery-list":
		h.deliveryList(w)
	default:
		writeError(w, http.StatusNotFound, "接口不存在")
	}
}

func (h *Handler) createMovement(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Model        string    `json:"model"`
		PromisedDate time.Time `json:"promised_date"`
		RiskLevel    string    `json:"risk_level"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求体解析失败")
		return
	}
	movement, err := h.svc.CreateMovement(req.Model, req.PromisedDate, domain.RiskLevel(req.RiskLevel))
	if err != nil {
		handleServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, movement)
}

func (h *Handler) createBatch(w http.ResponseWriter) {
	writeJSON(w, http.StatusCreated, h.svc.CreateBatch())
}

func (h *Handler) getBatch(w http.ResponseWriter, r *http.Request) {
	batchID := strings.TrimPrefix(r.URL.Path, "/batches/")
	if batchID == "" || strings.Contains(batchID, "/") {
		writeError(w, http.StatusNotFound, "接口不存在")
		return
	}
	detail, err := h.svc.GetBatch(batchID)
	if err != nil {
		handleServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (h *Handler) assignMovementToBatch(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	detail, err := h.svc.AssignMovementToBatch(parts[1], parts[3])
	if err != nil {
		handleServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (h *Handler) recordInspection(w http.ResponseWriter, r *http.Request) {
	movementID := extractMovementID(r.URL.Path, "/inspection")
	var req struct {
		Result    bool      `json:"result"`
		Notes     string    `json:"notes"`
		Timestamp time.Time `json:"timestamp"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求体解析失败")
		return
	}
	movement, err := h.svc.RecordInspection(movementID, req.Result, req.Notes, req.Timestamp)
	if err != nil {
		handleServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, movement)
}

func (h *Handler) recordProcess(w http.ResponseWriter, r *http.Request) {
	movementID := extractMovementID(r.URL.Path, "/process")
	var req struct {
		Step      string    `json:"step"`
		Timestamp time.Time `json:"timestamp"`
		Notes     string    `json:"notes"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求体解析失败")
		return
	}
	movement, err := h.svc.RecordProcess(movementID, domain.ProcessStep(req.Step), req.Timestamp, req.Notes)
	if err != nil {
		handleServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, movement)
}

func (h *Handler) addTimingReading(w http.ResponseWriter, r *http.Request) {
	movementID := extractMovementID(r.URL.Path, "/timing-test")
	var req struct {
		Reading   float64   `json:"reading"`
		Timestamp time.Time `json:"timestamp"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求体解析失败")
		return
	}
	movement, err := h.svc.AddTimingReading(movementID, req.Reading, req.Timestamp)
	if err != nil {
		handleServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, movement)
}

func (h *Handler) rework(w http.ResponseWriter, r *http.Request) {
	movement, err := h.svc.Rework(extractMovementID(r.URL.Path, "/rework"))
	if err != nil {
		handleServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, movement)
}

func (h *Handler) listMovements(w http.ResponseWriter, r *http.Request) {
	var status *domain.MovementStatus
	if value := r.URL.Query().Get("status"); value != "" {
		parsed := domain.MovementStatus(value)
		status = &parsed
	}
	movements, err := h.svc.ListMovements(status)
	if err != nil {
		handleServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, movements)
}

func (h *Handler) deliveryList(w http.ResponseWriter) {
	writeJSON(w, http.StatusOK, h.svc.DeliveryList())
}

func movementActionPath(path, suffix string) bool {
	return strings.HasPrefix(path, "/movements/") && strings.HasSuffix(path, suffix) && extractMovementID(path, suffix) != ""
}

func extractMovementID(path, suffix string) string {
	return strings.TrimSuffix(strings.TrimPrefix(path, "/movements/"), suffix)
}

func isBatchAssignmentPath(path string) bool {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	return len(parts) == 4 && parts[0] == "batches" && parts[1] != "" && parts[2] == "movements" && parts[3] != ""
}

func decodeJSON(r *http.Request, target interface{}) error {
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	return decoder.Decode(target)
}

func writeJSON(w http.ResponseWriter, status int, data interface{}) {
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func handleServiceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, domain.ErrMovementNotFound), errors.Is(err, domain.ErrBatchNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, domain.ErrInvalidRiskLevel), errors.Is(err, domain.ErrInvalidStep), errors.Is(err, domain.ErrInvalidStatus):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, domain.ErrInvalidTransition), errors.Is(err, domain.ErrStepOrderViolated),
		errors.Is(err, domain.ErrTimestampNotIncreasing), errors.Is(err, domain.ErrInspectionNotPassed),
		errors.Is(err, domain.ErrAlreadyDelivered), errors.Is(err, domain.ErrTimingTestNotAllowed),
		errors.Is(err, domain.ErrReworkNotAllowed), errors.Is(err, domain.ErrMovementAlreadyAssigned):
		writeError(w, http.StatusConflict, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, err.Error())
	}
}
