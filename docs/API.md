# API 接口文档

本文档描述当前 `v1.0.0` 服务实际提供的 HTTP 接口。所有路径均以 `/api` 为基础；部署后前端与 API 使用同源路径。

## 响应约定

成功响应：

```json
{
  "code": 0,
  "message": "success",
  "data": {},
  "requestId": "req-...",
  "pagination": {
    "page": 1,
    "pageSize": 50,
    "total": 1,
    "pages": 1
  }
}
```

- `code`：成功时为数字 `0`；失败时为稳定的字符串业务错误码，例如 `INVALID_TIME`、`UNKNOWN_INTERSECTION`、`ALERT_STATE_ERROR`。
- `message`：面向调用方的中文说明。
- `data`：成功时的业务数据；错误时为 `null`。
- `requestId`：响应头 `X-Request-ID` 中的请求标识。调用方也可以主动发送 `X-Request-ID` 便于日志追踪。
- `pagination`：仅分页接口返回；`data` 仍然是数组，以兼容现有前端，同时附带 `X-Total-Count`、`X-Page`、`X-Page-Size` 响应头。
- HTTP 状态码表达协议结果，业务错误码表达具体失败原因。

## 健康检查与运行状态

### `GET /api/health`

返回服务版本、UTC 时间和存储状态。存储访问异常时，`status` 为 `degraded`。

```json
{
  "code": 0,
  "message": "success",
  "data": {
    "status": "ok",
    "service": "traffic-platform-api",
    "version": "v1.0.0",
    "time": "2026-11-25T06:00:00Z",
    "storage": {}
  },
  "requestId": "req-..."
}
```

### `GET /api/admin/data-status`

返回当前存储、数据源和运行质量：

- `storage`、`database`：字符串，描述存储引擎与数据库类型。
- `persistent`：布尔值，表示数据是否跨服务重启保存。
- `demoEnabled`：布尔值，表示演示数据是否启用。
- `dataSources`：各来源事件数及最近事件时间；`simulator` 是明确的模拟数据源。事件 API、CSV 导入和外部 `normalized-events` 源都按请求中的 `source` 记录；摄像头元数据源单独记录，不会产生交通指标事件。
- `requestCount`、`requestErrors`、`dashboardRequests`、`dashboardLatencyMs`、`eventRejected`、`aggregationFailed`：当前服务进程内的运行统计。
- `lastRequestAt`、`lastPersisted`：可选时间字段。

`requestCount` 等进程指标在服务重启后重新计数；事件、告警、导入和聚合记录由持久化存储恢复。

### `GET /api/traffic/weathercams`

返回 Fintraffic / Digitraffic weathercam 的最新道路摄像头快照。`status` 描述来源健康与最近成功获取时间，`snapshot.cameras` 包含站点、预置位、图片地址、观测时间和坐标。该接口只提供现场画面元数据，不生成车辆数、速度或拥堵指标；图片约每 10 分钟更新，页面应同时显示观测时间和过期状态。

### `GET /api/traffic/weathercams/stream?stationId=...&presetId=...`

WebSocket 端点。连接后先发送一条 JSON 帧元数据，再发送对应的 JPEG 二进制帧；之后按 `DIGITRAFFIC_WEATHERCAM_STREAM_INTERVAL` 推送当前监控点的最新快照。它是“WebSocket 推送的快照序列”，不是上游连续视频流。服务端只接受当前快照中的站点和预置位，图片新帧直接替换旧帧。

### `GET /api/traffic/weathercams/replay?stationId=...&presetId=...`

按需生成当前监控点的延迟 MP4 回放。需要在服务端启用 `DIGITRAFFIC_WEATHERCAM_REPLAY_ENABLED=true`，且监控点至少已经通过 WebSocket 接收过两张带不同观测时间的 JPEG 快照。回放使用有界磁盘缓存，默认最多保留 60 张或 30 分钟内容；重复的上游图片不会重复保存。`DIGITRAFFIC_WEATHERCAM_REPLAY_SPEED` 控制时间压缩倍数（默认 30，即 30 秒的真实间隔压缩为约 1 秒）。

