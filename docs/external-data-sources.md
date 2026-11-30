# 外部交通数据源

当前后端把外部数据分成两类，避免把摄像头图片误写成交通指标：

## data.gov.sg 摄像头源

`backend/internal/source` 提供 `CameraClient`，读取公开的
`https://api.data.gov.sg/v1/transport/traffic-images` 接口，返回：

- `cameraId`
- 图片 URL
- 摄像头经纬度
- 摄像头时间戳
- 图片宽高和 MD5（接口提供时）

该接口没有车辆数量、平均速度、路口 ID 或拥堵指数。因此适配器只返回
`CameraSnapshot`，不会生成 `model.Event`，也不会写入交通事件表。页面接入后应把它展示为“摄像头源状态/最新画面”，而不是指标数据源。

配置变量：

```env
TRAFFIC_CAMERA_SOURCE_URL=https://api.data.gov.sg/v1/transport/traffic-images
TRAFFIC_CAMERA_API_KEY=
TRAFFIC_CAMERA_SOURCE_NAME=data-gov-sg-camera
TRAFFIC_CAMERA_SOURCE_TIMEOUT=10s
```

URL 和 API key 都可在测试或代理环境中覆盖。请求会带 `Accept: application/json`，配置 key 时额外带 `X-API-Key`。调用方安排轮询周期并调用 `CameraClient.Sync`；`Status()` 返回最近成功/尝试时间、错误信息和 `RecordsObserved`，`Snapshot()` 返回最后一次成功抓取的记录。抓取失败时保留旧快照并设置 `healthy=false`，页面必须同时展示抓取状态与数据时间。摄像头记录不应加入 `DataSourceSummary.EventCount`。

## 交通指标源

只有同时提供 `intersection_id`、事件时间、车辆数和平均速度的外部源，才能转换为 `model.Event` 并进入当前看板的聚合链路。速度带等道路级数据还需要先配置道路/摄像头到内部路口的映射，不能直接套用 `A-101` 等演示路口编号。

因此在没有真实指标源或必要 API key 时，生产环境应设置 `DEMO_DATA=false`，页面明确显示暂无真实指标数据；data.gov.sg 摄像头源的健康状态不能替代交通指标接入。

## 芬兰 Digitraffic TMS（已验证公开实时源）

### 同源道路摄像头（weathercam）

Digitraffic 同时提供道路摄像头站点目录和最新观测。平台将其接入为独立的 `digitraffic-weathercam` 来源，并通过 `/api/traffic/weathercams` 提供给监控页面。画面是约每 10 分钟更新的图片快照，不是连续视频；画面只用于现场核验，不会产生车辆数、速度或拥堵事件。

```text
GET https://tie.digitraffic.fi/api/weathercam/v1/stations
GET https://tie.digitraffic.fi/api/weathercam/v1/stations/data
GET https://weathercam.digitraffic.fi/{presetId}.jpg
```

生产环境启用：

```env
DIGITRAFFIC_WEATHERCAM_ENABLED=true
DIGITRAFFIC_WEATHERCAM_INTERVAL=5m
```

页面会显示画面观测时间、采集状态、坐标和来源健康状态，并将其与 TMS 指标来源分开标注。数据来源和许可仍按 Fintraffic / digitraffic.fi 的 CC BY 4.0 要求署名。

### 图片快照是否能组成视频

可以把连续取得的 JPEG 快照编码成延迟的图片序列视频，但它不会产生上游没有提供的中间运动细节。当前 weathercam 约每 5–10 分钟才产生新画面，因此编码结果的有效帧率最多也是每 5–10 分钟一帧；FFmpeg 只能在两张新图之间重复显示上一帧。适合的产品形态是“延迟回放”或“状态变化记录”，不应标成实时视频。平台现在支持按监控点启用有界回放缓存：用户打开 WebSocket 画面后，服务端去重保存有限 JPEG；`GET /api/traffic/weathercams/replay` 会在缓存至少有两张新快照且服务端安装 FFmpeg 时按需生成 MP4。缓存默认最多保留 60 张或 30 分钟，并会自动淘汰旧帧。

在线监控页面采用 WebSocket 推送当前选中监控点的最新 JPEG 快照。收到新图后直接覆盖旧图，并释放旧的浏览器对象 URL；服务端只为实际查看的监控点保存有限帧缓存，不为所有摄像头保存无限历史。

Digitraffic 的道路交通开放 API 已通过真实请求验证，能够同时提供监测点位置、近 5 分钟平均速度和车辆通过率。它比摄像头元数据更接近当前看板需要的交通指标。

### 已验证接口

```text
GET https://tie.digitraffic.fi/api/tms/v1/stations
GET https://tie.digitraffic.fi/api/tms/v1/stations/data
GET https://tie.digitraffic.fi/api/tms/v1/stations/{id}
GET https://tie.digitraffic.fi/api/tms/v1/stations/{id}/data
```

请求应带应用标识头（不要放个人信息）：

```http
Digitraffic-User: traffic-platform-source-research
Accept-Encoding: gzip
```

