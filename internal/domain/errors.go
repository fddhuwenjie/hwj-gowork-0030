package domain

import "errors"

var (
	ErrMovementNotFound        = errors.New("机芯不存在")
	ErrInvalidTransition       = errors.New("非法状态转换")
	ErrInspectionNotPassed     = errors.New("零件检查未通过，不能执行装配")
	ErrStepOrderViolated       = errors.New("工序顺序错误：不能跳过未完成步骤")
	ErrTimestampNotIncreasing  = errors.New("工序时间戳必须严格递增")
	ErrAlreadyDelivered        = errors.New("机芯已交付")
	ErrTimingTestNotAllowed    = errors.New("当前状态不允许添加复测读数")
	ErrReworkNotAllowed        = errors.New("当前状态不允许返工")
	ErrInvalidRiskLevel        = errors.New("无效的风险等级")
	ErrInvalidStep             = errors.New("无效的工序步骤")
	ErrInvalidStatus           = errors.New("无效的机芯状态")
	ErrBatchNotFound           = errors.New("保养批次不存在")
	ErrMovementAlreadyAssigned = errors.New("机芯已关联其他保养批次")
)
