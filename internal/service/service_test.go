package service

import (
	"errors"
	"sync"
	"testing"
	"time"

	"clockmaintenance/internal/domain"
	"clockmaintenance/internal/store"
)

func setupService() *Service {
	st := store.NewMemoryStore()
	return NewService(st)
}

func TestContinuousBusinessFlow(t *testing.T) {
	svc := setupService()
	promised := time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC)
	mov, err := svc.CreateMovement("ETA 2824-2", promised, domain.RiskMedium)
	if err != nil {
		t.Fatalf("创建机芯失败: %v", err)
	}
	if mov.Status != domain.StatusReceived {
		t.Fatalf("初始状态应为 received, got %s", mov.Status)
	}

	// 拆检通过
	ts := time.Now().UTC()
	_, err = svc.RecordInspection(mov.ID, true, "通过", ts)
	if err != nil {
		t.Fatalf("记录检查失败: %v", err)
	}
	mov, _ = svc.store.GetMovement(mov.ID)
	if mov.Status != domain.StatusInspectionPassed {
		t.Fatalf("检查通过后状态应为 inspection_passed, got %s", mov.Status)
	}

	// 清洗
	ts = ts.Add(time.Hour)
	_, err = svc.RecordProcess(mov.ID, domain.StepCleaning, ts, "清洗完成")
	if err != nil {
		t.Fatalf("清洗步骤失败: %v", err)
	}
	mov, _ = svc.store.GetMovement(mov.ID)
	if mov.Status != domain.StatusCleaningDone {
		t.Fatalf("清洗后状态应为 cleaning_done, got %s", mov.Status)
	}

	// 装配
	ts = ts.Add(time.Hour)
	_, err = svc.RecordProcess(mov.ID, domain.StepAssembly, ts, "装配完成")
	if err != nil {
		t.Fatalf("装配步骤失败: %v", err)
	}
	mov, _ = svc.store.GetMovement(mov.ID)
	if mov.Status != domain.StatusAssemblyDone {
		t.Fatalf("装配后状态应为 assembly_done, got %s", mov.Status)
	}

	// 润滑
	ts = ts.Add(time.Hour)
	_, err = svc.RecordProcess(mov.ID, domain.StepLubrication, ts, "润滑完成")
	if err != nil {
		t.Fatalf("润滑步骤失败: %v", err)
	}
	mov, _ = svc.store.GetMovement(mov.ID)
	if mov.Status != domain.StatusLubricationDone {
		t.Fatalf("润滑后状态应为 lubrication_done, got %s", mov.Status)
	}

	// 调校
	ts = ts.Add(time.Hour)
	_, err = svc.RecordProcess(mov.ID, domain.StepAdjusting, ts, "调校完成")
	if err != nil {
		t.Fatalf("调校步骤失败: %v", err)
	}
	mov, _ = svc.store.GetMovement(mov.ID)
	if mov.Status != domain.StatusWaitingTimingTest {
		t.Fatalf("调校后状态应为 waiting_timing_test, got %s", mov.Status)
	}

	// 添加三次合格读数
	for i := 0; i < 3; i++ {
		ts = ts.Add(time.Minute)
		_, err = svc.AddTimingReading(mov.ID, 1.0, ts)
		if err != nil {
			t.Fatalf("添加读数失败: %v", err)
		}
	}
	mov, _ = svc.store.GetMovement(mov.ID)
	if mov.Status != domain.StatusDelivered {
		t.Fatalf("三次合格读数后状态应为 delivered, got %s", mov.Status)
	}
}