路线 1 当前首批生产配置覆盖 12 个交通指标区域：Lapinjärvi 的 `23014`、`23015`，Vantaa 的 `23007`、`23008`，Helsinki 的 `23011`、`23131`，以及 Espoo `20002`、Tampere `23435`、Turku `23237`、Kuopio `23825`、Jyväskylä `23901`、Rovaniemi `21404`、Lappeenranta `23533`、Porvoo `23184`、Kouvola `23503`。适配器按站点实时响应选择完整的固定方向流量/速度组合：优先使用 5 分钟窗口，站点没有完整 5 分钟组合时回退到 60 分钟窗口。每个站点的两个方向分别注册为道路监测实体。摄像头行政区不合并到交通指标区域；监控页有自己的摄像头区域筛选。

```json
{
  "5016": {"name": "OHITUKSET_5MIN_KIINTEA_SUUNTA1", "unit": "kpl/h", "value": 180},
  "5019": {"name": "OHITUKSET_5MIN_KIINTEA_SUUNTA2", "unit": "kpl/h", "value": 60},
  "5022": {"name": "KESKINOPEUS_5MIN_KIINTEA_SUUNTA1", "unit": "km/h", "value": 82},
  "5025": {"name": "KESKINOPEUS_5MIN_KIINTEA_SUUNTA2", "unit": "km/h", "value": 86}
}
```

### 关键语义

- 固定窗口流量传感器的单位是 `kpl/h`，表示小时流率。产品显示的窗口车辆数按 `kpl/h × 窗口小时数` 换算并取整：5 分钟窗口相当于除以 12，60 分钟窗口保持原值。
- 固定窗口速度传感器的单位是 `km/h`，必须与同方向流量传感器使用相同的窗口起止时间。
- 持久化事件保存 `windowSeconds` 和 `measurementKind`，分别记录原生窗口时长及实时流率换算（`rate`）或逐车历史计数（`raw`）。历史数据覆盖同一站点方向、同一小时时，查询采用逐车历史并排除重叠的小时流率记录；原始记录仍保存用于追溯。
- 趋势粒度不小于所选数据的原生窗口，不把完整小时车流放进 5 分钟或 30 分钟桶。运行总览在混合窗口时统一换算为小时流率，区域或监测点只有一种窗口时使用其原生窗口。
- API 文档说明实时接口缓存约 1 分钟；官方提供 WebSocket 订阅实时数据。
- 监测点是道路级、方向级，不是城市路口。当前应用将六个生产站点的 `direction 1/2` 注册为十二个道路监测实体，并在页面显示行政区域、方向和来源；不能把它们套成 `A-101` 等演示路口。
- `stations/{id}` 的 `collectionStatus` 必须为 `GATHERING` 才可视为正在采集；同时记录 `dataUpdatedTime` 和每个传感器的 `measuredTime`。

### 历史数据

官方提供 TMS 历史报告和原始 CSV。原始文件按“一个监测点、一天”提供：

```text
https://tie.digitraffic.fi/api/tms/v1/history/raw/lamraw_[tmsNumber]_[yearShort]_[ordinalDay].csv
```

文件按分号分隔，包含时间、方向、车道、车型、速度和 `faulty` 标记。只保留 `faulty=0` 的记录后，可以按 5 分钟窗口真实聚合车辆数和平均速度。官方说明历史流量与速度会经过日终检查，昨天的数据通常在当地 8–9 点更新。

### 访问限制和署名

- 不需要 API Key；服务要求合理请求频率。未带 `Digitraffic-User` 时通用限制为每 IP 每分钟 60 次，带标识头可获得更高限制；接口内容通常缓存 1 分钟。
- Fintraffic 开放数据采用 Creative Commons 4.0 BY。发布或部署时要保留来源、许可证链接，并说明转换；建议页面和 README 显示：`Source: Fintraffic / digitraffic.fi, license CC 4.0 BY`。

项目已保存可复核的真实响应和官方资料：

- `docs/data-source-research/digitraffic-stations.json`
- `docs/data-source-research/digitraffic-stations-data.json`
- `docs/data-source-research/digitraffic-lapinjarvi-station-23014.json`
- `docs/data-source-research/digitraffic-lapinjarvi-station-23014-data.json`
- `docs/data-source-research/digitraffic-lapinjarvi-station-23015-data.json`
- `docs/data-source-research/digitraffic-lapinjarvi-14-2026-11-26.csv`
- `docs/data-source-research/digitraffic-lapinjarvi-15-2026-11-26.csv`
- `docs/data-source-research/digitraffic-road-docs.txt`
- `docs/data-source-research/digitraffic-tms-docs.txt`
- `docs/data-source-research/digitraffic-instructions.html`
- `docs/data-source-research/digitraffic-terms.txt`

这些响应是接入适配器的依据，不代表已经写入本项目数据库。当前生产配置的第一批多区域站点为 `23014,23015,23007,23008,23011,23131,23435,23237,23825,23901,20002,21404,23533,23184,23503`；不完整的传感器组合会使对应站点同步失败，不会伪造指标。
