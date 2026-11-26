# Ferry Shadow Diff

轮渡售票 / 排班系统重写的影子流量比对服务。线上响应始终来自老系统；同一份请求被非阻塞复制给新系统，比对结果按接口、新版本、时间、字段差异类别和请求参数特征聚合，并提供差异看板与时间段导出。

零第三方 Go 依赖，仅使用标准库和原生 HTML/CSS/JavaScript。

## 快速开始

```bash
# 生成固定种子的 300,000 条历史请求，回放 v1.0.0 → v1.4.0 的修复过程，然后启动看板
make run
# 或
go run ./cmd/ferryshadow -n=300000 -seed=20261127 -addr=:8080
```

打开 <http://localhost:8080>。

常用接口：

- `GET /`：差异看板。
- `GET /api/report?from=2026-11-06&to=2026-11-27&endpoint=price_quote&version=v1.1.0&bucket=day`
- `GET /api/export?format=json|csv&from=...&to=...`
- `GET /api/health`：影子队列、丢弃、超时计数。
- `GET /api/bugs`：模拟新系统中故意埋入的验收差异清单。
- `POST /online/ticket`：生产形态入口；同步返回老系统，异步影子调用新系统。

实时请求示例：

```bash
curl -sS -X POST http://localhost:8080/online/ticket \
  -H 'Content-Type: application/json' \
  -d '{
    "endpoint":"price_quote",
    "route_id":"R01",
    "ticket_type":"child",
    "channel":"app",
    "passenger_count":2,
    "baggage_count":1,
    "crossing_midnight":true,
    "round_trip":true
  }'
```

## 验收

固定种子 `20261127`、300,000 条请求，新系统启用全部 15 个故意埋入的逻辑差异：

```bash
make acceptance
# 等价于 go run ./cmd/acceptance -n=300000 -seed=20261127
```

本机已实际跑通，关键结果：

```text
线上响应与关闭比对逐个一致: true (mismatches=0)
埋点检出: 15/15; 共同特征全部命中: true; +1 元固定差规律: true
干净 Profile 差异数(必须为0): 0; 已忽略噪声字段: 2,379,772
New 挂死隔离: 20000 请求线上总耗时 ~36ms, responsesOK=true, threshold=true
Hub bug pass: submitted=300000 completed=300000 dropped=0
ACCEPTANCE PASSED
```

每个埋点的检出次数和共同特征均由命令打印。15 个根因埋点会形成 23 个字段差异类别，因为一个计价错误还可能如实暴露在 `total_fen`、明细行等价联字段上；验收按 15 个根因字段逐一核对。另可运行：

```bash
go test ./...
go test -race ./internal/compare ./internal/shadow
```

完整验收也被封装为 Go 测试：`internal/acceptance/run_test.go`。

## 看板能力与需求对应

1. **影子复制不影响线上延迟和结果**
   - `shadow.Hub.Submit` 使用有界队列和 `select/default`，队列满时丢弃影子比对任务并计数，绝不阻塞老系统返回。
   - 新系统调用有独立超时；超时、错误、panic 只进入 `/api/health`。
   - 验收用一个永久阻塞的新系统调用压测 20,000 个线上请求，老响应全部正确且总耗时仍在阈值内。

2. **按新版本号分开统计**
   - 聚合键包含 `version`。
   - 看板有版本差异率表和版本筛选；模拟发布序列为 `v1.0.0`（全部问题）→ `v1.1.0` → `v1.2.0` → `v1.3.0` → `v1.4.0`（全部修复）。

3. **双端均错时只比较错误类别**
   - 只比较 `error.category`；`code`、`message`、`retryable` 等差异不计为响应差异，并统计被忽略的错误字段数。
   - 单测：`internal/compare/compare_test.go`。

4. **少数差异的参数共同特征**
   - 每条差异类别聚合 `ticket_type=child`、`crossing_midnight=true`、`promo_code=WELCOME10`、`oversell_edge=true` 等请求特征。
   - 看板展示特征命中率、基线覆盖率和 lift。

5. **固定差值规律**
   - 数值字段记录 delta 分布；当一个类别所有差值相同时展示规律，例如：
     - `data.rounding_fen` 恒为 `+100`，即总金额相关舍入每次多 ¥1.00；
     - `data.cross_midnight_fee_fen` 恒为 `+1000`；
     - `data.available_seats` 恒为 `+5`。

6. **按时间段导出**
   - 页面按钮或 `/api/export` 支持日期/时间范围、接口、版本筛选。
   - JSON 导出完整报告；CSV 导出每日接口差异率和字段类别差异数，可用于修复前后对比。

7. **修复后看到该类差异率随时间下降**
   - 看板趋势图可选择整体、接口或任一字段差异类别。
   - 固定种子数据中，例如 `data.rounding_fen` 在 2026-11-12 发布 `v1.1.0` 后从约 15% 降到 0，并持续为 0。

8. **每个接口的切新结论**
   - `GO`：目标版本样本数 ≥ 1,000 且未发现未忽略差异。
   - `NO_GO`：目标版本仍有差异请求或未清零字段类别。
   - `INSUFFICIENT_DATA`：样本不足。
   - 未指定版本时，结论使用时间范围内该接口的最新版本。

## 噪声字段

以下字段不参与语义比对，只累计忽略数量：

- `request_id`、`trace_id`、`server_time`、`processing_ms`、`node`
- `noise.*`
- `data.quote_token`、`data.generated_at`、`data.cache_node`
- `data.snapshot_at`、`data.refund_token`、`data.calculated_at`
- `data.scanned_at`、`data.device_id`

干净 Profile（`v1.4.0`）在 300,000 条固定种子数据上的语义差异为 0，说明这些噪声不会误报。

## 代码结构

```text
cmd/ferryshadow         演示服务：生成流量、回放聚合、启动看板和在线影子入口
cmd/acceptance          固定种子验收命令
internal/model          票务请求/响应模型与参数特征
internal/ticket         老系统、新系统、15 个埋点和版本 Profile
internal/traffic        固定种子流量生成
internal/compare        JSON 归一化、字段级差异、错误类别规则、噪声忽略
internal/shadow         非阻塞有界队列、超时/ panic 隔离、OnlineHandler
internal/store          按小时/接口/版本/差异类别聚合、特征、样例、导出报告
internal/web            HTTP API、CSV/JSON 导出、嵌入式看板
internal/acceptance     全量验收逻辑
```

## 生产接入边界

这里的新旧票务服务按需求在程序内模拟。真实接入时，把 `shadow.Caller` 从本地 `ticket.NewService` 替换为新系统 HTTP/RPC 客户端即可；比对、聚合、看板和验收逻辑不需要改变。老系统调用和返回路径应保持使用 `shadow.OnlineHandler`，影子队列满时只丢比对任务。