func TestInspectionFailureBlocksAssembly(t *testing.T) {
	svc := setupService()
	promised := time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC)
	mov, _ := svc.CreateMovement("Test", promised, domain.RiskLow)

	// 拆检未通过
	ts := time.Now().UTC()
	_, err := svc.RecordInspection(mov.ID, false, "关键零件损坏", ts)
	if err != nil {
		t.Fatalf("记录检查失败: %v", err)
	}
	mov, _ = svc.store.GetMovement(mov.ID)
	if mov.Status != domain.StatusInspectionFailed {
		t.Fatalf("检查未通过状态应为 inspection_failed, got %s", mov.Status)
	}

	// 尝试装配（跳过清洗）应失败
	ts = ts.Add(time.Hour)
	_, err = svc.RecordProcess(mov.ID, domain.StepAssembly, ts, "尝试装配")
	if err != domain.ErrStepOrderViolated {
		t.Fatalf("期望步骤顺序错误，得到: %v", err)
	}

	// 先清洗（状态允许）
	ts = ts.Add(time.Hour)
	_, err = svc.RecordProcess(mov.ID, domain.StepCleaning, ts, "清洗")
	if err != nil {
		t.Fatalf("清洗步骤不应失败: %v", err)
	}
	mov, _ = svc.store.GetMovement(mov.ID)
	if mov.Status != domain.StatusCleaningDone {
		t.Fatalf("清洗后状态应为 cleaning_done, got %s", mov.Status)
	}

	// 现在尝试装配，但检查未通过，应失败
	ts = ts.Add(time.Hour)
	_, err = svc.RecordProcess(mov.ID, domain.StepAssembly, ts, "尝试装配")
	if err != domain.ErrInspectionNotPassed {
		t.Fatalf("期望零件检查未通过错误，得到: %v", err)
	}
	// 状态不应改变
	mov, _ = svc.store.GetMovement(mov.ID)
	if mov.Status != domain.StatusCleaningDone {
		t.Fatalf("装配失败后状态应保持不变 cleaning_done, got %s", mov.Status)
	}
	if _, err := svc.Rework(mov.ID); err != nil {
		t.Fatalf("清洗后确认关键零件未通过时应可进入下一轮返工: %v", err)
	}
}

func TestReworkAfterCleaningDoneRequiresInspectionFailure(t *testing.T) {
	svc := setupService()
	promised := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	// 机芯A：拆检未通过后按流程完成清洗，应可发起返工进入下一轮。
	movA, _ := svc.CreateMovement("A", promised, domain.RiskMedium)
	ts := time.Date(2026, 2, 1, 8, 0, 0, 0, time.UTC)
	if _, err := svc.RecordInspection(movA.ID, false, "摆轮轴榫损伤", ts); err != nil {
		t.Fatal(err)
	}
	ts = ts.Add(time.Hour)
	if _, err := svc.RecordProcess(movA.ID, domain.StepCleaning, ts, "清洗完成"); err != nil {
		t.Fatal(err)
	}
	movA, _ = svc.store.GetMovement(movA.ID)
	if movA.Status != domain.StatusCleaningDone {
		t.Fatalf("拆检未通过并清洗后状态应为 cleaning_done, got %s", movA.Status)
	}

	movA, err := svc.Rework(movA.ID)
	if err != nil {
		t.Fatalf("拆检未通过并完成清洗后应可发起返工: %v", err)
	}
	if movA.Round != 2 || movA.Status != domain.StatusReceived {
		t.Fatalf("返工后应进入第2轮且状态为 received, got round=%d status=%s", movA.Round, movA.Status)
	}
	// 旧轮次工序记录应保留。
	if records := svc.store.GetProcessRecords(movA.ID); len(records) != 1 || records[0].Round != 1 {
		t.Fatalf("返工后旧轮次工序记录应保留, got %+v", records)
	}
	// 新一轮使用独立时间序列，可重新记录拆检并继续流程。
	ts = ts.Add(time.Hour)
	if _, err := svc.RecordInspection(movA.ID, true, "更换零件后通过", ts); err != nil {
		t.Fatalf("新一轮记录拆检失败: %v", err)
	}

	// 机芯B：拆检通过后完成清洗，属于正常流程的中间状态，不应允许返工。
	movB, _ := svc.CreateMovement("B", promised, domain.RiskMedium)
	ts = time.Date(2026, 2, 1, 8, 0, 0, 0, time.UTC)
	if _, err := svc.RecordInspection(movB.ID, true, "通过", ts); err != nil {
		t.Fatal(err)
	}
	ts = ts.Add(time.Hour)
	if _, err := svc.RecordProcess(movB.ID, domain.StepCleaning, ts, "清洗完成"); err != nil {
		t.Fatal(err)
	}
	movB, _ = svc.store.GetMovement(movB.ID)
	if movB.Status != domain.StatusCleaningDone {
		t.Fatalf("拆检通过并清洗后状态应为 cleaning_done, got %s", movB.Status)
	}
	if _, err := svc.Rework(movB.ID); !errors.Is(err, domain.ErrReworkNotAllowed) {
		t.Fatalf("拆检通过后清洗完成不应允许返工, got err=%v", err)
	}
	movB, _ = svc.store.GetMovement(movB.ID)
	if movB.Status != domain.StatusCleaningDone || movB.Round != 1 {
		t.Fatalf("被拒绝的返工不应改变状态或轮次, got status=%s round=%d", movB.Status, movB.Round)
	}
}

