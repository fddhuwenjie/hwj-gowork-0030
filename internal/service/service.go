package service

import (
	"fmt"
	"sort"
	"sync/atomic"
	"time"

	"clockmaintenance/internal/domain"
	"clockmaintenance/internal/store"
)

const (
	timingTolerance           = 5.0
	requiredConsecutivePasses = 3
)

var idSequence uint64

// Service 业务逻辑层。
type Service struct {
	store *store.MemoryStore
}

// NewService 创建服务。
func NewService(st *store.MemoryStore) *Service {
	return &Service{store: st}
}

// CreateMovement 接收机芯。
func (s *Service) CreateMovement(model string, promisedDate time.Time, riskLevel domain.RiskLevel) (*domain.Movement, error) {
	if !validRiskLevel(riskLevel) {
		return nil, domain.ErrInvalidRiskLevel
	}
	now := time.Now().UTC()
	movement := &domain.Movement{
		ID:           generateID("movement"),
		Model:        model,
		Status:       domain.StatusReceived,
		Round:        1,
		PromisedDate: promisedDate,
		RiskLevel:    riskLevel,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	s.store.SaveMovement(movement)
	return movement, nil
}

// CreateBatch 创建保养批次。
func (s *Service) CreateBatch() *domain.ServiceBatch {
	batch := &domain.ServiceBatch{
		ID:          generateID("batch"),
		MovementIDs: make([]string, 0),
		CreatedAt:   time.Now().UTC(),
	}
	s.store.SaveBatch(batch)
	return batch
}

// AssignMovementToBatch 将机芯关联到保养批次。
func (s *Service) AssignMovementToBatch(batchID, movementID string) (*domain.ServiceBatchDetail, error) {
	if _, _, err := s.store.AssignMovementToBatch(batchID, movementID); err != nil {
		return nil, err
	}
	return s.store.GetBatchDetail(batchID)
}

// GetBatch 查询保养批次及关联机芯。
func (s *Service) GetBatch(batchID string) (*domain.ServiceBatchDetail, error) {
	return s.store.GetBatchDetail(batchID)
}

// RecordInspection 记录拆检结论。
func (s *Service) RecordInspection(movementID string, result bool, notes string, timestamp time.Time) (*domain.Movement, error) {
	return s.store.UpdateMovement(movementID, func(state *store.MovementState) error {
		if state.Movement.Status != domain.StatusReceived {
			return domain.ErrInvalidTransition
		}
		if !timestamp.After(lastEventTime(state, state.Movement.Round)) {
			return domain.ErrTimestampNotIncreasing
		}
		state.Inspection = &domain.InspectionRecord{
			MovementID: movementID,
			Round:      state.Movement.Round,
			Result:     result,
			Notes:      notes,
			Timestamp:  timestamp,
		}
		if result {
			state.Movement.Status = domain.StatusInspectionPassed
		} else {
			state.Movement.Status = domain.StatusInspectionFailed
		}
		state.Movement.UpdatedAt = time.Now().UTC()
		return nil
	})
}

// RecordProcess 记录工序步骤。
func (s *Service) RecordProcess(movementID string, step domain.ProcessStep, timestamp time.Time, notes string) (*domain.Movement, error) {
	if !validStep(step) {
		return nil, domain.ErrInvalidStep
	}
	return s.store.UpdateMovement(movementID, func(state *store.MovementState) error {
		switch step {
		case domain.StepCleaning:
			if state.Movement.Status != domain.StatusInspectionPassed && state.Movement.Status != domain.StatusInspectionFailed {
				return domain.ErrStepOrderViolated
			}
		case domain.StepAssembly:
			if state.Movement.Status != domain.StatusCleaningDone {
				return domain.ErrStepOrderViolated
			}
			if state.Inspection == nil || state.Inspection.Round != state.Movement.Round || !state.Inspection.Result {
				return domain.ErrInspectionNotPassed
			}
		case domain.StepLubrication:
			if state.Movement.Status != domain.StatusAssemblyDone {
				return domain.ErrStepOrderViolated
			}
		case domain.StepAdjusting:
			if state.Movement.Status != domain.StatusLubricationDone {
				return domain.ErrStepOrderViolated
			}
		}
		if !timestamp.After(lastEventTime(state, state.Movement.Round)) {
			return domain.ErrTimestampNotIncreasing
		}
		state.ProcessRecords = append(state.ProcessRecords, domain.ProcessRecord{
			MovementID: movementID,
			Round:      state.Movement.Round,
			Step:       step,
			Timestamp:  timestamp,
			Notes:      notes,
		})
		switch step {
		case domain.StepCleaning:
			state.Movement.Status = domain.StatusCleaningDone
		case domain.StepAssembly:
			state.Movement.Status = domain.StatusAssemblyDone
		case domain.StepLubrication:
			state.Movement.Status = domain.StatusLubricationDone
		case domain.StepAdjusting:
			state.Movement.Status = domain.StatusWaitingTimingTest
		}
		state.Movement.UpdatedAt = time.Now().UTC()
		return nil
	})
}

// AddTimingReading 添加复测读数。
func (s *Service) AddTimingReading(movementID string, reading float64, timestamp time.Time) (*domain.Movement, error) {
	return s.store.UpdateMovement(movementID, func(state *store.MovementState) error {
		if state.Movement.Status != domain.StatusWaitingTimingTest {
			return domain.ErrTimingTestNotAllowed
		}
		if !timestamp.After(lastEventTime(state, state.Movement.Round)) {
			return domain.ErrTimestampNotIncreasing
		}
		state.TimingTestReadings = append(state.TimingTestReadings, domain.TimingTestReading{
			MovementID: movementID,
			Round:      state.Movement.Round,
			Reading:    reading,
			Timestamp:  timestamp,
		})
		consecutivePasses := 0
		for i := len(state.TimingTestReadings) - 1; i >= 0; i-- {
			current := state.TimingTestReadings[i]
			if current.Round != state.Movement.Round || abs(current.Reading) > timingTolerance {
				break
			}
			consecutivePasses++
		}
		if consecutivePasses >= requiredConsecutivePasses {
			state.Movement.Status = domain.StatusDelivered
		} else if abs(reading) > timingTolerance {
			state.Movement.Status = domain.StatusRework
		}
		state.Movement.UpdatedAt = time.Now().UTC()
		return nil
	})
}

// Rework 开启新一轮返工，保留历史记录。
func (s *Service) Rework(movementID string) (*domain.Movement, error) {
	return s.store.UpdateMovement(movementID, func(state *store.MovementState) error {
		if !canRework(state) {
			return domain.ErrReworkNotAllowed
		}
		state.Movement.Round++
		state.Movement.Status = domain.StatusReceived
		state.Movement.UpdatedAt = time.Now().UTC()
		return nil
	})
}

// canRework 判断当前状态是否允许发起返工。
//
// 允许返工的状态：
//   - 已处于返工状态（上一轮走时复测失败，新轮次尚未开始拆检）；
//   - 当前轮次拆检未通过：无论停留在拆检未通过状态，还是已经按流程完成清洗
//     （此时装配会被关键零件门禁拦截，机芯被卡在清洗完成状态），都可以发起返工进入下一轮。
//
// 拆检通过后进入的工序状态、等待复测、已交付等状态不允许返工，避免绕过正常流程。
// 拆检通过后完成清洗同样不允许返工——这是正常流程的中间状态，应由装配继续推进。
func canRework(state *store.MovementState) bool {
	switch state.Movement.Status {
	case domain.StatusRework, domain.StatusInspectionFailed:
		return true
	case domain.StatusCleaningDone:
		// 拆检未通过后按流程完成了清洗，装配被关键零件门禁拦截，机芯被卡在清洗完成状态，
		// 此时只能通过返工进入下一轮。仅当当前轮次拆检未通过时才放行，避免放宽
		// 拆检通过后正常清洗完成状态的返工限制。
		return state.Inspection != nil &&
			state.Inspection.Round == state.Movement.Round &&
			!state.Inspection.Result
	default:
		return false
	}
}

// ListMovements 查询全部机芯或按状态过滤。
func (s *Service) ListMovements(status *domain.MovementStatus) ([]*domain.Movement, error) {
	if status != nil && !validStatus(*status) {
		return nil, domain.ErrInvalidStatus
	}
	return s.store.ListMovements(status), nil
}

// ListMovementsByStatus 保留按状态查询入口。
func (s *Service) ListMovementsByStatus(status domain.MovementStatus) []*domain.Movement {
	movements, _ := s.ListMovements(&status)
	return movements
}

// DeliveryList 获取交付清单，并使用公开排序键和确定性兜底键排序。
func (s *Service) DeliveryList() []*domain.Movement {
	all := s.store.ListMovements(nil)
	filtered := make([]*domain.Movement, 0)
	for _, movement := range all {
		if movement.Status == domain.StatusWaitingTimingTest || movement.Status == domain.StatusDelivered {
			filtered = append(filtered, movement)
		}
	}
	sort.Slice(filtered, func(i, j int) bool {
		left, right := filtered[i], filtered[j]
		if !left.PromisedDate.Equal(right.PromisedDate) {
			return left.PromisedDate.Before(right.PromisedDate)
		}
		if riskLevelOrder(left.RiskLevel) != riskLevelOrder(right.RiskLevel) {
			return riskLevelOrder(left.RiskLevel) < riskLevelOrder(right.RiskLevel)
		}
		if !left.CreatedAt.Equal(right.CreatedAt) {
			return left.CreatedAt.Before(right.CreatedAt)
		}
		return left.ID < right.ID
	})
	return filtered
}

func lastEventTime(state *store.MovementState, round int) time.Time {
	var latest time.Time
	if state.Inspection != nil && state.Inspection.Round == round {
		latest = state.Inspection.Timestamp
	}
	for _, record := range state.ProcessRecords {
		if record.Round == round && record.Timestamp.After(latest) {
			latest = record.Timestamp
		}
	}
	for _, reading := range state.TimingTestReadings {
		if reading.Round == round && reading.Timestamp.After(latest) {
			latest = reading.Timestamp
		}
	}
	return latest
}

func validStep(step domain.ProcessStep) bool {
	return step == domain.StepCleaning || step == domain.StepAssembly || step == domain.StepLubrication || step == domain.StepAdjusting
}

func validRiskLevel(risk domain.RiskLevel) bool {
	return risk == domain.RiskLow || risk == domain.RiskMedium || risk == domain.RiskHigh
}

func validStatus(status domain.MovementStatus) bool {
	switch status {
	case domain.StatusReceived, domain.StatusInspectionPassed, domain.StatusInspectionFailed,
		domain.StatusCleaningDone, domain.StatusAssemblyDone, domain.StatusLubricationDone,
		domain.StatusAdjustingDone, domain.StatusWaitingTimingTest, domain.StatusDelivered,
		domain.StatusRework:
		return true
	default:
		return false
	}
}

func riskLevelOrder(risk domain.RiskLevel) int {
	switch risk {
	case domain.RiskLow:
		return 0
	case domain.RiskMedium:
		return 1
	case domain.RiskHigh:
		return 2
	default:
		return 3
	}
}

func generateID(prefix string) string {
	sequence := atomic.AddUint64(&idSequence, 1)
	return fmt.Sprintf("%s-%d-%d", prefix, time.Now().UnixNano(), sequence)
}

func abs(value float64) float64 {
	if value < 0 {
		return -value
	}
	return value
}
