# 芬兰 Digitraffic TMS 数据源研究

研究日期：2026-11-27（Asia/Shanghai）

## 结论

Digitraffic TMS 是当前候选中最接近本项目指标模型的公开实时源：同一类道路监测点提供经纬度、方向、平均速度和车辆通过率，并提供历史原始 CSV。它不是路口级源，也不提供本项目现有 `A-101` 等演示路口 ID；平台按站点实际可用的固定传感器组合注册道路监测实体。

## 真实请求证据

使用 `Digitraffic-User` 请求头调用：

```text
https://tie.digitraffic.fi/api/tms/v1/stations
https://tie.digitraffic.fi/api/tms/v1/stations/data
https://tie.digitraffic.fi/api/tms/v1/stations/23014\nhttps://tie.digitraffic.fi/api/tms/v1/stations/23015
https://tie.digitraffic.fi/api/tms/v1/stations/23014\nhttps://tie.digitraffic.fi/api/tms/v1/stations/23015/data
```

已验证并纳入第一批实时范围的站点包括：Lapinjärvi 的 `23014`、`23015`，Vantaa 的 `23007`、`23008`，以及 Helsinki 的 `23011`、`23131`。每站两个方向；Lapinjärvi 使用固定 5 分钟方向组合，其他站点当前使用完整固定 60 分钟方向组合：

- 名称：`vt6_Lapinjärvi_Kimonkylä` / `vt6_Lapinjärvi`
- 行政区域：Lapinjärvi
- 坐标：`26.302983, 60.699375` / `26.173444, 60.615872`
- 道路：101；`collectionStatus=GATHERING`
- `collectionInterval=300` 秒
- `dataUpdatedTime` 与传感器 `measuredTime` 会单独返回

本次响应中的交通指标：

| 传感器 | 语义 | 单位 |
| --- | --- | --- |
| 5016 / 5019 | 过去 5 分钟车辆通过率，按小时折算，方向 1 / 2 | `kpl/h` |
| 5022 / 5025 | 过去 5 分钟平均速度，方向 1 / 2 | `km/h` |

例如保存的真实返回中，23014/23015 的方向 1 / 2 分别提供 `kpl/h` 流率和 `km/h` 平均速度；原始响应见项目研究证据目录。

## 时间窗与聚合注意事项

官方 TMS 文档区分：

- `LIUKUVA`：最近 n 分钟的滑动窗口。
- `KIINTEA`：固定 n 分钟窗口。

`5016/5019` 是固定 5 分钟流率，值表示“如果过去 5 分钟速率持续一小时，会通过多少车辆”。它不是该 5 分钟的整数计数。估算 5 分钟车辆数时可除以 12，但重复读取同一固定窗口不得重复计数。

`5022/5025` 是同一固定 5 分钟窗口的平均速度。当前实时接口通常约 1 分钟缓存一次，服务端每分钟检查并以窗口 ID 幂等保存。

部分 Helsinki/Vantaa 站点没有可配对的 5 分钟方向速度单位，平台不会把车道级流量或 `***` 单位传感器冒充为方向指标，而是回退到完整的固定 60 分钟方向组合（例如 `5054/5055` 流量和 `5056/5057` 速度）。60 分钟窗口的车辆数按 `kpl/h × 1` 计算；过期容忍度按“窗口时长 + 10 分钟”计算。

## 选择范围

`stations` 返回数百个 GeoJSON 监测点；当前第一批选择上述 6 个站点，以同时覆盖多个真实行政区域。后续站点必须先验证 `GATHERING` 状态以及两方向完整的固定流量/速度配对，再加入生产配置。

## 历史完整度

官方 TMS 文档说明：流量历史可追溯至 2010 年，速度历史可追溯至更晚年份；原始 CSV 文件自 2021 年 12 月起提供。CSV 按监测点和日期拆分，包含每辆车的时间、方向、车道、车型、速度和 `faulty` 标志，可重新聚合真实 5 分钟窗口。官方还说明日终会检查并修正流量，平均速度基于设备实际检测，修正后两者可能存在差异。

## 许可与访问

- 不需要 API Key。
- 官方要求使用 `Digitraffic-User` 标识应用；未带该头的通用限制为每 IP 每分钟 60 次，带标识头可获得更高限制。
- 数据采用 Creative Commons 4.0 BY。发布时需保留来源、许可证链接并说明修改或转换。

推荐署名：`Source: Fintraffic / digitraffic.fi, license CC 4.0 BY`。

## 边界

这项研究验证了公开接口、字段语义、历史下载方式和许可要求；当前线上已经接入并写入 SQLite。产品仍需保留以下边界：

1. 产品实体是道路监测点方向，不是城市路口。
2. `kpl/h` 原值展示，窗口车数按实际窗口时长换算；5 分钟窗口除以 12，60 分钟窗口乘以 1。
3. 历史 CSV 当前仍按 5 分钟窗口聚合；趋势粒度至少为所选数据的原生粒度。原始事件保留窗口时长和测量类型，历史回填覆盖同站点方向、同一小时时，统计只采用历史观测，排除重叠流率记录。
4. 历史 CSV 次日发布；没有记录的五分钟窗口不补零。
5. 页面保留 Fintraffic / digitraffic.fi 与 CC BY 4.0 署名。



真实证据：digitraffic-lapinjarvi-14-2026-11-26.csv、digitraffic-lapinjarvi-15-2026-11-26.csv。历史CSV适配器已按样本验证，次日发布的历史数据不补空窗。