func TestProcessTimestampMustIncrease(t *testing.T) {
	svc := setupService()
	promised := time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC)
	mov, _ := svc.CreateMovement("Test", promised, domain.RiskLow)
	ts := time.Now().UTC()
	svc.RecordInspection(mov.ID, true, "通过", ts)

	ts1 := ts.Add(time.Hour)
	svc.RecordProcess(mov.ID, domain.StepCleaning, ts1, "清洗")

	// 尝试更早的时间戳
	_, err := svc.RecordProcess(mov.ID, domain.StepAssembly, ts1.Add(-time.Minute), "装配")
	if err != domain.ErrTimestampNotIncreasing {
		t.Fatalf("期望时间戳递增错误，得到: %v", err)
	}
}

func TestReworkIsolationAndDeliveryListSorted(t *testing.T) {
	svc := setupService()
	// 创建两个机芯用于交付清单排序
	promised1 := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	promised2 := time.Date(2025, 2, 1, 0, 0, 0, 0, time.UTC)
	m1, _ := svc.CreateMovement("M1", promised1, domain.RiskHigh)
	m2, _ := svc.CreateMovement("M2", promised2, domain.RiskLow)

	// 让 m1 进入等待复测，m2 进入已交付
	ts := time.Now().UTC()
	svc.RecordInspection(m1.ID, true, "通过", ts)
	ts = ts.Add(time.Hour)
	svc.RecordProcess(m1.ID, domain.StepCleaning, ts, "清洗")
	ts = ts.Add(time.Hour)
	svc.RecordProcess(m1.ID, domain.StepAssembly, ts, "装配")
	ts = ts.Add(time.Hour)
	svc.RecordProcess(m1.ID, domain.StepLubrication, ts, "润滑")
	ts = ts.Add(time.Hour)
	svc.RecordProcess(m1.ID, domain.StepAdjusting, ts, "调校")

	ts = time.Now().UTC()
	svc.RecordInspection(m2.ID, true, "通过", ts)
	ts = ts.Add(time.Hour)
	svc.RecordProcess(m2.ID, domain.StepCleaning, ts, "清洗")
	ts = ts.Add(time.Hour)
	svc.RecordProcess(m2.ID, domain.StepAssembly, ts, "装配")
	ts = ts.Add(time.Hour)
	svc.RecordProcess(m2.ID, domain.StepLubrication, ts, "润滑")
	ts = ts.Add(time.Hour)
	svc.RecordProcess(m2.ID, domain.StepAdjusting, ts, "调校")
	// m2 添加三次合格读数交付
	for i := 0; i < 3; i++ {
		ts = ts.Add(time.Minute)
		svc.AddTimingReading(m2.ID, 0.5, ts)
	}

	// 验证交付清单排序：m1 (promised 2025-01-01, high) 应在 m2 (2025-02-01, low) 之前
	list := svc.DeliveryList()
	if len(list) != 2 {
		t.Fatalf("期望2个机芯在交付清单，得到 %d", len(list))
	}
	if list[0].ID != m1.ID || list[1].ID != m2.ID {
		t.Fatalf("排序错误，期望 [%s, %s], 得到 [%s, %s]", m1.ID, m2.ID, list[0].ID, list[1].ID)
	}

	// 返工测试：将 m2 返工并检查旧读数保留
	// 先添加一个不合容差读数使 m1 进入返工
	ts = time.Now().UTC().Add(10 * time.Hour)
	_, err := svc.AddTimingReading(m1.ID, 10.0, ts) // 超过容差
	if err != nil {
		t.Fatalf("添加失败读数出错: %v", err)
	}
	m1, _ = svc.store.GetMovement(m1.ID)
	if m1.Status != domain.StatusRework {
		t.Fatalf("m1 应进入 rework 状态, got %s", m1.Status)
	}
	// 返工
	_, err = svc.Rework(m1.ID)
	if err != nil {
		t.Fatalf("返工失败: %v", err)
	}
	m1, _ = svc.store.GetMovement(m1.ID)
	if m1.Round != 2 || m1.Status != domain.StatusReceived {
		t.Fatalf("返工后轮次应为2且状态为 received, got round=%d status=%s", m1.Round, m1.Status)
	}
	// 旧读数应保留（round=1 的读数仍存在）
	readings := svc.store.GetTimingReadings(m1.ID)
	if len(readings) != 1 || readings[0].Round != 1 {
		t.Fatalf("旧读数应保留, got %+v", readings)
	}
}

