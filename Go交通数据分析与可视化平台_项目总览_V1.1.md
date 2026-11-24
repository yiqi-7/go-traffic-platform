# Go 交通数据分析与可视化平台

> **文档版本：** V1.1  
> **需求基线：** 用户提供的《PRD：Go 交通数据分析与可视化平台 Draft v0.1》  
> **文档性质：** 项目需求与工程设计总览  
> **适用阶段：** MVP 设计、开发、联调与验收

本文档将原始 PRD、前期讨论和工程实施建议统一整理。为避免把建议误认为既定需求，全文使用以下标记：

- **[PRD]**：用户提供的 PRD 已明确的需求。
- **[建议]**：为保证系统可实现、可维护而补充的工程建议，尚不视为最终业务决定。
- **[待确认]**：当前缺少明确口径，开发前需要确定。

---

## 目录

1. [项目概述](#1-项目概述)
2. [产品参考与设计原则](#2-产品参考与设计原则)
3. [目标用户与权限](#3-目标用户与权限)
4. [MVP 范围与验收主线](#4-mvp-范围与验收主线)
5. [系统架构与数据流](#5-系统架构与数据流)
6. [前端页面规划](#6-前端页面规划)
7. [后端模块与技术选型](#7-后端模块与技术选型)
8. [数据库设计](#8-数据库设计)
9. [指标口径与异常规则](#9-指标口径与异常规则)
10. [API 接口设计](#10-api-接口设计)
11. [后台监控与运行状态](#11-后台监控与运行状态)
12. [关键工程约束与风险](#12-关键工程约束与风险)
13. [非功能要求](#13-非功能要求)
14. [开发计划与阶段验收](#14-开发计划与阶段验收)
15. [交付物](#15-交付物)
16. [待确认事项](#16-待确认事项)
17. [项目实施原则](#17-项目实施原则)

---

## 1. 项目概述

### 1.1 项目定位

[PRD] 本项目是一个包含**交通数据接入、原始数据存储、时间窗口聚合、异常检测、告警管理和可视化展示**的完整型数据产品。

**一句话定义：**

> 构建一个支持交通事件接入、窗口聚合、异常检测和大屏展示的 Go 交通数据分析平台。

项目的重点不是简单实现一组 CRUD 接口，而是将原始交通数据转换为可查询、可解释的统计指标、趋势、路口排行和异常告警。

### 1.2 核心目标

1. 稳定接收交通事件，并将原始数据写入数据库。
2. 按 1 分钟和 5 分钟时间窗口计算交通指标。
3. 根据业务规则识别异常交通状态并生成告警。
4. 通过 Dashboard API 提供总览、趋势、排行和告警数据。
5. 通过前端页面展示交通分析结果。
6. 支持管理员导入数据、查看任务状态和处理告警。
7. 形成可以运行、测试、部署和演示的端到端项目。

### 1.3 系统入口

[PRD] 系统规划为两个独立入口：

| 系统 | 域名约定 | 主要用户 | 主要职责 |
|---|---|---|---|
| 分析看板 | `app.xxx.com` | 分析用户 | 查看交通指标、趋势、路口排行和告警 |
| 管理后台 | `admin.xxx.com` | 管理员 | 数据导入、任务监控、告警处理和运行记录 |

两个入口可以共用同一套 Go 后端 API。是否部署为两个前端应用，属于工程实现选择，不影响产品功能边界。

---

## 2. 产品参考与设计原则

### 2.1 竞品参考

[PRD] 参考产品：**TomTom Traffic Index**  
官方地址：[https://www.tomtom.com/traffic-index/](https://www.tomtom.com/traffic-index/)

参考重点是交通数据产品的指标组织和分析表达方式，不是直接复制其页面或数据口径。

### 2.2 产品设计原则

1. **总览页突出关键指标。** 使用少量核心指标建立全局认知，避免在首页堆叠大量图表。
2. **趋势页突出时间变化。** 通过时间范围切换和趋势图观察车流量、平均车速等指标变化。
3. **排行页突出路口比较。** 通过拥堵排行和关键指标识别热点路口。
4. **告警页突出异常定位与处理。** 明确展示告警级别、发生时间、路口、触发规则和处理状态。
5. **管理端突出运营状态。** 重点展示数据导入、聚合任务、错误记录和告警处理记录。
6. **整体定位为数据产品。** 页面视觉和信息组织应强调指标、趋势、异常和任务健康状态，而不只是普通后台列表。

### 2.3 页面参考重点

| 参考页面类型 | 重点观察内容 | 本项目对应页面 |
|---|---|---|
| 交通总览 | 如何用少量指标呈现整体交通状态 | 总览页 |
| 趋势与排名 | 如何表达时间变化和对象间差异 | 趋势页、路口排行页 |
| 数据监控 | 如何组织告警、数据状态和任务状态 | 告警页、管理后台 |

---

## 3. 目标用户与权限

### 3.1 目标用户

- **分析人员：** 关注交通趋势、车流变化、拥堵状态和重点路口。
- **管理员：** 关注数据导入、任务运行状态、异常告警和告警处理结果。

### 3.2 角色权限

| 角色 | 权限 |
|---|---|
| 分析用户 | 查看总览、趋势、路口排行和告警信息 |
| 管理员 | 导入数据、查看导入任务、查看聚合任务状态、处理告警、查看处理记录 |

[PRD] 第一版不建设复杂的多租户权限体系。

[待确认] PRD 没有明确是否需要登录认证。即使不做复杂权限，正式部署时仍应明确管理后台是否需要基础登录保护；本地演示阶段可以采用简化方案。

---

## 4. MVP 范围与验收主线

### 4.1 第一版必须实现

[PRD]

- 交通事件接入接口。
- 原始交通数据落库。
- 定时聚合任务。
- 异常检测规则。
- 告警生成、查询和处理。
- Dashboard 查询接口。
- 总览指标、趋势图、Top 路口和告警面板。
- 管理端 CSV 导入或模拟数据入口。
- 导入任务状态和聚合任务状态查询。

### 4.2 第一版暂不实现

[PRD]

- Kafka / Flink 级别的流式处理体系。
- 复杂 GIS 地图引擎。
- 机器学习交通预测模型。
- 多租户平台权限。

第一版不应为了技术完整性而引入超出 MVP 必要范围的基础设施。

### 4.3 端到端验收主线

第一版必须能够完成以下闭环：

1. 通过模拟器或 CSV 文件提供交通事件。
2. Go 接入服务完成参数校验，并将有效数据写入原始数据表。
3. 定时任务读取原始数据，生成 1 分钟和 5 分钟聚合结果。
4. 异常检测规则根据聚合指标生成告警。
5. Dashboard API 返回概览、趋势、排行和告警数据。
6. 前端页面正确展示 API 返回的分析结果。
7. 管理员能够查看导入任务、聚合任务状态，并完成告警处理。

**验收重点：** 不以页面是否完成作为唯一标准，而要验证从数据进入系统到分析结果展示的整个链路。

---

## 5. 系统架构与数据流

### 5.1 总体架构

```mermaid
flowchart LR
    SOURCE["数据源 / 模拟器 / CSV"] --> INGEST["Go 数据接入 API"]
    INGEST --> RAW["原始交通事件表"]
    RAW --> AGG["定时聚合任务"]
    AGG --> AGGDB["1min / 5min 聚合表"]
    AGGDB --> RULE["异常检测规则"]
    RULE --> ALERT["告警表"]
    AGGDB --> DASH["Dashboard API"]
    ALERT --> DASH
    APP["分析看板 app.xxx.com"] --> DASH
    ADMIN["管理后台 admin.xxx.com"] --> ADMINAPI["管理接口"]
    ADMINAPI --> IMPORT["数据导入与任务管理"]
    IMPORT --> INGEST
```

### 5.2 主要数据链路

```mermaid
flowchart TD
    SOURCE["数据源 / CSV / 模拟器"] --> INGEST["数据接入"]
    INGEST --> VALIDATE["格式校验与业务校验"]
    VALIDATE --> RAW["原始事件存储"]
    RAW --> AGG["时间窗口聚合"]
    AGG --> AGGDB["1分钟 / 5分钟聚合结果"]
    AGGDB --> RULE["异常规则判断"]
    RULE --> ALERT["告警生成与状态管理"]
    AGGDB --> API["Dashboard API"]
    ALERT --> API
    API --> FRONT["总览 / 趋势 / 排行 / 告警"]
    ADMIN["管理员"] --> IMPORT["CSV 导入页面"]
    IMPORT --> INGEST
    ADMIN --> OPS["任务与告警管理页面"]
    OPS --> ADMINAPI["Admin API"]
```

### 5.3 后端模块划分

建议按业务职责拆分，不要将所有逻辑堆积在路由处理函数中。

| 模块 | 主要职责 |
|---|---|
| `ingest` | 接收交通事件、参数校验、数据写入 |
| `aggregation` | 1 分钟和 5 分钟窗口聚合、聚合任务执行 |
| `alerts` | 异常规则判断、告警生成、告警状态流转 |
| `dashboard` | 总览、趋势、路口排行和告警查询 |
| `imports` | CSV 上传、解析、批量写入、导入任务记录 |
| `admin` | 导入任务、聚合任务和告警处理记录管理 |

### 5.4 模块职责边界

- HTTP Handler：负责接收请求、参数绑定、调用业务服务和组织响应。
- Service：承载业务规则，例如聚合、告警判定和导入流程。
- Repository / DAO：负责数据库读写。
- Scheduler：负责定时触发任务，不直接承载复杂业务计算。
- Dashboard：负责查询和组织展示数据，不重复实现聚合业务逻辑。

以上是推荐的代码组织方式，不是 PRD 强制规定的目录结构。

---

## 6. 前端页面规划

[PRD] 前端共规划 **2 套入口、6 个大页面**：分析看板 4 页，管理后台 2 页。

### 6.1 分析看板：`app.xxx.com`

| 页面 | 路由 | 核心功能 |
|---|---|---|
| 总览页 | `/dashboard` | 总车流、当前告警数、最拥堵路口 |
| 趋势页 | `/dashboard/trend` | 车流趋势图、时间范围切换 |
| 路口排行页 | `/dashboard/intersections` | 拥堵排行、关键路口指标 |
| 告警页 | `/alerts` | 告警列表、级别筛选、处理状态 |

#### 6.1.1 总览页

核心展示：

- 总车流量。
- 当前告警数量。
- 最拥堵路口。
- [建议] 平均车速、整体拥堵指数和数据更新时间。

页面目标：用户进入页面后能够快速了解当前交通状态。指标卡片不宜过多，重点信息应优先展示。

#### 6.1.2 趋势页

核心展示：

- 车流趋势图。
- 时间范围切换。
- [建议] 平均车速和拥堵指数趋势，可通过指标切换查看。

页面目标：帮助用户理解交通指标在指定时间范围内的变化。

#### 6.1.3 路口排行页

核心展示：

- Top 10 拥堵路口。
- 拥堵指数。
- 车流量和平均车速等关键指标。

页面目标：识别拥堵程度较高的路口并比较其交通状态。

#### 6.1.4 告警页

核心展示：

- 告警发生时间、路口、级别、规则和描述。
- 按告警级别筛选。
- 告警状态。
- 告警确认和处理操作。

页面目标：让异常能够被定位、确认并完成处理。

### 6.2 管理后台：`admin.xxx.com`

| 页面 | 路由 | 核心功能 |
|---|---|---|
| 数据导入页 | `/imports` | CSV 上传、导入任务状态、导入结果和错误明细 |
| 任务与告警管理页 | `/operations` | 聚合任务状态、执行记录、告警处理记录 |

**路由口径说明：** PRD 的页面架构使用 `admin:/imports` 和 `admin:/operations`，表示这两个路由位于 `admin.xxx.com` 域名下。因此本文统一采用：

- `https://admin.xxx.com/imports`
- `https://admin.xxx.com/operations`

PRD 后面的建议页面表格出现了 `/admin/imports`，与双入口设计不完全一致。除非最终决定将两个前端入口合并到同一个域名，否则不建议在管理后台子域名下再增加 `/admin` 前缀。

#### 6.2.1 数据导入页

核心功能：

- 上传 CSV 文件。
- 创建并执行导入任务。
- 查看任务状态和进度。
- 查看总行数、成功行数和失败行数。
- 定位失败行及其错误原因。

#### 6.2.2 任务与告警管理页

核心功能：

- 查看聚合任务执行状态。
- 查看任务开始时间、结束时间、耗时和错误信息。
- 查看告警处理记录。
- 判断数据处理链路是否正常运行。

### 6.3 前端核心组件

- 指标卡片。
- 折线图、柱状图。
- Top N 排行榜。
- 告警列表和状态标签。
- 时间范围筛选器。
- CSV 上传组件。
- 导入任务状态和错误详情。
- 聚合任务运行状态组件。

### 6.4 前端技术建议

[PRD] 前端采用 React / Next.js、TypeScript，图表库考虑 ECharts 或 AntV。

[建议] 对当前 MVP，可采用以下组合：

- React + TypeScript。
- Vite 或 Next.js（二选一，按部署方式和团队熟悉度决定）。
- ECharts（适合趋势图、组合图和数据大屏）。
- Ant Design（用于表格、筛选器、上传组件和后台通用 UI）。

不要同时引入 ECharts 和 AntV；第一版选择一个图表库即可。

---

## 7. 后端模块与技术选型

### 7.1 技术栈

| 层次 | PRD 选型 | 本文建议 |
|---|---|---|
| 语言 | Go | Go |
| Web 框架 | Gin / Fiber | MVP 优先选 Gin，避免同时维护两套框架 |
| 数据库 | PostgreSQL | PostgreSQL |
| 定时任务 | `robfig/cron` | `robfig/cron` |
| 前端框架 | React / Next.js | React + TypeScript；Vite / Next.js 按部署需求确定 |
| 图表 | ECharts / AntV | 第一版优先选 ECharts |
| 部署 | PRD 未限定 | Docker Compose + Nginx，可按部署环境调整 |

### 7.2 技术选型说明

- **Gin：** 用于实现事件接入、Dashboard 和管理端 API。
- **PostgreSQL：** 保存原始事件、聚合指标、告警、导入任务和任务运行记录。
- **robfig/cron：** 按固定周期触发聚合任务。调度器只负责触发，聚合逻辑放在业务服务中。
- **React / TypeScript：** 实现分析看板和管理后台。
- **ECharts：** 实现趋势、排行及指标可视化。
- **Docker Compose：** 便于本地统一启动 Go 服务和 PostgreSQL；部署环境可再配置 Nginx。

### 7.3 第一版不建议引入的技术

第一版无需为了架构复杂度引入 Kafka、Flink、复杂 GIS 引擎或机器学习预测系统。当前数据规模和 MVP 目标尚未证明需要这些组件。

---

## 8. 数据库设计

本节分为 **PRD 已给出的核心表** 和 **为满足页面及运行管理而建议补充的表**。以下 SQL 是设计草案，正式建表前仍需结合最终字段口径、PostgreSQL 版本和迁移工具检查。

### 8.1 原始交通事件表：`raw_traffic_events`

用途：保存接入的原始交通事件，为 1 分钟和 5 分钟聚合提供数据来源。

```sql
CREATE TABLE raw_traffic_events (
    id BIGSERIAL PRIMARY KEY,
    source_event_id TEXT,
    intersection_id TEXT NOT NULL,
    event_time TIMESTAMPTZ NOT NULL,
    vehicle_count INT NOT NULL CHECK (vehicle_count >= 0),
    avg_speed NUMERIC(10, 2),
    source TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_raw_events_intersection_time
    ON raw_traffic_events (intersection_id, event_time);

CREATE INDEX idx_raw_events_event_time
    ON raw_traffic_events (event_time);

CREATE UNIQUE INDEX uq_raw_events_source_event
    ON raw_traffic_events (source, source_event_id)
    WHERE source_event_id IS NOT NULL;
```

字段说明：

| 字段 | 含义 |
|---|---|
| `id` | 数据库内部主键 |
| `source_event_id` | 数据源侧事件 ID，用于识别重复事件；数据源不提供时可为空 |
| `intersection_id` | 路口标识 |
| `event_time` | 事件发生时间 |
| `vehicle_count` | 本条事件代表的车辆数量 |
| `avg_speed` | 本条事件对应的平均车速，单位需统一 |
| `source` | 数据来源，例如 `simulator`、`csv` |
| `created_at` | 数据写入数据库的时间 |

**重要说明：** PRD 原始字段中没有 `source_event_id`，这里将其作为幂等接入的工程建议。若数据源没有稳定事件 ID，就不能仅凭该字段保证所有重复数据都能被识别；需要进一步定义导入批次、文件行号或其他去重策略。

### 8.2 1 分钟聚合表：`traffic_agg_1m`

```sql
CREATE TABLE traffic_agg_1m (
    id BIGSERIAL PRIMARY KEY,
    intersection_id TEXT NOT NULL,
    window_start TIMESTAMPTZ NOT NULL,
    total_vehicles BIGINT NOT NULL DEFAULT 0,
    avg_speed NUMERIC(10, 2),
    congestion_index NUMERIC(10, 2),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (intersection_id, window_start)
);

CREATE INDEX idx_traffic_agg_1m_window
    ON traffic_agg_1m (window_start, intersection_id);
```

### 8.3 5 分钟聚合表：`traffic_agg_5m`

```sql
CREATE TABLE traffic_agg_5m (
    id BIGSERIAL PRIMARY KEY,
    intersection_id TEXT NOT NULL,
    window_start TIMESTAMPTZ NOT NULL,
    total_vehicles BIGINT NOT NULL DEFAULT 0,
    avg_speed NUMERIC(10, 2),
    congestion_index NUMERIC(10, 2),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (intersection_id, window_start)
);

CREATE INDEX idx_traffic_agg_5m_window
    ON traffic_agg_5m (window_start, intersection_id);
```

`UNIQUE (intersection_id, window_start)` 用于保证同一路口同一聚合窗口只有一条结果，是聚合任务幂等写入的基础之一。

### 8.4 告警表：`alerts`

```sql
CREATE TABLE alerts (
    id BIGSERIAL PRIMARY KEY,
    intersection_id TEXT NOT NULL,
    level TEXT NOT NULL,
    rule_code TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'new',
    dedup_key TEXT,
    message TEXT,
    first_triggered_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_triggered_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    acknowledged_at TIMESTAMPTZ,
    resolved_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CHECK (status IN ('new', 'acknowledged', 'resolved'))
);

CREATE INDEX idx_alerts_status_created
    ON alerts (status, created_at DESC);

CREATE INDEX idx_alerts_intersection_created
    ON alerts (intersection_id, created_at DESC);
```

说明：

- PRD 明确告警状态为“新建 → 已确认 → 已处理”。
- SQL 中使用 `new`、`acknowledged`、`resolved` 作为内部状态值，前端显示中文状态。
- `dedup_key` 是告警去重建议字段，具体生成规则需要在告警规则设计时确定。
- `first_triggered_at` 和 `last_triggered_at` 用于记录同一异常持续期间的首次与最近触发时间。

### 8.5 导入任务表：`import_jobs`

```sql
CREATE TABLE import_jobs (
    id BIGSERIAL PRIMARY KEY,
    filename TEXT NOT NULL,
    status TEXT NOT NULL,
    total_rows INT NOT NULL DEFAULT 0,
    success_rows INT NOT NULL DEFAULT 0,
    failed_rows INT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    started_at TIMESTAMPTZ,
    completed_at TIMESTAMPTZ,
    CHECK (status IN ('pending', 'running', 'succeeded', 'partially_failed', 'failed'))
);

CREATE INDEX idx_import_jobs_created
    ON import_jobs (created_at DESC);
```

建议采用异步导入任务：上传文件后先创建任务，再由后台处理；前端通过任务 ID 查询状态。若仅导入很小的演示文件，也可以同步处理，但需要明确文件大小上限和请求超时策略。

### 8.6 建议补充：导入错误明细表

管理端需要定位导入失败原因，单靠 `import_jobs` 中的失败数量无法做到逐行定位。

```sql
CREATE TABLE import_job_errors (
    id BIGSERIAL PRIMARY KEY,
    import_job_id BIGINT NOT NULL REFERENCES import_jobs(id) ON DELETE CASCADE,
    row_number INT NOT NULL,
    raw_content TEXT,
    error_message TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_import_job_errors_job
    ON import_job_errors (import_job_id, row_number);
```

### 8.7 建议补充：聚合任务运行记录表

管理端 `/operations` 需要查看聚合任务状态、耗时和失败原因，因此需要持久化任务运行记录。

```sql
CREATE TABLE aggregation_task_runs (
    id BIGSERIAL PRIMARY KEY,
    task_name TEXT NOT NULL,
    window_type TEXT NOT NULL,
    window_start TIMESTAMPTZ,
    window_end TIMESTAMPTZ,
    status TEXT NOT NULL,
    processed_rows BIGINT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    started_at TIMESTAMPTZ,
    completed_at TIMESTAMPTZ,
    error_message TEXT,
    CHECK (status IN ('pending', 'running', 'succeeded', 'failed'))
);

CREATE INDEX idx_aggregation_task_runs_started
    ON aggregation_task_runs (started_at DESC);
```

### 8.8 建议补充：告警处理历史表

如果需要在后台查看告警处理过程，而不仅是告警当前状态，建议保留操作历史。

```sql
CREATE TABLE alert_histories (
    id BIGSERIAL PRIMARY KEY,
    alert_id BIGINT NOT NULL REFERENCES alerts(id) ON DELETE CASCADE,
    from_status TEXT,
    to_status TEXT NOT NULL,
    operator TEXT,
    comment TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_alert_histories_alert
    ON alert_histories (alert_id, created_at DESC);
```

### 8.9 可选：路口基础信息表

若需要展示路口名称、所属区域、道路名称或地图坐标，可增加 `intersections` 表。当前 PRD 只要求 `intersection_id`，因此该表不是 MVP 的强制项。

### 8.10 数据库设计注意事项

1. 原始事件表与聚合表应区分保存，不能用聚合结果覆盖原始数据。
2. 聚合表需要窗口唯一约束，避免重复任务产生重复记录。
3. `event_time` 和 `window_start` 均使用 `TIMESTAMPTZ`，实际窗口按配置的业务时区计算。
4. `vehicle_count` 应使用非负约束；车速是否允许为空、为零或负数，需要结合数据源定义校验规则。
5. 指标精度、拥堵指数范围和告警等级枚举尚未确定，正式建表前应统一。

---

## 9. 指标口径与异常规则

本节区分 PRD 已明确的指标名称和仍需定义的计算方法。**指标名称已确定，不代表计算公式已经确定。**

### 9.1 第一版指标清单

| 指标 | 业务含义 | 时间粒度 / 用途 | 当前定义状态 |
|---|---|---|---|
| 每分钟车流量 | 某路口 1 分钟窗口内的车辆数量 | 1 分钟 | 需明确原始记录的计数语义 |
| 每 5 分钟车流量 | 某路口 5 分钟窗口内的车辆数量 | 5 分钟 | 需明确窗口边界 |
| 平均车速 | 指定窗口内的平均车速 | 1 分钟 / 5 分钟 | 需确认原始 `avg_speed` 的统计口径 |
| 拥堵指数 | 表征路口拥堵程度的数值 | 1 分钟 / 5 分钟或指定粒度 | 公式未定义 |
| Top 10 拥堵路口 | 按拥堵程度排序的前十个路口 | 指定查询时刻 / 时间范围 | 依赖拥堵指数口径 |

### 9.2 车流量计算

如果每条原始记录的 `vehicle_count` 表示该事件时间点或时间段对应的车辆数，则窗口车流量可按窗口内记录求和：

\[
\mathrm{total\_vehicles}(W) = \sum_{i \in W} \mathrm{vehicle\_count}_i
\]

需要先确认数据源提供的是**瞬时计数、时间段计数还是累计计数**。如果输入是累计计数，不能直接求和，需要先计算相邻记录的差值并处理计数器重置情况。

### 9.3 平均车速计算

如果每条原始记录的 `avg_speed` 表示该条记录中 `vehicle_count` 辆车的平均速度，则窗口平均车速应按车辆数加权：

\[
\mathrm{avg\_speed}(W) =
\frac{\sum_{i \in W}(\mathrm{avg\_speed}_i \times \mathrm{vehicle\_count}_i)}
{\sum_{i \in W}\mathrm{vehicle\_count}_i}
\]

当窗口总车辆数为 0 时，平均车速应返回空值或按明确的业务规则处理，不能直接除以零。

**适用前提：** 上述公式只在每条记录中的平均速度确实对应该条记录所统计车辆时成立。如果 `avg_speed` 是路段级独立采样值，或记录之间样本有重叠，则需要按数据源的真实定义重新确定聚合方法。

### 9.4 拥堵指数

[待确认] PRD 只提出“拥堵指数”，尚未给出公式。实现前必须明确：

- 输入变量：平均车速、车流量，还是其他交通指标。
- 输出范围：例如 0–100，或其他范围。
- 数值方向：数值越大是否代表越拥堵。
- 是否需要路口基准速度或道路等级等基础信息。
- 缺失值、零车流量和异常采样如何处理。
- Top 10 排行使用哪个时间窗口的拥堵指数。

在公式确认前，可以先完成字段和接口设计，但不能把临时计算公式当作正式业务口径。

### 9.5 第一版告警规则

#### 规则一：流量异常

[PRD] 当当前流量高于近 5 分钟均值阈值时触发告警。

[建议] 将规则表达为可配置条件，例如：

\[
V_{current} > \mu_{baseline} \times k
\]

其中：

- `V_current`：当前窗口车流量。
- `μ_baseline`：基准窗口内的平均车流量。
- `k`：异常倍率阈值。

[待确认] 需要明确当前窗口是 1 分钟还是 5 分钟、基准窗口是否排除当前窗口、`k` 的取值、是否要求连续多个窗口满足条件。

#### 规则二：低速持续异常

[PRD] 当前速度连续低于阈值时触发告警。

[建议] 将规则表达为：最近连续 `N` 个有效窗口的平均车速均低于阈值 `S_threshold`。

[待确认] 需要明确速度阈值、窗口粒度、连续窗口数、数据缺失时是否中断连续判断。

### 9.6 指标和告警必须共享同一口径

- 趋势页、排行榜和告警规则应读取相同定义的聚合指标。
- 同一指标不能在后端和前端各自使用不同公式计算。
- 指标公式、单位、时间窗口和空值处理规则应集中维护，并写入 README 或指标说明文档。

---

## 10. API 接口设计

### 10.1 API 设计原则

- 统一使用 `/api` 前缀。
- 请求和响应字段命名保持一致，建议 JSON 使用 camelCase。
- 列表接口支持分页和必要的筛选条件。
- 时间参数携带时区，或在接口文档中规定统一时区。
- API 只处理请求和响应，聚合、告警和导入逻辑放在业务服务层。
- 错误响应提供可理解的错误码和信息，不向客户端暴露数据库内部细节。

### 10.2 核心接口清单

以下接口保留 PRD 已给出的接口，并补充实现页面功能所需的管理接口。

| 方法 | 路径 | 用途 | 来源 |
|---|---|---|---|
| `POST` | `/api/traffic/events` | 接收单条交通事件 | PRD |
| `POST` | `/api/traffic/import` | 上传 CSV 并创建导入任务 | PRD |
| `GET` | `/api/dashboard/overview` | 获取总览指标 | PRD |
| `GET` | `/api/dashboard/trend` | 获取趋势数据 | PRD |
| `GET` | `/api/dashboard/intersections/top` | 获取拥堵路口排行 | PRD |
| `GET` | `/api/alerts` | 获取告警列表 | PRD |
| `PATCH` | `/api/alerts/:id/acknowledge` | 确认告警 | 建议补充 |
| `PATCH` | `/api/alerts/:id/resolve` | 处理告警 | PRD 中已有 resolve 思路 |
| `GET` | `/api/admin/import-jobs` | 获取导入任务列表 | PRD |
| `GET` | `/api/admin/import-jobs/:id` | 获取单个导入任务详情 | 建议补充 |
| `GET` | `/api/admin/import-jobs/:id/errors` | 获取导入错误明细 | 建议补充 |
| `GET` | `/api/admin/aggregation-runs` | 获取聚合任务运行记录 | 建议补充 |
| `GET` | `/api/admin/alerts/history` | 获取告警处理记录 | 建议补充 |

### 10.3 单条事件接入示例

请求：

```http
POST /api/traffic/events
Content-Type: application/json
```

```json
{
  "eventId": "sim-000001",
  "intersectionId": "A-101",
  "timestamp": "2026-04-01T08:30:00+08:00",
  "vehicleCount": 42,
  "avgSpeed": 18.6,
  "source": "simulator"
}
```

说明：

- 原 PRD 示例没有 `eventId`，这里补充该字段是为了支持数据源事件去重，属于工程建议。
- `timestamp` 对应数据库中的 `event_time`。
- `vehicleCount` 必须明确是区间计数还是累计计数。
- `avgSpeed` 的单位需要在接口文档中统一，例如 km/h。

### 10.4 CSV 导入接口建议

`POST /api/traffic/import` 接收 multipart/form-data 文件，服务端创建 `import_jobs` 记录并返回任务 ID。

建议响应示例：

```json
{
  "code": 0,
  "message": "导入任务已创建",
  "data": {
    "jobId": 1001,
    "status": "pending"
  }
}
```

前端随后通过 `GET /api/admin/import-jobs/:id` 轮询或刷新任务状态。

### 10.5 告警状态接口

PRD 明确告警状态为：

```text
新建 -> 已确认 -> 已处理
```

但原接口草案只列出 `PATCH /api/alerts/:id/resolve`，不足以完整表达状态流。建议补充确认接口，或统一设计为状态更新接口。本文采用两个动作接口：

- `PATCH /api/alerts/:id/acknowledge`：新建 → 已确认。
- `PATCH /api/alerts/:id/resolve`：已确认 → 已处理。

是否允许新建告警直接处理、已处理告警是否允许重新打开，需要另行确定。

### 10.6 统一响应结构建议

成功响应示例：

```json
{
  "code": 0,
  "message": "success",
  "data": {},
  "requestId": "req-xxxxxxxx"
}
```

失败响应示例：

```json
{
  "code": "VALIDATION_ERROR",
  "message": "timestamp 格式不正确",
  "data": null,
  "requestId": "req-xxxxxxxx"
}
```

`code` 建议使用稳定的业务错误码字符串，HTTP 状态码负责表达协议层结果；两者的映射规则需要在后端项目中统一约定。

### 10.7 查询参数建议

| 接口 | 建议参数 |
|---|---|
| `/api/dashboard/trend` | `startTime`、`endTime`、`interval`、`metric`、`intersectionId`（可选） |
| `/api/dashboard/intersections/top` | `limit`、`startTime`、`endTime` |
| `/api/alerts` | `page`、`pageSize`、`level`、`status`、`startTime`、`endTime` |
| `/api/admin/import-jobs` | `page`、`pageSize`、`status` |
| `/api/admin/aggregation-runs` | `page`、`pageSize`、`taskName`、`status`、`startTime`、`endTime` |

具体参数是否必填、默认值及最大查询范围，应在 API 文档中明确。

---

## 11. 后台监控与运行状态

### 11.1 业务指标

[PRD]

- 接入事件总数。
- 聚合任务成功率。
- 告警总数与处理率。
- 热点路口排行。
- 导入任务成功率。

### 11.2 技术监控指标

[PRD]

- 接入接口错误率。
- 聚合任务耗时。
- 数据库写入失败率。
- Dashboard 查询接口耗时。

### 11.3 导入任务状态

建议管理端至少展示：

- 文件名。
- 任务创建时间、开始时间和完成时间。
- 任务状态。
- 总行数、成功行数和失败行数。
- 失败明细入口。

推荐状态：`pending`、`running`、`succeeded`、`partially_failed`、`failed`。

### 11.4 聚合任务状态

建议管理端至少展示：

- 任务名称和窗口类型。
- 处理的时间窗口。
- 执行状态。
- 开始时间、结束时间和执行耗时。
- 处理数据量。
- 失败原因。

状态流与 PRD 保持一致：`pending`（待执行）→ `running`（执行中）→ `succeeded`（成功）或 `failed`（失败）。任务记录在进入待执行队列时创建，因此 `started_at` 允许为空；任务启动后再写入开始时间。

### 11.5 告警处理记录

建议至少记录：

- 告警 ID。
- 状态变更前后的值。
- 操作人（若系统具备用户身份）。
- 操作时间。
- 处理备注。

---

## 12. 关键工程约束与风险

本节为工程实现建议，目的是让 PRD 中的目标可以稳定落地。

### 12.1 聚合任务必须幂等

**问题：** 定时任务可能因为服务重启、执行失败或人工补跑而重复执行。若每次只做普通 INSERT，容易产生重复聚合记录。

**建议：**

1. 聚合表设置 `(intersection_id, window_start)` 唯一约束。
2. 使用 PostgreSQL `INSERT ... ON CONFLICT ... DO UPDATE` 写入聚合结果。
3. 尽量从原始事件重新计算目标窗口，再覆盖该窗口的聚合值。
4. 对迟到数据设置可重算的历史窗口范围。
5. 记录每次聚合执行的状态和结果。

仅有 UPSERT 还不够：如果采用“在旧聚合值上累加”的方式，重跑仍可能重复累计。更稳妥的 MVP 方案是按目标窗口从原始表重新计算，再 UPSERT。

### 12.2 明确时间窗口语义

建议统一采用左闭右开窗口：

\[
[window\_start,\ window\_end)
\]

例如 08:30 的 1 分钟窗口表示 `[08:30:00, 08:31:00)`。

必须明确：

- 数据库使用 `TIMESTAMPTZ` 保存绝对时间点。
- 聚合窗口使用哪个业务时区计算，建议通过 IANA 时区配置。
- 1 分钟和 5 分钟窗口的边界如何对齐。
- 定时任务在窗口结束后延迟多久执行。
- 迟到数据是否触发历史窗口重算，以及重算多久以内的窗口。

### 12.3 平均车速不能无条件简单平均

如果每条记录的平均车速对应的车辆数量不同，直接对各条 `avg_speed` 做算术平均会让不同样本量的记录拥有相同权重。

在数据语义满足前提时，应使用车辆数加权平均。若数据源的 `avg_speed` 并非对应当前记录中的车辆集合，则必须重新定义算法，不能机械套用加权公式。

### 12.4 告警需要去重和持续性判断

**问题：** 如果同一异常在每次任务执行时都创建新告警，告警列表可能迅速膨胀。

**建议：**

- 定义告警去重键，例如路口、规则和异常事件区间的组合。
- 同一异常持续期间更新最近触发时间，而不是无限创建新告警。
- 规则恢复后允许同一规则在下一次异常时创建新告警。
- 低速规则应支持连续窗口判断。
- 保存确认和处理历史。

去重键的具体组成取决于告警业务定义，不能只用 `intersection_id + rule_code` 永久唯一，否则同一路口后续发生的新异常可能无法生成新告警。

### 12.5 CSV 导入必须能够定位错误

建议：

- 校验文件类型、大小、编码和表头。
- 逐行校验必填字段、时间格式和数值范围。
- 记录失败行号、原始行内容和错误原因。
- 区分文件级错误和行级错误。
- 统计总行数、成功行数和失败行数。
- 大文件采用流式读取和分批写入，避免一次性将所有行加载到内存。
- 规定部分成功时是否保留成功行，或整批回滚；该策略需要明确。

### 12.6 数据唯一性与重复接入

单条事件 API 和 CSV 导入都可能重复提交。建议优先使用数据源事件 ID；对于 CSV，可根据导入批次 ID 和文件行号追踪记录。若没有可靠唯一标识，应明确系统不保证自动识别所有语义重复事件。

### 12.7 数据库索引

建议根据查询模式建立并验证索引：

| 表 | 推荐索引方向 | 对应查询 |
|---|---|---|
| `raw_traffic_events` | `(intersection_id, event_time)`、`event_time` | 路口时间范围查询、窗口聚合 |
| `traffic_agg_1m` | `(window_start, intersection_id)` | 趋势查询、时间窗口查询 |
| `traffic_agg_5m` | `(window_start, intersection_id)` | 趋势查询、排行查询 |
| `alerts` | `(status, created_at)`、`(intersection_id, created_at)` | 告警列表和路口告警查询 |
| `import_jobs` | `(created_at)` | 导入任务列表 |
| `aggregation_task_runs` | `(started_at)` | 任务运行记录列表 |

索引应结合实际 SQL、数据量和 `EXPLAIN ANALYZE` 结果调整，不建议无差别增加索引。

### 12.8 API、调度器与业务逻辑分层

- API 层不直接编写复杂 SQL 聚合逻辑。
- Cron 只负责触发任务，不负责承载聚合规则。
- 聚合服务负责从原始数据计算目标窗口并写入聚合表。
- 告警服务基于统一的聚合结果执行规则。
- Dashboard API 只负责查询和组装响应。

---

## 13. 非功能要求

| 要求 | 具体含义 | 验收方式建议 |
|---|---|---|
| 聚合幂等 | 同一窗口重复执行，结果不重复、不累加错误 | 对同一窗口连续执行两次并比较结果 |
| API 一致性 | 响应结构、状态码和错误格式统一 | 检查成功、参数错误和服务错误响应 |
| 导入可追踪 | 失败数据能够定位到文件行和原因 | 导入包含错误数据的 CSV 并检查错误明细 |
| 查询性能 | 看板接口在目标数据量下响应可接受 | 使用约定数据量进行接口测试 |
| 运行可观测 | 能查看任务状态、耗时和失败原因 | 人为制造任务失败并检查后台记录 |
| 数据正确性 | 原始事件、聚合结果和 Dashboard 指标一致 | 使用可手算的小样本进行对账 |

[待确认] 当前 PRD 没有提供具体性能数值。建议后续补充：数据规模、CSV 文件大小上限、导入速度目标、接口 P95 响应时间和并发访问量。未确定之前，不应自行声称系统达到某个性能指标。

---

## 14. 开发计划与阶段验收

按“先打通数据链路，再完善展示层”的顺序推进。

### 阶段一：Go API 骨架与数据库

**开发任务：**

- 初始化 Go 项目并接入 Gin。
- 配置 PostgreSQL 连接。
- 建立数据库迁移机制。
- 创建原始事件、聚合、告警和导入任务等核心表。
- 统一 API 响应、错误处理和日志。

**阶段验收：** 服务能够启动；数据库连接正常；迁移脚本可以创建核心表。

### 阶段二：交通事件接入

**开发任务：**

- 实现 `POST /api/traffic/events`。
- 完成请求参数和业务校验。
- 写入原始交通事件表。
- 准备模拟数据生成器。
- 明确重复提交的处理方式。

**阶段验收：** 通过 API 或模拟器写入数据后，可以在数据库中查询到正确记录；异常参数能够得到明确错误响应。

### 阶段三：CSV 导入

**开发任务：**

- 实现 CSV 上传。
- 校验表头和每行数据。
- 创建导入任务。
- 分批写入有效数据。
- 保存失败行和错误原因。

**阶段验收：** 可以导入合法 CSV；非法数据能够定位；任务统计数量准确。

### 阶段四：定时聚合任务

**开发任务：**

- 实现 1 分钟聚合。
- 实现 5 分钟聚合。
- 计算车流量和平均车速。
- 确认并实现拥堵指数公式。
- 接入 `robfig/cron`。
- 实现窗口幂等写入和任务运行记录。

**阶段验收：** 原始事件可以正确生成聚合指标；同一窗口重复执行结果稳定；迟到数据处理策略符合约定。

### 阶段五：异常检测与告警

**开发任务：**

- 实现流量异常规则。
- 实现低速持续异常规则。
- 实现告警生成与去重。
- 实现告警确认和处理状态流转。
- 保存告警操作历史。

**阶段验收：** 构造符合条件的数据后能够触发告警；重复执行不会产生无控制的重复告警；告警可以完成确认和处理。

### 阶段六：Dashboard API

**开发任务：**

- 实现总览接口。
- 实现趋势接口。
- 实现 Top 路口接口。
- 实现告警列表接口。
- 实现筛选、分页和时间范围查询。

**阶段验收：** 前端所需的核心数据均可通过 API 获取，接口返回值与数据库计算结果一致。

### 阶段七：前端六个页面

**开发任务：**

- 分析看板：总览、趋势、路口排行、告警。
- 管理后台：数据导入、任务与告警管理。
- 完成图表、筛选器、表格和状态反馈。
- 完成前后端联调。

**阶段验收：** 六个页面均可正常访问；关键数据来自后端 API；页面状态与后端任务和告警状态一致。

### 阶段八：联调、部署与演示

**开发任务：**

- 使用 Docker Compose 部署后端和 PostgreSQL。
- 配置前端构建和 Nginx（如部署架构需要）。
- 准备可重复生成的模拟数据。
- 验证完整数据链路。
- 整理 README、截图和演示视频。

**阶段验收：** 能够从数据导入开始，完整演示接入、聚合、异常告警、看板展示和告警处理流程。

---

## 15. 最终交付物

[PRD]

1. **线上演示链接：** 能够访问分析看板和管理后台。
2. **源码仓库：** 包含 Go 后端、前端源码、数据库迁移脚本和 README。
3. **PRD 文档：** 记录产品范围、指标口径、页面和接口定义。
4. **核心页面截图：** 展示总览、趋势、排行、告警和管理页面。
5. **60 秒演示视频：** 展示从数据导入到分析结果和告警处理的主要流程。

### 15.1 README 建议内容

- 项目介绍和功能列表。
- 技术栈。
- 项目目录结构。
- 环境要求。
- 数据库初始化方式。
- 后端启动方式。
- 前端启动方式。
- 模拟数据生成和 CSV 导入方式。
- API 文档入口。
- Docker 部署方式。
- 演示地址和必要的访问说明。

---

## 16. 待确认事项

下表汇总了当前 PRD 尚未给出明确答案、但会影响实现的事项。

| 优先级 | 待确认事项 | 当前问题 | 建议处理方式 |
|---|---|---|---|
| 高 | `vehicle_count` 的数据语义 | 是瞬时计数、区间计数还是累计计数 | 先确认数据源字段定义，再决定聚合算法 |
| 高 | `avg_speed` 的统计口径与单位 | 平均车速对应哪些车辆，单位是否为 km/h | 在数据字典和 API 文档中统一 |
| 高 | 拥堵指数公式 | 输入、范围和数值方向均未定义 | 明确公式后再实现排行榜和告警依赖 |
| 高 | 流量异常阈值 | 基准窗口、倍率和连续触发条件未定义 | 定义窗口、基准值和阈值参数 |
| 高 | 低速持续阈值 | 速度阈值和连续窗口数量未定义 | 定义阈值、粒度和连续窗口数 |
| 高 | 时间窗口与时区 | 窗口边界、业务时区和迟到数据处理未定义 | 统一时区、窗口边界及重算范围 |
| 高 | 事件去重 | 原始请求没有事件唯一 ID | 增加事件 ID，或定义其他去重策略 |
| 中 | CSV 是否作为主要演示入口 | PRD 允许 CSV 或模拟入口，主入口未确定 | 建议两者均支持，演示以 CSV 为主、模拟器辅助 |
| 中 | CSV 部分失败策略 | 有效行是否保留、失败行如何处理未定义 | 建议允许部分成功并保留错误明细，最终由产品确认 |
| 中 | 告警阈值是否可配置 | 是否需要后台配置尚未确定 | MVP 可先从配置文件读取，后续再做配置页面 |
| 中 | 告警状态规则 | 是否允许跳过确认、重新打开未定义 | 明确状态迁移规则和接口行为 |
| 中 | 地图视图 | 是否需要地图尚未确认 | MVP 暂不引入复杂 GIS，可先使用路口排行 |
| 中 | 图表库 | ECharts 与 AntV 尚未二选一 | 第一版建议 ECharts |
| 中 | 管理端认证 | 是否登录、如何保护管理入口未定义 | 至少明确演示环境的访问保护方式 |
| 中 | 性能验收指标 | 数据规模、P95、导入上限未定义 | 根据演示数据规模确定量化目标 |

### 16.1 建议优先确认的五项

正式开始聚合和告警开发前，优先确定：

1. `vehicle_count` 到底表示什么。
2. `avg_speed` 的单位和样本范围。
3. 拥堵指数如何计算。
4. 两条告警规则的阈值和连续窗口条件。
5. 时间窗口、时区及迟到数据处理策略。

这些内容直接决定后端算法和 Dashboard 数据口径，不能留到前端联调阶段再临时决定。

---

## 17. 项目实施原则

后续设计和开发统一遵循以下原则：

1. **以 PRD 为需求基准。** 不随意增加超出 MVP 的功能。
2. **以完整业务链路为核心。** 不只完成接口或页面，还要保证数据接入、聚合、告警和展示能够贯通。
3. **明确区分需求与建议。** PRD 已明确的内容、工程建议和待确认事项分别管理。
4. **以数据口径为先。** 先确定数据字段语义、指标公式和时间窗口，再实现聚合与告警。
5. **以工程可维护性为标准。** 做好模块划分、错误处理、日志、数据库约束和任务记录。
6. **以可演示性为目标。** 通过 CSV 或模拟数据，能够直观展示完整分析链路。
7. **以实际完成情况为准。** 需求设计、开发中功能和已验收功能必须明确区分。

### 项目最终目标

交付一个可以实际运行的 Go 交通数据分析与可视化平台，形成以下闭环：

```text
交通数据接入
    ↓
原始数据存储
    ↓
1 分钟 / 5 分钟窗口聚合
    ↓
异常检测与告警
    ↓
Dashboard API
    ↓
总览、趋势、路口排行和告警可视化
    ↓
管理员导入数据、监控任务并处理告警
```

这条端到端链路是第一版项目的核心验收标准。

---

## 附录 A：建议的项目目录结构

以下仅为代码组织建议，可根据实际开发习惯调整。

```text
traffic-platform/
├── cmd/
│   └── server/
│       └── main.go
├── configs/
│   └── config.yaml
├── internal/
│   ├── handler/
│   │   ├── traffic_handler.go
│   │   ├── dashboard_handler.go
│   │   ├── alert_handler.go
│   │   └── admin_handler.go
│   ├── service/
│   │   ├── ingest/
│   │   ├── aggregation/
│   │   ├── alerts/
│   │   ├── dashboard/
│   │   └── imports/
│   ├── repository/
│   ├── model/
│   ├── scheduler/
│   └── middleware/
├── migrations/
├── scripts/
│   └── generate_demo_data.go
├── web/
│   ├── dashboard/
│   └── admin/
├── deployments/
│   ├── docker-compose.yml
│   └── nginx/
├── docs/
│   ├── PRD.md
│   └── API.md
├── .env.example
├── go.mod
└── README.md
```

## 附录 B：第一版功能验收清单

- [ ] Go 服务可以正常启动。
- [ ] PostgreSQL 初始化和迁移正常。
- [ ] 单条交通事件可以接入并落库。
- [ ] 重复事件的处理策略已实现并验证。
- [ ] CSV 可以上传、解析和导入。
- [ ] 导入任务能够展示总数、成功数和失败数。
- [ ] 导入失败可以定位到具体行和原因。
- [ ] 1 分钟聚合结果正确。
- [ ] 5 分钟聚合结果正确。
- [ ] 聚合任务重复执行结果稳定。
- [ ] 拥堵指数公式已经确认并实现。
- [ ] 流量异常规则能够触发告警。
- [ ] 低速持续异常规则能够触发告警。
- [ ] 告警可以确认和处理。
- [ ] 告警重复触发不会造成无控制的重复记录。
- [ ] 总览、趋势和路口排行 API 返回正确数据。
- [ ] 告警 API 支持筛选和状态查询。
- [ ] 分析看板四个页面完成联调。
- [ ] 管理后台两个页面完成联调。
- [ ] 聚合任务状态和告警处理记录可查询。
- [ ] Docker 部署和演示流程验证通过。

