# API接口文档

## 基础信息
- 基础路径：`/api`
- 响应格式：`{ code: number, message: string, data: T, requestId: string }`
- 分页响应额外包含 `pagination` 字段：`{ page, pageSize, total, pages }`

## 接口列表

### 健康检查
- `GET /health` — 服务状态

### 数据状态
- `GET /admin/data-status` — 返回存储类型(bool)、数据库(bool)、演示模式、事件总数等

### 仪表盘
- `GET /dashboard/overview` — 总览指标
- `GET /dashboard/trend` — 趋势数据
  - 参数：`range`（5m | 1h | 24h | 7d）、`metric`（vehicles | speed | congestion）、`startTime`、`endTime`、`intersectionId`
- `GET /dashboard/intersections/top` — 路口排行
  - 参数：`limit`（≤100）、`startTime`、`endTime`

### 告警
- `GET /alerts` — 告警列表，支持 `level`、`status`、`startTime`、`endTime`、`page`、`pageSize`
- `PATCH /alerts/:id/acknowledge` — 确认告警，可选 `operator`、`comment`
- `PATCH /alerts/:id/resolve` — 处理告警，可选 `operator`、`comment`

### 事件接入
- `POST /traffic/events` — 单条事件接入，支持 `source + eventId` 幂等
- `POST /traffic/import` — CSV上传（≤20MB），异步导入

### 管理后台
- `GET /admin/import-jobs` — 导入任务列表，支持 `status`、`startTime`、`endTime`、`page`、`pageSize`
- `GET /admin/import-jobs/:id` — 导入任务详情
- `GET /admin/import-jobs/:id/errors` — 失败行明细，含行号和原因
- `GET /admin/aggregation-runs` — 聚合任务运行记录，支持 `taskName`、`status`、`startTime`、`endTime`、`page`、`pageSize`
- `POST /admin/aggregation-runs/run` — 手动触发聚合
- `GET /admin/alerts/history` — 告警处理历史，支持 `startTime`、`endTime`、`page`、`pageSize`

## 参数说明
- 时间参数格式：RFC3339（如 `2026-11-24T08:30:00+08:00`）
- CSV表头：`intersection_id,event_time,vehicle_count,avg_speed,source`
- 分页参数：`page`（默认1）、`pageSize`（默认50，最大200）