该端点生成的是“图片序列回放”，不包含两张快照之间真实不存在的运动细节。服务端需要可执行的 FFmpeg（可通过 `DIGITRAFFIC_WEATHERCAM_FFMPEG_PATH` 指定）；未启用时返回 `REPLAY_DISABLED`，帧数不足时返回 `REPLAY_UNAVAILABLE`，编码器不可用时返回 `REPLAY_ENCODER_UNAVAILABLE`。

该接口只针对当前监控点生成 MP4，不会为全部摄像头持续录制，也不会保存无限历史帧。由于上游画面约每 5–10 分钟才更新一次，编码视频在两张新图片之间只能重复上一帧，不会产生真实运动细节；产品上应称为“延迟图片回放”或“状态变化记录”，不要理解为连续视频。

## 交通事件接入

### 数据源语义

看板指标只由包含 `vehicleCount` 与 `avgSpeed` 的交通事件计算。`simulator` 事件是合成演示数据；调用方通过事件 API 或 CSV 接入时，应在 `source` 中填写真实上游名称。摄像头图片、坐标和时间戳属于元数据，不能直接填入车辆数或速度字段。

外部统一事件源由服务配置轮询，环境变量如下：

```env
DEMO_DATA=false
TRAFFIC_SOURCE_ENABLED=true
TRAFFIC_SOURCE_KIND=normalized-events
TRAFFIC_SOURCE_URL=https://example.invalid/traffic/events
TRAFFIC_SOURCE_API_KEY=
TRAFFIC_SOURCE_INTERVAL=1m
TRAFFIC_SOURCE_TIMEOUT=10s
```

响应格式为 `{ "events": [ ... ] }`，数组元素使用下方单条事件格式。需要认证的上游使用 `TRAFFIC_SOURCE_API_KEY`，服务通过 `X-API-Key` 请求头发送；未配置 URL 时不会生成任何外部事件。

### `POST /api/traffic/events`

请求体：

```json
{
  "eventId": "sensor-000001",
  "intersectionId": "A-101",
  "timestamp": "2026-11-25T08:30:00+08:00",
  "vehicleCount": 42,
  "avgSpeed": 18.6,
  "source": "sensor"
}
```

- `timestamp` 必须是带时区的 RFC3339 字符串。
- `vehicleCount` 必须为非负整数，`avgSpeed` 必须为非负数值，单位约定为 km/h。
- `source + eventId` 是幂等键；重复提交同一来源和事件 ID 不会生成第二条事件。
- 未配置路口、未来时间或非法数值会返回 `400`。

### `POST /api/traffic/import`

使用 `multipart/form-data` 上传字段 `file`。文件必须是 UTF-8 CSV，最大 20 MB，接口创建异步导入任务并立即返回任务对象。

CSV 表头固定为：

```csv
intersection_id,event_time,vehicle_count,avg_speed,source
```

时间使用带时区的 RFC3339。任务允许部分成功；失败行会保存物理行号、原始行内容和错误原因。CSV 表头是第一行，表头之后第一行数据是第 2 行。

## Dashboard

### `GET /api/dashboard/regions`

返回交通指标支持的区域列表。该列表只来自当前指标监测点的 `Intersection.Zone`，不包含摄像头元数据中的城市或行政区；监控画面使用自己的摄像头区域筛选。

返回当前可用的交通指标区域列表。区域来自当前已注册且有指标数据的交通监测点；摄像头行政区域由监控页单独筛选，不会合并到此列表。返回格式为 `{ "regions": ["区域名"] }`。

### `GET /api/dashboard/overview`

返回总车流、平均速度、平台速度拥堵分数、活动告警数、热点路口、更新时间和数据新鲜度。可选查询参数 `region` 按监测点区域筛选。拥堵分数按自由流参考速度归一化，取值 0–100，数值越大表示速度下降越明显；它不是上游官方拥堵指数。

### `GET /api/dashboard/trend`

查询参数：

