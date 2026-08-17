# 调用示例

先启动服务：

```bash
go run ./cmd/server
```

## 无筛选和按状态查询

```bash
curl -fsS http://127.0.0.1:8080/movements
curl -fsS 'http://127.0.0.1:8080/movements?status=waiting_timing_test'
```

不传 `status` 会返回全部机芯。未知状态会返回 400，而不是空列表。

## 拆检失败后的清洗门禁

```bash
BASE_URL=http://127.0.0.1:8080
MOVEMENT_ID=$(curl -fsS -X POST "$BASE_URL/movements" \
  -H 'Content-Type: application/json' \
  -d '{"model":"Sellita SW200","promised_date":"2026-10-01T00:00:00Z","risk_level":"high"}' \
  | python3 -c 'import json,sys; print(json.load(sys.stdin)["id"])')

curl -fsS -X POST "$BASE_URL/movements/$MOVEMENT_ID/inspection" \
  -H 'Content-Type: application/json' \
  -d '{"result":false,"notes":"摆轮轴榫损伤","timestamp":"2026-02-01T08:00:00Z"}'

curl -fsS -X POST "$BASE_URL/movements/$MOVEMENT_ID/process" \
  -H 'Content-Type: application/json' \
  -d '{"step":"cleaning","timestamp":"2026-02-01T09:00:00Z","notes":"清洗完成"}'

curl -sS -o /dev/stderr -w '%{http_code}\n' -X POST "$BASE_URL/movements/$MOVEMENT_ID/process" \
  -H 'Content-Type: application/json' \
  -d '{"step":"assembly","timestamp":"2026-02-01T10:00:00Z","notes":"尝试装配"}'

curl -fsS -X POST "$BASE_URL/movements/$MOVEMENT_ID/rework"
```

清洗请求成功，装配请求返回 409，返工请求进入新轮次。

## 批次管理

```bash
BASE_URL=http://127.0.0.1:8080
BATCH_ID=$(curl -fsS -X POST "$BASE_URL/batches" \
  | python3 -c 'import json,sys; print(json.load(sys.stdin)["id"])')
MOVEMENT_ID=$(curl -fsS -X POST "$BASE_URL/movements" \
  -H 'Content-Type: application/json' \
  -d '{"model":"Miyota 9015","promised_date":"2026-11-01T00:00:00Z","risk_level":"low"}' \
  | python3 -c 'import json,sys; print(json.load(sys.stdin)["id"])')

curl -fsS -X POST "$BASE_URL/batches/$BATCH_ID/movements/$MOVEMENT_ID"
curl -fsS "$BASE_URL/batches/$BATCH_ID"
```

## 容器构建

```bash
./build_docker.sh clockmaintenance:local linux/amd64
./build_benzhi_docker.sh clockmaintenance-benzhi:local linux/amd64
```
