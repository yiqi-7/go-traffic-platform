# 潮汐 · Go 交通数据分析平台

一个面向交通运营分析的端到端 MVP：接收交通事件，按时间窗口计算指标，生成异常告警，并通过分析看板和运营后台呈现结果。

## 当前交付范围

- Go 标准库 HTTP API：事件接入、CSV 导入、总览、趋势、路口排行、告警、任务记录和数据源状态。
- 内置合成演示数据：启动后可查看过去 7 天的 10 个路口样本；服务运行期间每 5 分钟继续生成一批演示样本，并包含用于告警演示的持续低速片段。演示数据不代表真实传感器数据。
- React + TypeScript + ECharts 前端：分析看板 4 页，运营后台 2 页。
- 告警状态流：新建 → 已确认 → 已处理。
- CSV 异步导入：任务先创建再处理，支持进度查询、部分成功、失败行原文与原因查询。
- 事件接入支持 `source + eventId` 幂等；未知路口、未来时间和非法数值会被拒绝。
- 服务使用 SQLite 保存事件、告警、导入任务、聚合任务和处理历史，重启后恢复；聚合结果从原始事件重建。
- 演示模式由 `DEMO_DATA` 控制；接入真实数据后可设为 `false`，服务不会再生成合成事件。
- 1 分钟与 5 分钟窗口聚合，每分钟自动重算，并保留手动执行入口；趋势比较和运营统计由当前样本与任务记录计算。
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

前端默认地址：`http://localhost:5173`。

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
| GET | `/api/dashboard/trend` | 趋势数据，支持 `range`、`metric` |
| GET | `/api/dashboard/intersections/top` | 路口排行 |
| GET | `/api/alerts` | 告警列表，支持 `level`、`status` |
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
- 浏览器截图检查：当前 Codex 会话的本地浏览器访问能力不可用，未完成现场截图验证；可在本机打开 `http://localhost:5173` 检查桌面和移动布局。

## 下一步工程化工作

当前版本使用内置演示数据和 SQLite 持久化，以便在没有 PostgreSQL 的服务器上保留完整链路；服务重启不会清空已接入的事件、导入任务、告警状态和任务记录。部署服务通过 `STATE_PATH=/var/lib/go-traffic-platform/state.db` 指定数据文件，不能把状态文件放在只读程序目录。正式生产化仍需要：

1. 按 `migrations/001_init.sql` 将 SQLite 状态仓库替换为 PostgreSQL repository。
2. 将当前内置调度器替换为可观测的任务队列或 `robfig/cron`，并补充失败重试策略。
3. 如需展示真实交通数据，请通过 `/api/traffic/events` 接入事件流或在 `/imports` 导入 CSV；当前服务器没有配置真实传感器数据源。根据产品确认结果替换 `docs/assumptions.md` 中的车辆计数、拥堵指数和告警阈值。
4. 增加管理后台认证、审计权限和更细的时间范围查询。
