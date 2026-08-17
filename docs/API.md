# HTTP API

服务使用 JSON 请求和响应，时间字段统一采用 RFC3339，例如 `2026-01-02T08:00:00Z`。错误响应格式为 `{"error":"错误说明"}`。

## 状态码

- `200`：查询或状态变更成功
- `201`：资源创建成功
- `400`：JSON、枚举或参数格式无效
- `404`：机芯、批次或接口不存在
- `409`：参数合法，但与当前业务状态冲突

## 机芯

### 创建机芯

`POST /movements`

```json
{
  "model": "ETA 2824-2",
  "promised_date": "2026-12-31T00:00:00Z",
  "risk_level": "medium"
}
```

`risk_level` 可取 `low`、`medium` 或 `high`。

### 查询机芯

`GET /movements` 返回全部机芯。`GET /movements?status=received` 按状态筛选。支持的状态为 `received`、`inspection_passed`、`inspection_failed`、`cleaning_done`、`assembly_done`、`lubrication_done`、`adjusting_done`、`waiting_timing_test`、`delivered` 和 `rework`。

### 记录拆检

`POST /movements/{movement_id}/inspection`

```json
{
  "result": true,
  "notes": "关键零件状态正常",
  "timestamp": "2026-01-02T08:00:00Z"
}
```

拆检只能在当前轮次的 `received` 状态记录。

### 记录工序

`POST /movements/{movement_id}/process`

```json
{
  "step": "cleaning",
  "timestamp": "2026-01-02T09:00:00Z",
  "notes": "清洗完成"
}
```

`step` 依次为 `cleaning`、`assembly`、`lubrication` 和 `adjusting`。拆检未通过时允许清洗，但装配会返回 409；此时可以调用返工接口进入下一轮。

### 添加走时复测

`POST /movements/{movement_id}/timing-test`

```json
{
  "reading": 2.5,
  "timestamp": "2026-01-02T13:00:00Z"
}
```

只有 `waiting_timing_test` 状态可以添加读数。读数单位为秒每天，连续三次读数绝对值不超过 5 时状态变为 `delivered`；任一读数超出范围时状态变为 `rework`。

### 开启返工

`POST /movements/{movement_id}/rework`

走时失败、拆检失败或拆检失败后完成清洗的机芯可以开启返工。成功后轮次加一，状态回到 `received`。

## 保养批次

### 创建批次

`POST /batches`

无需请求体，返回批次 ID、关联机芯 ID 列表和创建时间。

### 关联机芯

`POST /batches/{batch_id}/movements/{movement_id}`

同一机芯重复关联同一批次是幂等操作；关联到另一个批次会返回 409。

### 查询批次

`GET /batches/{batch_id}`

响应同时包含批次信息和当前关联机芯的快照。

## 交付清单

`GET /delivery-list`

返回状态为 `waiting_timing_test` 或 `delivered` 的机芯。排序依次使用承诺日期、风险等级、创建时间和机芯 ID，结果在公开排序键相同时仍然确定。

## 时间规则

同一轮次内，拆检、每道工序和每次复测的时间必须严格晚于上一事件。被拒绝的请求不会追加记录或改变机芯状态。返工产生的新轮次使用独立的时间序列。