func TestStoreCopiesAndFailedTransitionIsAtomic(t *testing.T) {
	svc := setupService()
	movement, err := svc.CreateMovement("Copy", time.Now().UTC(), domain.RiskLow)
	if err != nil {
		t.Fatal(err)
	}
	movement.Status = domain.StatusDelivered
	stored, _ := svc.store.GetMovement(movement.ID)
	if stored.Status != domain.StatusReceived {
		t.Fatalf("创建响应不应泄漏内部指针，得到 %s", stored.Status)
	}
	stored.Model = "mutated"
	again, _ := svc.store.GetMovement(movement.ID)
	if again.Model != "Copy" {
		t.Fatalf("查询响应不应泄漏内部指针，得到 %q", again.Model)
	}

	inspectionAt := time.Now().UTC().Add(time.Minute)
	if _, err := svc.RecordInspection(movement.ID, true, "通过", inspectionAt); err != nil {
		t.Fatal(err)
	}
	inspection, _ := svc.store.GetInspection(movement.ID)
	inspection.Result = false
	inspectionAgain, _ := svc.store.GetInspection(movement.ID)
	if !inspectionAgain.Result {
		t.Fatal("拆检查询不应泄漏内部指针")
	}
	if _, err := svc.RecordProcess(movement.ID, domain.StepAssembly, inspectionAt.Add(time.Minute), "跳过清洗"); !errors.Is(err, domain.ErrStepOrderViolated) {
		t.Fatalf("期望步骤顺序错误，得到 %v", err)
	}
	after, _ := svc.store.GetMovement(movement.ID)
	if after.Status != domain.StatusInspectionPassed || len(svc.store.GetProcessRecords(movement.ID)) != 0 {
		t.Fatalf("失败转换不应留下部分写入: movement=%+v records=%+v", after, svc.store.GetProcessRecords(movement.ID))
	}
}

func TestConcurrentProcessTransitionHasSingleWinner(t *testing.T) {
	svc := setupService()
	movement, _ := svc.CreateMovement("Concurrent", time.Now().UTC(), domain.RiskLow)
	inspectionAt := time.Now().UTC().Add(time.Minute)
	if _, err := svc.RecordInspection(movement.ID, true, "通过", inspectionAt); err != nil {
		t.Fatal(err)
	}

	start := make(chan struct{})
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := svc.RecordProcess(movement.ID, domain.StepCleaning, inspectionAt.Add(time.Minute), "并发清洗")
			errs <- err
		}()
	}
	close(start)
	wg.Wait()
	close(errs)

	successes := 0
	conflicts := 0
	for err := range errs {
		switch {
		case err == nil:
			successes++
		case errors.Is(err, domain.ErrStepOrderViolated):
			conflicts++
		default:
			t.Fatalf("意外错误: %v", err)
		}
	}
	if successes != 1 || conflicts != 1 {
		t.Fatalf("并发状态转换应恰好一个成功，success=%d conflict=%d", successes, conflicts)
	}
	if records := svc.store.GetProcessRecords(movement.ID); len(records) != 1 {
		t.Fatalf("只能写入一条清洗记录，得到 %+v", records)
	}
}