| 参数 | 说明 |
| --- | --- |
| `range` | `5m`、`1h`、`24h`、`7d`，默认 `24h` |
| `metric` | `vehicles`、`speed`、`congestion` |
| `interval` | 可选窗口间隔。未提供时由范围决定 |
| `intersectionId` | 可选，仅限已配置路口 |
| `region` | 可选，按监测点区域筛选 |
| `startTime`、`endTime` | 可选，RFC3339 自定义时间范围；结束必须晚于开始 |

趋势只返回已经结束的统计窗口，不把尚未完成的当前窗口显示为零。

### `GET /api/dashboard/intersections/top`

查询参数：`limit`（默认 10，最大 100）、`startTime`、`endTime`、`region`。返回当前区域内按拥堵指数重新排名的路口摘要。

## 告警

### `GET /api/alerts`

查询参数：`level`（`all`、`critical`、`warning`、`info`）、`status`（`all`、`new`、`acknowledged`、`resolved`）、`startTime`、`endTime`、`page`、`pageSize`、`region`。

`page` 默认 1；`pageSize` 默认 50，最大 200。响应 `data` 是当前页数组，分页信息在 `pagination` 中。

### `PATCH /api/alerts/:id/acknowledge`

将新建告警转为已确认。请求体可选：

```json
{ "operator": "林默", "comment": "已通知现场巡检组" }
```

### `PATCH /api/alerts/:id/resolve`

将告警转为已处理，并写入操作历史。请求体字段与确认接口相同。非法状态迁移返回 `409`，不存在的告警返回 `404`。

## 管理后台

### `GET /api/admin/import-jobs`

查询参数：`status`、`startTime`、`endTime`、`page`、`pageSize`。状态包括 `pending`、`running`、`succeeded`、`partially_failed`、`failed`。

### `GET /api/admin/import-jobs/:id`

返回单个导入任务的最新进度、成功与失败行数及文件级错误。前端在任务运行期间轮询此接口。

### `GET /api/admin/import-jobs/:id/errors`

返回失败行明细：`rowNumber` 是 CSV 物理行号，`rawContent` 保留原始行，`message` 说明校验失败原因。

### `GET /api/admin/aggregation-runs`

查询参数：`taskName`、`status`、`startTime`、`endTime`、`page`、`pageSize`。返回 1 分钟和 5 分钟聚合任务记录；`durationMs` 表示执行耗时。

### `POST /api/admin/aggregation-runs/run`

立即执行一次聚合。定时任务也会每分钟执行一次。

### `GET /api/admin/alerts/history`

查询参数：`startTime`、`endTime`、`page`、`pageSize`。返回告警状态变更、操作人、备注和时间。

## Digitraffic 多窗口数据

`GET /api/traffic/digitraffic` 返回六个站点的最新双向原始观测、所选传感器 ID、窗口起止时间和来源署名。事件新增 `windowSeconds`（300 或 3600）及 `measurementKind`（`rate` 或 `raw`），用于存储和查询时保持窗口含义。

`GET /api/dashboard/overview` 的 `windowSeconds` 表示总览车辆数的时间范围。不同方向混合 5 分钟和 60 分钟数据时，返回 `countNormalized=true`、`windowSeconds=3600`，车辆数及速度权重按小时流率统一换算。`GET /api/dashboard/intersections/top` 每行保留其原生 `windowSeconds`。

`GET /api/dashboard/trend` 返回实际 `intervalSeconds` 和对应单位。选择含小时观测的数据时，粒度至少为 3600 秒；自定义时间范围只返回完整的原生小时窗口。历史逐车回填覆盖的小时会替代重叠流率数据，避免重复累计。

## 时间与错误约定

- 所有请求时间必须使用 RFC3339，并明确时区，例如 `2026-11-25T08:30:00+08:00` 或 `2026-11-25T00:30:00Z`。
- 服务内部按绝对时间计算和存储；前端展示时使用浏览器本地时区。
- 常见错误码：`INVALID_TIME`、`INVALID_TIME_RANGE`、`UNKNOWN_INTERSECTION`、`VALIDATION_ERROR`、`ALERT_STATE_ERROR`。

