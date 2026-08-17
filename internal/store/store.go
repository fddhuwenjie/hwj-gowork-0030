package store

import (
	"sync"

	"clockmaintenance/internal/domain"
)

// MovementState 是一次机芯状态转换使用的隔离副本。
type MovementState struct {
	Movement           domain.Movement
	Inspection         *domain.InspectionRecord
	ProcessRecords     []domain.ProcessRecord
	TimingTestReadings []domain.TimingTestReading
}

// MemoryStore 线程安全内存存储。
type MemoryStore struct {
	mu                 sync.RWMutex
	movements          map[string]*domain.Movement
	batches            map[string]*domain.ServiceBatch
	inspections        map[string]*domain.InspectionRecord
	processRecords     map[string][]domain.ProcessRecord
	timingTestReadings map[string][]domain.TimingTestReading
}

// NewMemoryStore 创建空的内存存储。
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		movements:          make(map[string]*domain.Movement),
		batches:            make(map[string]*domain.ServiceBatch),
		inspections:        make(map[string]*domain.InspectionRecord),
		processRecords:     make(map[string][]domain.ProcessRecord),
		timingTestReadings: make(map[string][]domain.TimingTestReading),
	}
}

// SaveMovement 保存机芯副本。
func (s *MemoryStore) SaveMovement(m *domain.Movement) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.movements[m.ID] = cloneMovement(m)
}

// GetMovement 获取机芯副本。
func (s *MemoryStore) GetMovement(id string) (*domain.Movement, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	m, ok := s.movements[id]
	return cloneMovement(m), ok
}

// ListMovements 列出机芯副本，状态过滤可选。
func (s *MemoryStore) ListMovements(status *domain.MovementStatus) []*domain.Movement {
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := make([]*domain.Movement, 0, len(s.movements))
	for _, m := range s.movements {
		if status == nil || m.Status == *status {
			result = append(result, cloneMovement(m))
		}
	}
	return result
}

// UpdateMovement 在单锁内校验并提交一次完整状态转换。回调失败时不写入任何变化。
func (s *MemoryStore) UpdateMovement(id string, update func(*MovementState) error) (*domain.Movement, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	m, ok := s.movements[id]
	if !ok {
		return nil, domain.ErrMovementNotFound
	}
	state := &MovementState{
		Movement:           *cloneMovement(m),
		Inspection:         cloneInspection(s.inspections[id]),
		ProcessRecords:     cloneProcessRecords(s.processRecords[id]),
		TimingTestReadings: cloneTimingReadings(s.timingTestReadings[id]),
	}
	if err := update(state); err != nil {
		return nil, err
	}

	s.movements[id] = cloneMovement(&state.Movement)
	if state.Inspection == nil {
		delete(s.inspections, id)
	} else {
		s.inspections[id] = cloneInspection(state.Inspection)
	}
	s.processRecords[id] = cloneProcessRecords(state.ProcessRecords)
	s.timingTestReadings[id] = cloneTimingReadings(state.TimingTestReadings)
	return cloneMovement(&state.Movement), nil
}

// SaveBatch 保存批次副本。
func (s *MemoryStore) SaveBatch(b *domain.ServiceBatch) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.batches[b.ID] = cloneBatch(b)
}

// GetBatch 获取批次副本。
func (s *MemoryStore) GetBatch(id string) (*domain.ServiceBatch, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	b, ok := s.batches[id]
	return cloneBatch(b), ok
}

