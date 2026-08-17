# 钟表机芯保养工序服务

本服务用于管理钟表机芯从接收、拆检、清洗、装配、润滑、调校到走时复测和交付的完整过程，并支持保养批次管理。项目仅使用 Go 标准库，数据保存在进程内存中。

## 功能

- 创建机芯并按状态查询
- 创建保养批次、关联机芯并查询批次详情
- 记录拆检结论和有顺序约束的保养工序
- 拆检未通过后允许完成清洗，但装配前必须通过关键零件门禁
- 同一轮次内的拆检、工序和复测时间必须严格递增
- 连续三次走时读数处于正负 5 秒每天的范围内时自动交付
- 不合格读数进入返工，新轮次保留历史复测数据
- 交付清单按承诺日期、风险等级、创建时间和机芯 ID 稳定排序

## 本地运行

```bash
go test ./...
go test -race ./...
go vet ./...
go build ./...
go run ./cmd/server
```

服务默认监听 `http://127.0.0.1:8080`。

## 完整调用示例

以下命令创建机芯和批次，完成关联，再依次提交拆检、四道工序和三次复测。示例中的日期均为 RFC3339 格式。

```bash
BASE_URL=http://127.0.0.1:8080

MOVEMENT_ID=$(curl -fsS -X POST "$BASE_URL/movements" \
  -H 'Content-Type: application/json' \
  -d '{"model":"ETA 2824-2","promised_date":"2026-12-31T00:00:00Z","risk_level":"medium"}' \
  | python3 -c 'import json,sys; print(json.load(sys.stdin)["id"])')

BATCH_ID=$(curl -fsS -X POST "$BASE_URL/batches" \
  | python3 -c 'import json,sys; print(json.load(sys.stdin)["id"])')

curl -fsS -X POST "$BASE_URL/batches/$BATCH_ID/movements/$MOVEMENT_ID"

curl -fsS -X POST "$BASE_URL/movements/$MOVEMENT_ID/inspection" \
  -H 'Content-Type: application/json' \
  -d '{"result":true,"notes":"关键零件状态正常","timestamp":"2026-01-02T08:00:00Z"}'

curl -fsS -X POST "$BASE_URL/movements/$MOVEMENT_ID/process" \
  -H 'Content-Type: application/json' \
  -d '{"step":"cleaning","timestamp":"2026-01-02T09:00:00Z","notes":"清洗完成"}'
curl -fsS -X POST "$BASE_URL/movements/$MOVEMENT_ID/process" \
  -H 'Content-Type: application/json' \
  -d '{"step":"assembly","timestamp":"2026-01-02T10:00:00Z","notes":"装配完成"}'
curl -fsS -X POST "$BASE_URL/movements/$MOVEMENT_ID/process" \
  -H 'Content-Type: application/json' \
  -d '{"step":"lubrication","timestamp":"2026-01-02T11:00:00Z","notes":"润滑完成"}'
curl -fsS -X POST "$BASE_URL/movements/$MOVEMENT_ID/process" \
  -H 'Content-Type: application/json' \
  -d '{"step":"adjusting","timestamp":"2026-01-02T12:00:00Z","notes":"调校完成"}'

curl -fsS -X POST "$BASE_URL/movements/$MOVEMENT_ID/timing-test" \
  -H 'Content-Type: application/json' \
  -d '{"reading":2.5,"timestamp":"2026-01-02T13:00:00Z"}'
curl -fsS -X POST "$BASE_URL/movements/$MOVEMENT_ID/timing-test" \
  -H 'Content-Type: application/json' \
  -d '{"reading":1.5,"timestamp":"2026-01-02T14:00:00Z"}'
curl -fsS -X POST "$BASE_URL/movements/$MOVEMENT_ID/timing-test" \
  -H 'Content-Type: application/json' \
  -d '{"reading":0.5,"timestamp":"2026-01-02T15:00:00Z"}'

curl -fsS "$BASE_URL/batches/$BATCH_ID"
curl -fsS "$BASE_URL/movements?status=delivered"
curl -fsS "$BASE_URL/delivery-list"
```

更多接口约定见 `docs/API.md`，分场景示例见 `docs/examples.md`。

## 容器构建

构建脚本必须同时传入镜像名和目标平台：

```bash
./build_docker.sh clockmaintenance:local linux/amd64
./build_benzhi_docker.sh clockmaintenance-benzhi:local linux/amd64
```

需要构建 ARM64 镜像时，将平台参数改为 `linux/arm64`。

## 项目结构

```text
.
├── cmd/server/             服务入口
├── docs/                   中文接口文档和调用示例
├── internal/domain/        领域实体与错误
├── internal/httpapi/       HTTP 路由和参数校验
├── internal/service/       业务规则和派生查询
├── internal/store/         线程安全内存事务与快照
├── Dockerfile
├── benzhi.Dockerfile
└── README.md
```

## 业务约束

机芯接收后先记录拆检结论。拆检通过或未通过都可以继续清洗，但装配要求当前轮次的拆检结论为通过。清洗、装配、润滑和调校不能跳步，任何失败的状态转换都不会写入部分记录。

每次返工都会增加轮次并把状态重置为 `received`。时间递增约束按轮次隔离，上一轮的工序和复测记录会保留，但不会限制新一轮的起始时间。
