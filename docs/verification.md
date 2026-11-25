# 验证记录

本记录只收录当前仓库可复现的验证结果。演示数据与真实数据会按接口状态明确区分。

## 自动化验收

| 功能 | 对应用例 | 结果 |
|---|---|---|
| 服务启动与错误码 | 健康检查版本、统一错误响应、未知 API 404 | 已通过 |
| 单条事件接入 | RFC3339 校验、未知路口拒绝、`source + eventId` 幂等 | 已通过 |
| 聚合与告警 | 1m/5m 指标、加权车速、流量异常、低速连续异常、去重 | 已通过 |
| 告警状态流 | 新建 → 已确认 → 已处理，操作人和备注写入历史 | 已通过 |
| CSV 导入 | 部分成功、物理行号、错误原文、大文件逐行读取 | 已通过 |
| 查询与分页 | 趋势、排行、告警、导入任务、聚合记录、时间筛选 | 已通过 |
| 运行监控 | 业务请求、错误数、Dashboard 平均耗时、拒绝事件数 | 已通过 |
| 静态前端托管 | 首页、SPA 子路由回退、静态资源、未知 API 404 | 已通过 |
| 定时聚合 | `robfig/cron` 定时注册的聚合执行单元 | 已通过 |
| 前端生产构建 | TypeScript 类型检查与 Vite 打包 | 已通过 |
| 真实模式空数据 | `DEMO_DATA=false` + 新 SQLite 库：概览、页面文案与数据来源状态 | 已通过 |
| 响应式页面 | 1440 px、1024 px、390 px 浏览器截图与溢出检查 | 已通过 |
| PostgreSQL 迁移与持久化 | 嵌入式 PostgreSQL 的建表迁移、重启恢复、幂等写入、事务失败重试 | 已通过 |
| 线上端到端闭环 | 公开域名的页面、API、CSV 错误行、告警状态流、聚合与服务重启恢复 | 已通过 |

## 当前复现命令

```powershell
cd F:\VibeCoding指导\Go交通平台\backend
go test ./... -count=1 -timeout 300s

cd F:\VibeCoding指导\Go交通平台\frontend
npm run build
```

完整 HTTP 用例入口：

```powershell
cd F:\VibeCoding指导\Go交通平台\backend
go test ./cmd/server -run TestEndToEndHTTPDataPipeline -count=1 -timeout 120s
```

项目根目录统一验证：

```powershell
cd F:\VibeCoding指导\Go交通平台
npm run verify
```

## 页面验收样张

- `docs/screenshots/dashboard-1440.png`
- `docs/screenshots/dashboard-trend-1440.png`
- `docs/screenshots/dashboard-intersections-1440.png`
- `docs/screenshots/alerts-1440.png`
- `docs/screenshots/imports-1440.png`
- `docs/screenshots/operations-1440.png`
- `docs/screenshots/operations-1024.png`
- `docs/screenshots/dashboard-mobile-390.png`
- `docs/screenshots/dashboard-empty-real-1440.png`

演示视频：`docs/traffic-platform-demo.mp4`。时长 61.97 秒，1280×720、H.264；从总览开始，依次展示趋势筛选、路口选择、告警操作、CSV 错误明细和手动聚合。视频由真实浏览器操作录制，并在首尾加入项目标题卡。

上述为本地生产构建与测试数据库的验收样张。它们不证明线上已更新；线上状态见 `docs/deployment.md`。

## 业务闭环

测试从一个空的真实数据存储开始，验证：

1. 接入一条交通事件并重复提交同一事件。
2. 非法时间得到明确的 400 响应，并计入拒绝事件。
3. 趋势与排行接口返回刚接入的数据。
4. 导入包含一条合法行和一条非法行的 CSV，核对物理行号。
5. 手动执行聚合，生成 1 分钟与 5 分钟运行记录。
6. 构造三个低速窗口，触发告警。
7. 确认告警、完成处理，并核对历史记录。
8. 运行状态接口返回关闭演示模式和一次拒绝事件。

## 验证边界

- 当前服务器未接入真实交通传感器数据；演示数据不会被描述为实时路况。
- PRD 未给出正式车辆计数、拥堵指数和告警阈值口径；当前实现使用集中记录的演示假设。
- 性能验收值未在 PRD 中定义，本项目不声称达到某个 P95 数值。
- 页面视觉检查与线上部署状态需按发布记录单独验收，凡未实际完成的检查不写入这里。
- 当前公开域名已运行 `v1.0.0`；生产存储为 SQLite。PostgreSQL 建表、迁移和持久化路径由嵌入式 PostgreSQL 集成测试验证，不被说成当前线上主存储。