// AssignMovementToBatch 原子关联批次和机芯。
//
// 幂等：机芯已关联到同一批次时，重复请求成功但不产生重复成员。
// 首次关联：机芯尚未关联任何批次时写入归属关系并加入批次成员。
// 跨批次冲突：机芯已关联其他批次时返回 ErrMovementAlreadyAssigned。
func (s *MemoryStore) AssignMovementToBatch(batchID, movementID string) (*domain.ServiceBatch, *domain.Movement, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	batch, ok := s.batches[batchID]
	if !ok {
		return nil, nil, domain.ErrBatchNotFound
	}
	movement, ok := s.movements[movementID]
	if !ok {
		return nil, nil, domain.ErrMovementNotFound
	}
	// 跨批次冲突：机芯已归属其他批次，拒绝关联。
	if movement.BatchID != "" && movement.BatchID != batchID {
		return nil, nil, domain.ErrMovementAlreadyAssigned
	}
	// 首次关联：机芯尚未归属任何批次，写入归属关系。
	if movement.BatchID == "" {
		movement = cloneMovement(movement)
		movement.BatchID = batchID
		s.movements[movementID] = movement
	}
	// 幂等去重：机芯已在当前批次成员列表中时不再追加，避免重复请求产生重复成员。
	batch = cloneBatch(batch)
	if !containsString(batch.MovementIDs, movementID) {
		batch.MovementIDs = append(batch.MovementIDs, movementID)
		s.batches[batchID] = batch
	}
	return cloneBatch(batch), cloneMovement(movement), nil
}

// GetBatchDetail 获取批次及关联机芯的同一时刻快照。
func (s *MemoryStore) GetBatchDetail(id string) (*domain.ServiceBatchDetail, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	batch, ok := s.batches[id]
	if !ok {
		return nil, domain.ErrBatchNotFound
	}
	detail := &domain.ServiceBatchDetail{
		Batch:     cloneBatch(batch),
		Movements: make([]*domain.Movement, 0, len(batch.MovementIDs)),
	}
	for _, movementID := range batch.MovementIDs {
		if movement, exists := s.movements[movementID]; exists {
			detail.Movements = append(detail.Movements, cloneMovement(movement))
		}
	}
	return detail, nil
}

// GetInspection 获取拆检记录副本。
func (s *MemoryStore) GetInspection(movementID string) (*domain.InspectionRecord, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rec, ok := s.inspections[movementID]
	return cloneInspection(rec), ok
}

// GetProcessRecords 获取工序记录副本。
func (s *MemoryStore) GetProcessRecords(movementID string) []domain.ProcessRecord {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return cloneProcessRecords(s.processRecords[movementID])
}

// GetTimingReadings 获取复测读数副本。
func (s *MemoryStore) GetTimingReadings(movementID string) []domain.TimingTestReading {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return cloneTimingReadings(s.timingTestReadings[movementID])
}

// GetTimingReadingsForRound 获取指定轮次的复测读数副本。
func (s *MemoryStore) GetTimingReadingsForRound(movementID string, round int) []domain.TimingTestReading {
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := make([]domain.TimingTestReading, 0)
	for _, reading := range s.timingTestReadings[movementID] {
		if reading.Round == round {
			result = append(result, reading)
		}
	}
	return result
}

func cloneMovement(m *domain.Movement) *domain.Movement {
	if m == nil {
		return nil
	}
	copy := *m
	return &copy
}

func cloneBatch(b *domain.ServiceBatch) *domain.ServiceBatch {
	if b == nil {
		return nil
	}
	copy := *b
	copy.MovementIDs = append([]string(nil), b.MovementIDs...)
	if copy.MovementIDs == nil {
		copy.MovementIDs = make([]string, 0)
	}
	return &copy
}

func cloneInspection(rec *domain.InspectionRecord) *domain.InspectionRecord {
	if rec == nil {
		return nil
	}
	copy := *rec
	return &copy
}

func cloneProcessRecords(records []domain.ProcessRecord) []domain.ProcessRecord {
	return append([]domain.ProcessRecord(nil), records...)
}

func cloneTimingReadings(readings []domain.TimingTestReading) []domain.TimingTestReading {
	return append([]domain.TimingTestReading(nil), readings...)
}

// containsString 判断字符串切片中是否包含目标值。
func containsString(items []string, target string) bool {
	for _, item := range items {
		if item == target {
			return true
		}
	}
	return false
}
