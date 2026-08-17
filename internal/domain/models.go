package domain

import (
	"time"
)

// MovementStatus 机芯状态枚举
type MovementStatus string

const (
	StatusReceived          MovementStatus = "received"
	StatusInspectionPassed  MovementStatus = "inspection_passed"
	StatusInspectionFailed  MovementStatus = "inspection_failed"
	StatusCleaningDone      MovementStatus = "cleaning_done"
	StatusAssemblyDone      MovementStatus = "assembly_done"
	StatusLubricationDone   MovementStatus = "lubrication_done"
	StatusAdjustingDone     MovementStatus = "adjusting_done"
	StatusWaitingTimingTest MovementStatus = "waiting_timing_test"
	StatusDelivered         MovementStatus = "delivered"
	StatusRework            MovementStatus = "rework"
)

// RiskLevel 风险等级
type RiskLevel string

const (
	RiskLow    RiskLevel = "low"
	RiskMedium RiskLevel = "medium"
	RiskHigh   RiskLevel = "high"
)

// ProcessStep 工序步骤
type ProcessStep string

const (
	StepCleaning    ProcessStep = "cleaning"
	StepAssembly    ProcessStep = "assembly"
	StepLubrication ProcessStep = "lubrication"
	StepAdjusting   ProcessStep = "adjusting"
)

// Movement 机芯实体
type Movement struct {
	ID           string         `json:"id"`
	Model        string         `json:"model"`
	Status       MovementStatus `json:"status"`
	Round        int            `json:"round"`
	BatchID      string         `json:"batch_id,omitempty"`
	PromisedDate time.Time      `json:"promised_date"`
	RiskLevel    RiskLevel      `json:"risk_level"`
	CreatedAt    time.Time      `json:"created_at"`
	UpdatedAt    time.Time      `json:"updated_at"`
}

// ServiceBatch 保养批次实体
type ServiceBatch struct {
	ID          string    `json:"id"`
	MovementIDs []string  `json:"movement_ids"`
	CreatedAt   time.Time `json:"created_at"`
}

// ServiceBatchDetail 保养批次及其关联机芯
type ServiceBatchDetail struct {
	Batch     *ServiceBatch `json:"batch"`
	Movements []*Movement   `json:"movements"`
}

// InspectionRecord 零件检查记录
type InspectionRecord struct {
	MovementID string    `json:"movement_id"`
	Round      int       `json:"round"`
	Result     bool      `json:"result"`
	Notes      string    `json:"notes"`
	Timestamp  time.Time `json:"timestamp"`
}

// ProcessRecord 工序记录
type ProcessRecord struct {
	MovementID string      `json:"movement_id"`
	Round      int         `json:"round"`
	Step       ProcessStep `json:"step"`
	Timestamp  time.Time   `json:"timestamp"`
	Notes      string      `json:"notes"`
}

// TimingTestReading 走时复测读数
type TimingTestReading struct {
	MovementID string    `json:"movement_id"`
	Round      int       `json:"round"`
	Reading    float64   `json:"reading"` // 秒/天
	Timestamp  time.Time `json:"timestamp"`
}
