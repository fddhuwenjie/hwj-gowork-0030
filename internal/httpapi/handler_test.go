package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"clockmaintenance/internal/domain"
	"clockmaintenance/internal/service"
	"clockmaintenance/internal/store"
)

func setupHandler() *Handler {
	st := store.NewMemoryStore()
	svc := service.NewService(st)
	return NewHandler(svc)
}

func TestCreateMovementEndpoint(t *testing.T) {
	h := setupHandler()
	payload := map[string]interface{}{
		"model":         "ETA 2824-2",
		"promised_date": "2025-12-31T00:00:00Z",
		"risk_level":    "medium",
	}
	body, _ := json.Marshal(payload)
	req := httptest.NewRequest(http.MethodPost, "/movements", bytes.NewReader(body))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	if w.Code != http.StatusCreated {
		t.Fatalf("期望状态码 201, got %d", w.Code)
	}
	var resp domain.Movement
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("响应解析失败: %v", err)
	}
	if resp.Status != domain.StatusReceived || resp.Round != 1 {
		t.Fatalf("机芯状态或轮次不正确: %+v", resp)
	}
}

func TestReworkEndpoint(t *testing.T) {
	h := setupHandler()
	// 先通过 API 创建机芯并使其进入返工状态
	createPayload := map[string]interface{}{
		"model":         "Test",
		"promised_date": "2025-12-31T00:00:00Z",
		"risk_level":    "low",
	}
	body, _ := json.Marshal(createPayload)
	req := httptest.NewRequest(http.MethodPost, "/movements", bytes.NewReader(body))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	var created domain.Movement
	json.Unmarshal(w.Body.Bytes(), &created)

	// 记录检查未通过
	inspectionPayload := map[string]interface{}{
		"result":    false,
		"notes":     "损坏",
		"timestamp": time.Now().UTC(),
	}
	body, _ = json.Marshal(inspectionPayload)
	req = httptest.NewRequest(http.MethodPost, "/movements/"+created.ID+"/inspection", bytes.NewReader(body))
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)

	// 调用返工
	req = httptest.NewRequest(http.MethodPost, "/movements/"+created.ID+"/rework", nil)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("返工失败，状态码: %d, body: %s", w.Code, w.Body.String())
	}
	var resp domain.Movement
	json.Unmarshal(w.Body.Bytes(), &resp)
	if resp.Round != 2 || resp.Status != domain.StatusReceived {
		t.Fatalf("返工后状态错误: %+v", resp)
	}
}

func TestListMovementsWithoutStatusAndRejectUnknownStatus(t *testing.T) {
	h := setupHandler()
	for _, model := range []string{"M1", "M2"} {
		payload := map[string]interface{}{
			"model": model, "promised_date": "2026-01-01T00:00:00Z", "risk_level": "low",
		}
		body, _ := json.Marshal(payload)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/movements", bytes.NewReader(body)))
		if w.Code != http.StatusCreated {
			t.Fatalf("创建机芯失败: %d %s", w.Code, w.Body.String())
		}
	}

	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/movements", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("无筛选查询应返回 200，得到 %d: %s", w.Code, w.Body.String())
	}
	var movements []domain.Movement
	if err := json.Unmarshal(w.Body.Bytes(), &movements); err != nil || len(movements) != 2 {
		t.Fatalf("无筛选查询结果错误: err=%v movements=%+v", err, movements)
	}

	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/movements?status=unknown", nil))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("未知 status 应返回 400，得到 %d: %s", w.Code, w.Body.String())
	}
}

func TestInvalidStepIsBadRequestAndStateConflictIsConflict(t *testing.T) {
	h := setupHandler()
	createBody := []byte(`{"model":"M","promised_date":"2026-01-01T00:00:00Z","risk_level":"low"}`)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/movements", bytes.NewReader(createBody)))
	var movement domain.Movement
	if err := json.Unmarshal(w.Body.Bytes(), &movement); err != nil {
		t.Fatal(err)
	}

	unknownStep := []byte(`{"step":"polishing","timestamp":"2026-01-01T10:00:00Z","notes":""}`)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/movements/"+movement.ID+"/process", bytes.NewReader(unknownStep)))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("未知 step 应返回 400，得到 %d: %s", w.Code, w.Body.String())
	}

	validButOutOfOrder := []byte(`{"step":"cleaning","timestamp":"2026-01-01T10:00:00Z","notes":""}`)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/movements/"+movement.ID+"/process", bytes.NewReader(validButOutOfOrder)))
	if w.Code != http.StatusConflict {
		t.Fatalf("合法步骤与当前状态冲突应返回 409，得到 %d: %s", w.Code, w.Body.String())
	}
}

func TestBatchHTTPFlow(t *testing.T) {
	h := setupHandler()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/batches", nil))
	if w.Code != http.StatusCreated {
		t.Fatalf("创建批次失败: %d %s", w.Code, w.Body.String())
	}
	var batch domain.ServiceBatch
	if err := json.Unmarshal(w.Body.Bytes(), &batch); err != nil {
		t.Fatal(err)
	}

	createBody := []byte(`{"model":"Batch M","promised_date":"2026-01-01T00:00:00Z","risk_level":"medium"}`)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/movements", bytes.NewReader(createBody)))
	var movement domain.Movement
	if err := json.Unmarshal(w.Body.Bytes(), &movement); err != nil {
		t.Fatal(err)
	}

	w = httptest.NewRecorder()
	path := "/batches/" + batch.ID + "/movements/" + movement.ID
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, nil))
	if w.Code != http.StatusOK {
		t.Fatalf("关联机芯失败: %d %s", w.Code, w.Body.String())
	}

	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/batches/"+batch.ID, nil))
	if w.Code != http.StatusOK {
		t.Fatalf("查询批次失败: %d %s", w.Code, w.Body.String())
	}
	var detail domain.ServiceBatchDetail
	if err := json.Unmarshal(w.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	if detail.Batch.ID != batch.ID || len(detail.Movements) != 1 || detail.Movements[0].ID != movement.ID {
		t.Fatalf("批次详情错误: %+v", detail)
	}
}