func TestTimestampsIncreaseAcrossInspectionProcessAndTiming(t *testing.T) {
	svc := setupService()
	movement, _ := svc.CreateMovement("Time", time.Now().UTC(), domain.RiskLow)
	base := time.Date(2026, 1, 1, 8, 0, 0, 0, time.UTC)
	if _, err := svc.RecordInspection(movement.ID, true, "通过", base); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RecordProcess(movement.ID, domain.StepCleaning, base, "同一时刻"); !errors.Is(err, domain.ErrTimestampNotIncreasing) {
		t.Fatalf("首个工序必须晚于拆检，得到 %v", err)
	}
	steps := []domain.ProcessStep{domain.StepCleaning, domain.StepAssembly, domain.StepLubrication, domain.StepAdjusting}
	for i, step := range steps {
		if _, err := svc.RecordProcess(movement.ID, step, base.Add(time.Duration(i+1)*time.Minute), string(step)); err != nil {
			t.Fatalf("记录 %s 失败: %v", step, err)
		}
	}
	lastProcessAt := base.Add(4 * time.Minute)
	if _, err := svc.AddTimingReading(movement.ID, 1, lastProcessAt); !errors.Is(err, domain.ErrTimestampNotIncreasing) {
		t.Fatalf("首次复测必须晚于调校，得到 %v", err)
	}
	if len(svc.store.GetTimingReadings(movement.ID)) != 0 {
		t.Fatal("被拒绝的复测不应写入读数")
	}
	if _, err := svc.AddTimingReading(movement.ID, 1, lastProcessAt.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AddTimingReading(movement.ID, 1, lastProcessAt.Add(30*time.Second)); !errors.Is(err, domain.ErrTimestampNotIncreasing) {
		t.Fatalf("连续复测也必须严格递增，得到 %v", err)
	}
}

func TestBatchLifecycleAndAssignmentConflict(t *testing.T) {
	svc := setupService()
	first := svc.CreateBatch()
	second := svc.CreateBatch()
	movement, _ := svc.CreateMovement("Batch", time.Now().UTC(), domain.RiskMedium)

	detail, err := svc.AssignMovementToBatch(first.ID, movement.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(detail.Batch.MovementIDs) != 1 || len(detail.Movements) != 1 || detail.Movements[0].BatchID != first.ID {
		t.Fatalf("批次关联结果错误: %+v", detail)
	}
	detail.Batch.MovementIDs[0] = "mutated"
	detail.Movements[0].BatchID = "mutated"
	storedDetail, err := svc.GetBatch(first.ID)
	if err != nil || storedDetail.Batch.MovementIDs[0] != movement.ID || storedDetail.Movements[0].BatchID != first.ID {
		t.Fatalf("批次详情不应泄漏内部指针: err=%v detail=%+v", err, storedDetail)
	}
	if _, err := svc.AssignMovementToBatch(first.ID, movement.ID); err != nil {
		t.Fatalf("重复关联同一批次应幂等: %v", err)
	}
	if _, err := svc.AssignMovementToBatch(second.ID, movement.ID); !errors.Is(err, domain.ErrMovementAlreadyAssigned) {
		t.Fatalf("跨批次重复关联应冲突，得到 %v", err)
	}
	stored, _ := svc.store.GetMovement(movement.ID)
	if stored.BatchID != first.ID {
		t.Fatalf("失败关联不应改变原批次，得到 %q", stored.BatchID)
	}
}

func TestDeliveryListUsesDeterministicFallback(t *testing.T) {
	st := store.NewMemoryStore()
	svc := NewService(st)
	date := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	created := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, id := range []string{"movement-c", "movement-a", "movement-b"} {
		st.SaveMovement(&domain.Movement{
			ID: id, Model: id, Status: domain.StatusWaitingTimingTest, Round: 1,
			PromisedDate: date, RiskLevel: domain.RiskMedium, CreatedAt: created, UpdatedAt: created,
		})
	}
	list := svc.DeliveryList()
	for i, want := range []string{"movement-a", "movement-b", "movement-c"} {
		if list[i].ID != want {
			t.Fatalf("确定性兜底排序错误: got=%v", []string{list[0].ID, list[1].ID, list[2].ID})
		}
	}
}
