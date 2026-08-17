# 本质评测环境说明

## 项目

- 项目编号：`hwj-gowork-0030`
- 项目名称：钟表机芯保养工序服务
- 项目说明：管理机芯拆检、保养工序、走时复测、返工轮次和交付清单的 Go 服务

## 固定环境

- Go toolchain：`go1.26.5`
- go.mod language version：`go 1.21`
- GOTOOLCHAIN：`local`
- 支持平台：`linux/amd64`、`linux/arm64`
- Docker 基础镜像：`golang:1.26.5-bookworm`
- Docker manifest：`golang@sha256:53eeac89074db483fdf0ab3be1df32bf6e47562263d2d0d6baa7f26acb4957dd`

## 构建

```bash
./build_benzhi_docker.sh hwj-gowork-0030:benzhi-amd64 linux/amd64
./build_benzhi_docker.sh hwj-gowork-0030:benzhi-arm64 linux/arm64
```

## 运行

```bash
docker run --rm -it --network none hwj-gowork-0030:benzhi-amd64 bash
```

## 容器内验证

```bash
go version
go env GOTOOLCHAIN GOPROXY GOMODCACHE GOCACHE
go test ./...
go vet ./...
go build ./...
```

---

# 项目 README 同步内容

# 钟表机芯保养工序服务

本服务提供钟表机芯保养过程中的状态管理与工序记录功能，支持接收机芯、零件检查、工序记录、走时复测、交付清单查询等操作。

## 功能特性

- 管理机芯、保养批次、零件检查、工序记录和走时复测读数
- 严格的状态链约束：接收 → 拆检 → 清洗 → 装配 → 润滑 → 调校 → 等待复测 → 交付
- 关键零件检查未通过时禁止进入装配步骤
- 工序记录时间必须严格递增，且不能跳过未完成步骤
- 复测连续多次读数均在容差内方可交付，失败自动进入返工流程
- 返工创建新轮次，保留旧轮次读数
- 交付清单按承诺日期和风险等级稳定排序
- 标准库 HTTP JSON API，线程安全内存存储，无外部依赖

## 快速开始

### 构建与运行

```bash
go build ./...
go run ./cmd/server
```

服务默认监听 `:8080`。

### 运行测试

```bash
go test ./...
go test -race ./...
go vet ./...
```

## API 接口

所有接口均使用 JSON 格式。

### 接收机芯

`POST /movements`

请求体：
```json
{
  "model": "ETA 2824-2",
  "promised_date": "2025-12-31",
  "risk_level": "medium"
}
```

响应：
```json
{
  "id": "uuid",
  "model": "ETA 2824-2",
  "status": "received",
  "round": 1,
  "promised_date": "2025-12-31",
  "risk_level": "medium"
}
```

### 记录拆检结论

`POST /movements/{id}/inspection`

请求体：
```json
{
  "result": true,
  "notes": "所有零件正常"
}
```

### 记录工序

`POST /movements/{id}/process`

请求体：
```json
{
  "step": "cleaning",
  "timestamp": "2025-01-01T10:00:00Z",
  "notes": "清洗完成"
}
```

支持的步骤：`cleaning`（清洗）、`assembly`（装配）、`lubrication`（润滑）、`adjusting`（调校）。

### 添加复测读数

`POST /movements/{id}/timing-test`

请求体：
```json
{
  "reading": 2.5,
  "timestamp": "2025-01-02T10:00:00Z"
}
```

读数单位为秒/天，容差为 ±5 秒/天。连续 3 次在容差内则机芯交付。

### 查询等待复测或可交付机芯

`GET /movements?status=waiting_timing_test`
`GET /movements?status=delivered`

支持的状态：`waiting_timing_test`、`delivered`。

### 获取交付清单

`GET /delivery-list`

返回已交付和等待复测的机芯（即状态为 `waiting_timing_test` 或 `delivered`），按承诺日期升序，日期相同按风险等级（low < medium < high）排序。

### 返工

`POST /movements/{id}/rework`

将机芯置为返工状态，创建新轮次（轮次+1），状态重置为 `received`，旧轮次读数保留。

## 项目结构

```
.
├── cmd/
│   └── server/
│       └── main.go          # 服务入口
├── internal/
│   ├── domain/              # 领域实体与错误定义
│   ├── store/              # 线程安全内存存储
│   ├── service/            # 业务逻辑层
│   └── httpapi/            # HTTP API 层
├── go.mod
└── README.md
```

## 设计说明

- **状态链**：机芯从接收开始，必须依次通过拆检、清洗、装配、润滑、调校，最后进行复测。每一步都影响后续操作。
- **复合约束**：
  - 装配步骤要求零件检查结果为通过；
  - 所有工序时间戳必须严格递增；
  - 不能跳过未完成的工序；
  - 复测连续 3 次读数在容差（±5s/d）内方可交付。
- **返工隔离**：失败后机芯进入返工状态，必须显式调用返工接口开启新轮次；旧轮次的所有读数（含失败读数）均保留，新轮次从零开始计数。
- **派生查询**：交付清单根据机芯状态和排序规则动态生成。

## 容器化

固定的 Dockerfile、benzhi.Dockerfile、.dockerignore 及构建脚本已存在于仓库根目录，可直接使用。

```bash
./build_docker.sh
./build_benzhi_docker.sh
```
