# 潮汐 · Go 交通数据分析平台

一个面向交通运营分析的端到端 MVP：接收交通事件，按时间窗口计算指标，生成异常告警，并通过分析看板和运营后台呈现结果。

线上站点：[https://key123456.online/](https://key123456.online/) · [打开运行总览](https://key123456.online/dashboard)

## 当前交付范围

- Go 标准库 HTTP API：事件接入、CSV 导入、总览、趋势、路口排行、告警、任务记录和数据源状态。
- 内置合成演示数据：启动后可查看过去 7 天的 10 个路口样本；服务运行期间每 5 分钟继续生成一批演示样本，并包含用于告警演示的持续低速片段。演示数据不代表真实传感器数据。
- React + TypeScript + ECharts 前端：分析看板 4 页，运营后台 2 页。
- 告警状态流：新建 → 已确认 → 已处理。
- CSV 异步导入：任务先创建再处理，支持进度查询、部分成功、失败行原文与原因查询。
- 事件接入支持 `source + eventId` 幂等；未知路口、未来时间和非法数值会被拒绝。
- 服务使用 SQLite 保存事件、告警、导入任务、聚合任务和处理历史，重启后恢复；聚合结果从原始事件重建。
- 演示模式由 `DEMO_DATA` 控制；接入真实数据后可设为 `false`，服务不会再生成合成事件。
- 数据来源在状态接口中分层标记：`simulator`（合成演示数据）、事件 API/CSV 导入（业务接入数据）、`normalized-events` 外部事件源（可配置轮询）和摄像头元数据源（只提供图片、位置与时间）。摄像头元数据不会被转换成车辆数或平均速度。
- 1 分钟与 5 分钟窗口聚合，通过 robfig/cron 每分钟自动重算，并保留手动执行入口；趋势比较和运营统计由当前样本与任务记录计算。
- 趋势只展示已经结束的统计窗口；当前窗口尚未完成时不会显示为零值。
- 指标演示口径集中记录在 [docs/assumptions.md](docs/assumptions.md)。
- 前端参考、设计提示词和第三方许可集中记录在 [docs/visual-reference.md](docs/visual-reference.md)、[docs/design-prompts.md](docs/design-prompts.md) 与 [docs/third-party-licenses.md](docs/third-party-licenses.md)。

## 目录

```text
Go交通平台/
├── backend/                 # Go API、聚合任务与 SQLite 持久化存储
│   ├── cmd/server/main.go
│   └── internal/{model,store}
├── frontend/                # React + TypeScript 看板
│   ├── src/App.tsx
│   └── src/styles.css
├── data/demo-traffic.csv    # 含合法与非法行的演示导入文件
├── docs/
│   ├── assumptions.md       # 待确认业务口径的演示假设
│   ├── visual-reference.md  # 页面参考和组件来源
│   ├── design-prompts.md    # 可复制的前端设计提示词
│   └── third-party-licenses.md # 第三方许可记录
└── migrations/              # PostgreSQL 建表草案
```

## 本地启动

### 1. 启动 Go API

```powershell
cd F:\VibeCoding指导\Go交通平台\backend
go run ./cmd/server
```

API 默认监听 `http://localhost:8080`。

### 2. 启动前端

```powershell
cd F:\VibeCoding指导\Go交通平台\frontend
npm install
npm run dev
```

前端默认地址：`http://localhost:5173`。生产构建后，后端会从 FRONTEND_DIR、static 或 frontend/dist 自动托管页面，并提供 SPA 路由回退。

前端通过 `VITE_API_BASE_URL` 指定 API 地址；未设置时使用 `http://localhost:8080/api`。

### 3. 演示链路

1. 打开 `/dashboard` 查看总览、趋势、热点和最新告警。
2. 打开 `/alerts`，确认告警或将告警处理完成。
3. 打开 `/imports`，上传 `data/demo-traffic.csv`，查看部分成功和错误明细接口。
4. 打开 `/operations`，点击“立即执行聚合”，查看任务运行记录。

## 核心接口

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/health` | 服务健康检查 |
| POST | `/api/traffic/events` | 接入单条交通事件 |
| POST | `/api/traffic/import` | 上传 CSV 并创建导入任务 |
| GET | `/api/dashboard/overview` | 总览指标 |
| GET | `/api/dashboard/regions` | 当前可用监控区域 |
| GET | `/api/dashboard/trend` | 趋势数据，支持 `range`、`metric`、`region` |
| GET | `/api/dashboard/intersections/top` | 路口排行，支持 `region` |
| GET | `/api/alerts` | 告警列表，支持 `level`、`status`、`region` |
| PATCH | `/api/alerts/:id/acknowledge` | 确认告警 |
| PATCH | `/api/alerts/:id/resolve` | 处理告警 |
| GET | `/api/admin/import-jobs` | 导入任务列表 |
| GET | `/api/admin/import-jobs/:id` | 导入任务详情和进度 |
| GET | `/api/admin/import-jobs/:id/errors` | 导入失败行明细 |
| GET | `/api/admin/aggregation-runs` | 聚合任务记录 |
| POST | `/api/admin/aggregation-runs/run` | 手动执行一次聚合 |
| GET | `/api/admin/alerts/history` | 告警处理历史 |
| GET | `/api/admin/data-status` | 持久化状态和数据源统计 |

## CSV 格式

表头：

```csv
intersection_id,event_time,vehicle_count,avg_speed,source
```

时间使用 RFC3339，例如 `2026-11-24T08:30:00+08:00`。

## 验证记录

- `go test ./...`：通过。
- `npm run build`：通过。
- API 冒烟：健康检查、总览、告警确认、CSV 部分成功、聚合任务均通过。
- 完整 HTTP 闭环：健康检查、静态路由、事件幂等、趋势、排行、CSV 错误定位、聚合、告警确认与处理、历史记录、运行状态均通过。
- 页面截图与移动布局检查见 docs/screenshots/；截图只作为本地验收证据，不替代线上部署验收。

## 部署状态

本项目同时支持 SQLite 单机部署和 PostgreSQL DATABASE_URL。SQLite 状态文件通过 STATE_PATH 指定；PostgreSQL 连接失败会显式报错，不会静默降级。

Docker 构建命令：

```powershell
cd F:\VibeCoding指导\Go交通平台
docker compose up --build
```

生产服务模板位于 deploy/go-traffic-platform.service，默认监听 127.0.0.1:8081。公开域名、线上版本和发布结果以 docs/deployment.md 中的实时验证记录为准。

当前生产站点：[https://key123456.online/](https://key123456.online/)，运行总览位于 `/dashboard`。服务器信息和发布记录见 [部署与回滚](docs/deployment.md)。

## 数据源与真实数据接入

页面和 `/api/admin/data-status` 会把数据来源分开显示。不要依据“有事件”就判断已经接入实时交通平台：

| 来源 | 如何产生 | 能否作为交通指标 | 当前默认状态 |
| --- | --- | --- | --- |
| `simulator` | 服务内置演示生成器，每 5 分钟为 10 个路口追加样本 | 仅用于演示；不代表传感器 | `DEMO_DATA=true` 时开启 |
| 事件 API | `POST /api/traffic/events` 写入单条业务事件 | 可以，前提是上游真实提供车辆数和平均速度 | 始终可用 |
| CSV 导入 | `/imports` 上传，或 `POST /api/traffic/import` | 可以，前提是文件字段来自真实业务数据 | 始终可用 |
| `normalized-events` | 配置外部 URL，按统一 `{events:[...]}` 格式轮询 | 可以，字段由外部源负责保证 | 默认关闭，需要外部接口与可选 API Key |
| `data-gov-sg-camera` | `https://api.data.gov.sg/v1/transport/traffic-images` 摄像头元数据 | 只能展示摄像头时间、位置和图片；不会生成车辆数/速度 | 默认关闭，无 API Key；不等于指标源 |

### 事件 API 与 CSV

1. 通过 `POST /api/traffic/events` 写入带时区的 RFC3339 单条事件。
2. 在 `/imports` 上传 UTF-8 CSV，查看任务进度、成功行和失败行原文。
3. 通过 `/operations` 手动执行聚合，或等待每分钟定时任务。
4. 在 `/alerts` 完成告警确认和处理。

### 外部统一事件源

将 `DEMO_DATA=false`，并设置以下变量后，服务会按 `TRAFFIC_SOURCE_INTERVAL` 轮询 `TRAFFIC_SOURCE_URL`：

```env
TRAFFIC_SOURCE_ENABLED=true
TRAFFIC_SOURCE_KIND=normalized-events
TRAFFIC_SOURCE_URL=https://example.invalid/traffic/events
TRAFFIC_SOURCE_API_KEY=
TRAFFIC_SOURCE_INTERVAL=1m
TRAFFIC_SOURCE_TIMEOUT=10s
```

外部响应必须明确提供交通指标，不能只返回图片或坐标：

```json
{
  "events": [
    {
      "eventId": "source-event-001",
      "intersectionId": "A-101",
      "timestamp": "2026-11-27T14:50:00+08:00",
      "vehicleCount": 28,
      "avgSpeed": 32.4,
      "source": "external-source"
    }
  ]
}
```

如果接口需要认证，将 `TRAFFIC_SOURCE_API_KEY` 配置为密钥；密钥只放在线上环境变量，不要写入仓库。未配置外部 URL 或 API Key 时，服务不会伪造外部数据，页面会继续显示实际可用的事件来源。

### data.gov.sg 摄像头源

`https://api.data.gov.sg/v1/transport/traffic-images` 是公开可访问的摄像头元数据接口。它返回时间戳、摄像头 ID、经纬度和图片 URL，不返回 `vehicleCount`、`avgSpeed` 或内部路口 ID。因此它只能作为独立的摄像头数据源，用于验证外部源连通性和展示最新摄像头时间；接入后，当前看板的车辆数、速度和拥堵指数仍需事件 API、CSV 或速度/流量接口提供。

### 真实模式判定

生产环境建议使用 `DEMO_DATA=false`。只有当状态接口中存在事件 API、CSV 或外部 `normalized-events` 来源的事件时，页面指标才代表已接入的业务数据；`simulator` 事件始终标记为演示数据。没有事件时页面显示“真实数据尚未接入”，不会将空值或合成数据描述成实时路况。

## 文档

- [MVP 业务假设](docs/assumptions.md)
- [当前验证记录](docs/verification.md)
- [部署与回滚](docs/deployment.md)
- [PRD](Go交通数据分析与可视化平台_项目总览_V1.1.md)

## 已知问题与待解决

### 前端冗余文案治理（进行中）

部分页面曾同时展示标题、来源状态、更新时间、卡片说明和详情解释，导致同一信息重复出现，增加阅读负担。当前已完成运行总览、交通趋势、监控画面、数据来源及运营后台的第一轮精简；后续仍需将规则固化到组件评审和发布验收中：

- 同一信息只在一个可见层级出现：标题、状态、卡片或详情择一。
- 状态提示只保留当前状态和必要的恢复动作。
- 数据口径、来源和操作帮助默认收起，同时保留无障碍文本。
- 时间、区域、来源等字段避免在同屏重复。
- 每次 UI 变更完成桌面/移动端截图、`npm run build`、`git diff --check` 和 Impeccable 检查。

验收标准：页面首屏能在几秒内识别当前任务和下一步操作；异常状态可见且能恢复；必要的数据来源和口径仍可追溯。

## 后续可选工作

1. 产品确认车辆计数、拥堵指数和告警阈值后，替换当前演示口径。
2. 管理后台需要登录时，增加认证、角色和操作审计。
3. 根据正式数据规模补充 P95、并发和导入吞吐的性能基线。
