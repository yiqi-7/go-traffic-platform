# 部署与回滚

本文档记录 Go 交通平台的目标部署结构、上线步骤和验收口径。服务器上的真实状态必须以 SSH 检查、Nginx 检查及公开健康接口为准；本地构建成功或截图存在，不等于线上已更新。

## 目标环境

| 项目 | 值 |
| --- | --- |
| 主机 | `43.172.91.67`（腾讯云新加坡） |
| 系统 | Ubuntu |
| 登录用户 | `ubuntu` |
| SSH | 端口 `22`，备用 `2222`；仅密钥登录 |
| 公网域名 | `https://key123456.online/` |
| 应用目录 | `/opt/go-traffic-platform` |
| 状态文件 | `/var/lib/go-traffic-platform/state.db` |
| 前端静态目录 | `/var/www/traffic-platform` |
| 本机监听 | `127.0.0.1:8081` |

服务器还承载 Sub2API 等无关服务。部署只更新本项目自己的 systemd 单元、静态目录、状态目录和 Nginx 站点，不删除或重启无关服务。

## 本地产物

启用演示数据构建 Linux 二进制：

```powershell
cd F:\VibeCoding指导\Go交通平台\backend
$env:CGO_ENABLED = '0'
$env:GOOS = 'linux'
$env:GOARCH = 'amd64'
go build -trimpath -ldflags="-s -w" -o ..\deploy\build\traffic-platform-server-linux ./cmd/server

cd ..\frontend
npm ci
npm run build
```

发布产物：

- `deploy/build/traffic-platform-server-linux`
- `frontend/dist/`
- `deploy/go-traffic-platform.service`
- `deploy/nginx-traffic-platform.conf`
- `deploy/nginx-cloudflare-origin-guard.conf`

## 服务配置

systemd 模板已设置：

- `LISTEN_ADDR=127.0.0.1:8081`
- `STATE_PATH=/var/lib/go-traffic-platform/state.db`
- `DEMO_DATA=true`
- `NoNewPrivileges=true`、`PrivateTmp=true`、`ProtectSystem=strict`、`ProtectHome=true`

若接入正式传感器，连接服务时改为 `DEMO_DATA=false`。演示模式下，所有合成记录使用 `simulator` 来源，页面明确标记“演示数据”；停止合成后，真实模式零事件页面显示“等待数据接入”。

## 上线步骤

以下命令在确认 SSH 可连接后执行。先备份当前应用和状态库：

```bash
sudo install -d -m 0755 /opt/go-traffic-platform /var/www/traffic-platform
sudo install -d -m 0750 /var/lib/go-traffic-platform
sudo cp -a /opt/go-traffic-platform/server /opt/go-traffic-platform/server.$(date +%Y%m%d%H%M%S).bak 2>/dev/null || true
sudo sqlite3 /var/lib/go-traffic-platform/state.db ".backup '/var/lib/go-traffic-platform/state.db.$(date +%Y%m%d%H%M%S).bak'" 2>/dev/null || true
```

上传新二进制和前端构建。下面的本地命令使用用户提供的密钥路径：

```powershell
$key = 'C:\Users\23678\.ssh\sub2api_new.pem'
scp -i $key -P 22 .\deploy\build\traffic-platform-server-linux ubuntu@43.172.91.67:/tmp/traffic-platform-server
scp -i $key -P 22 -r .\frontend\dist\* ubuntu@43.172.91.67:/tmp/traffic-platform-dist
```

在服务器安装并切换版本：

```bash
sudo install -m 0755 /tmp/traffic-platform-server /opt/go-traffic-platform/server
sudo rsync -a --delete /tmp/traffic-platform-dist/ /var/www/traffic-platform/
sudo install -m 0644 /tmp/go-traffic-platform.service /etc/systemd/system/go-traffic-platform.service
sudo systemctl daemon-reload
sudo systemctl enable --now go-traffic-platform
sudo systemctl restart go-traffic-platform
sudo systemctl is-active go-traffic-platform
curl -fsS http://127.0.0.1:8081/api/health
```

Nginx 配置需先备份，再替换当前占用域名的 AirResume 站点；不要删除 Sub2API 的独立站点或服务：

```bash
sudo nginx -T > /tmp/nginx-before-traffic-$(date +%Y%m%d%H%M%S).txt
sudo install -m 0644 nginx-cloudflare-origin-guard.conf /etc/nginx/cloudflare-real-ip.conf
sudo install -m 0644 nginx-traffic-platform.conf /etc/nginx/sites-available/key123456.online.conf
sudo ln -sfn /etc/nginx/sites-available/key123456.online.conf /etc/nginx/sites-enabled/key123456.online.conf
sudo nginx -t
sudo systemctl reload nginx
```

如果证书未覆盖 `key123456.online`，先确认现有 Cloudflare 源站证书或 Let's Encrypt 证书路径，再 dry-run 续期；证书路径不一致时不要猜测。

## 验收

上线后必须同时满足：

```powershell
curl.exe -fsS https://key123456.online/api/health
curl.exe -fsS https://key123456.online/api/admin/data-status
```

- 健康接口 `data.version` 为 `v1.0.0`；`data.status` 为 `ok`。
- 首页、`/dashboard`、`/alerts`、`/imports`、`/operations` 返回 `200` 且加载新前端。
- 数据状态明确显示存储类型、数据源和演示标记。
- 浏览器实际访问公开域名，页面与 API 均正常。
- `systemctl status go-traffic-platform --no-pager` 无失败。
- `nginx -t` 成功，Sub2API 的 systemd 单元、端口和既有健康检查仍正常。

本地截图不能替代以上线上验收；线上 URL 也不应与本地截图混称为“已部署”。

## 回滚

1. `sudo systemctl stop go-traffic-platform`。
2. 从 `/var/backups/traffic-platform/<备份时间>/opt-go-traffic-platform/server` 恢复上一版二进制。
3. 从同目录的 `www-traffic-platform/` 恢复旧前端；共享 Nginx 配置使用 `nginx-before.txt` 和对应旧站点文件核对。
4. 仅在本次确实修改 Nginx 时，恢复对应站点配置备份并 `sudo nginx -t && sudo systemctl reload nginx`。
5. 恢复状态库备份前先停止服务；恢复后用 `/api/health` 和核心页面验收。
6. 不停止或修改 Sub2API，除非本次故障明确由共享 Nginx 配置引起，并先保存 `nginx -T` 输出。

## 当前部署状态

### 2026-11-30 路线 1 多区域交通指标扩展

- 发布提交：`69c350e`。
- 服务器备份：`/var/backups/traffic-platform/route1-20261130-090612`。
- Linux 二进制 SHA-256：`0167ac8a10588344a952caabb1003d04b9ef766a4a843284f1ba895b995af288`。
- 本次扩展基于已验证的 Fintraffic / Digitraffic TMS 站点，将生产范围从 6 个站点、3 个指标区域扩展到 15 个站点、12 个指标区域、30 个方向观测。
- 新增区域：Espoo、Tampere、Turku、Kuopio、Jyväskylä、Rovaniemi、Lappeenranta、Porvoo、Kouvola；保留 Helsinki、Vantaa、Lapinjärvi。
- 所有新增站点均通过 `GATHERING` 状态、完整双向固定流量/速度窗口和实时新鲜度校验；当前新增站点使用 60 分钟原生窗口，Lapinjärvi 继续优先使用 5 分钟窗口。
- 摄像头目录与交通指标目录保持独立。监控画面可覆盖更多行政区，但只有 TMS 指标站点才会进入顶部“指标区域”筛选；监控页的“摄像头区域”单独筛选，不再被顶部指标区域联动清空。
- 官方 TMS 目录当前约 520 个站点（507 个 `GATHERING`），暂不直接启用全部候选站点；逐站适配器后续需要切换批量数据接口并缓存元数据后再继续扩大。
- 公网 `/api/dashboard/regions` 已返回 12 个区域；逐区域总览、趋势、排行接口均返回 200。公网监控接口仍返回摄像头目录，随机选取的 `C01503/C0150301` 通过 WSS 收到有效 JPEG 帧（`ffd8ff`）。
- `go-traffic-platform`、`nginx`、`sub2api` 均为 `active`；Sub2API 未被重启。浏览器视觉验收仍受当前 Codex 浏览器不可用限制，已完成公开 API、资源和 WebSocket 协议验收。

### 2026-11-29 交通区域与摄像头区域筛选修复

- 发布提交：`ce9f10e4e0a867806b7470de8653402b33a8e4fd`。
- 部署时间：2026-11-29 18:37（Asia/Shanghai）。
- 修复 `/api/dashboard/regions` 混入摄像头城市的问题；公网接口现在只返回当前交通指标区域 `Lapinjärvi`。
- 监控页的区域筛选改为局部摄像头筛选，不再修改全局交通区域或写入交通区域的 `localStorage`。
- 前端会自动清理旧版本保存的 Helsinki、Kouvola 等摄像头区域，避免总览、趋势、排行和告警被无数据区域筛空。
- 无指标区域会显示明确的空数据提示，保留监控页按摄像头区域查看画面的入口。
- Linux 后端 SHA-256：`1D4C95C5390C9CEB8BD81D9A0504B4018919441EC16F083FA4A764C1109C7AE9`。
- 前端公开资源：`index-BDeCHNUN.js`、`index-Gs4ABJHi.css`。
- 发布前备份：`/var/backups/traffic-platform/region-fix-20261129-183737`。
- 线上验收：`Lapinjärvi` 总览有数据，Helsinki/Kouvola 返回明确的空指标结果；监控接口仍返回 2,271 个拍摄角度，WebSocket 可收到 JPEG 帧。
- `go-traffic-platform`、`nginx`、`sub2api` 均为 `active`；Sub2API 主进程仍为 PID `2539013`。

### 2026-11-29 区域筛选与满宽布局发布

- 发布提交：`2a99fe19fe0d58ace91e88af97045efc305699d1`，GitHub `main` 与服务器发布基线一致。
- 部署时间：2026-11-29 10:29（Asia/Shanghai）。
- Linux 后端已安装到 `/opt/go-traffic-platform/server`，SHA-256：`D287416AF4DF41C9EC0476284C77BDD9894476F21FC185ADE1DB59B4E8E635C0`。
- 前端静态文件已同步到 `/var/www/traffic-platform`，公开资源为 `index-8YaBdWLM.js` 和 `index-Gs4ABJHi.css`。
- 发布前备份：`/var/backups/traffic-platform/deploy-20261129-102409`，包含旧二进制、旧前端、systemd/Nginx 配置和 SQLite 状态库副本。
- 本次只替换交通平台后端和前端静态文件，保留服务器现有的交通源、监控画面、FFmpeg 回放配置和 Nginx WebSocket 转发；没有修改 Sub2API。
- 公开验收：`/api/health`、`/api/dashboard/regions`、区域总览、趋势、监测点排行、告警和 `/api/traffic/weathercams` 均返回 200；监控接口验收时返回 2,271 个拍摄角度。
- 服务状态：`go-traffic-platform`、`nginx`、`sub2api` 均为 `active`；Sub2API 主进程发布前后保持 PID `2539013`。

### 2026-11-28 监控画面云端恢复

- 公网地址：`https://key123456.online/monitoring`。北京时间 13:58 完成浏览器验收。
- 原因：云端仍为旧后端，`/api/traffic/weathercams` 返回 404；systemd 未启用摄像头源，Nginx 缺少 WebSocket 升级转发及远程图片、`blob:` 图片许可。仅更新前端不能完成这类发布。
- 已部署当前仓库的 Linux 后端，SHA256：`3d7ea034364b89304f01978c765496029f782ddf0b5896204a3bb6b30d7997e2`。
- 摄像头启用配置：将 `deploy/go-traffic-platform-monitoring.conf` 安装到 `/etc/systemd/system/go-traffic-platform.service.d/monitoring.conf`。保留原有正式交通源和数据库配置。元数据每 5 分钟同步，选中画面的快照流每 30 秒检查。
- 当前服务器的实际 Nginx 站点文件是 `/etc/nginx/sites-available/traffic-platform`（启用链接名也是 `traffic-platform`），不要误写到未启用的 `key123456.online.conf`。安装本仓库更新后的 Nginx 模板，检查通过后 reload。
- 发布前在隔离端口验证了官方摄像头源；备份程序、站点配置、服务配置及 SQLite 一致性副本到 `/var/backups/traffic-platform/monitoring-20261128-135607`。
- 公网摄像头接口返回 200、healthy=true，验收时共 810 个站点、2,271 个拍摄角度。数字会随上游有效观测变化。
- 公网浏览器验证：列表缩略图加载；WSS 收到 JPEG，详情图以 `blob:` URL 正常解码；下一帧替换当前图片；每页数量、下一页、输入页码跳转、双击放大、缩放、重置和 Esc 关闭正常。手机宽度 390px 无横向溢出，无脚本错误或 CSP 拦截。
- `go-traffic-platform`、`nginx`、`sub2api` 均 active；Sub2API 进程保持原 PID。原有交通数据保留。
- 回放继续遵循已有默认配置（未启用）；本次验证的是最新图片快照传输，不代表连续视频或已生成 MP4。

后续发布须同时验收 `/dashboard` 与 `/monitoring`，不能只核对首页资源。尤其要确认详情图 `src` 为 `blob:` 且 `naturalWidth > 0`，仅有 WebSocket 101 或“已连接”文案不能证明画面正常。

上游探测使用 `curl --compressed`：Digitraffic 元数据要求 `Accept-Encoding: gzip`，不带该头可能返回 406。Go 默认 HTTP 客户端自动请求并解压 gzip，无需手动覆盖压缩头。

### 2026-11-27 Lapinjärvi 官方数据源发布

| 项目 | 实际结果 |
| --- | --- |
| 部署主机 | `VM-0-7-ubuntu` / `43.172.91.67` |
| 公开域名 | `https://key123456.online/` |
| 数据范围 | 芬兰 Lapinjärvi，TMS 站点 `23014` / `23015`，共四个道路方向 |
| 当前指标源 | `digitraffic-lapinjarvi`；平台演示数据已停产，历史演示记录保留但不参与当前看板 |
| 实时窗口 | Fintraffic 固定 5 分钟窗口；每 1 分钟轮询，流率单位 `kpl/h` 除以 12 后作为估算车辆数 |
| 历史窗口 | 官方 raw CSV 按有效单车记录聚合；无记录的窗口不补零 |
| 状态库 | `/var/lib/go-traffic-platform/state.db`，SQLite 持久化 |
| 本次二进制 SHA-256 | `E977593CDF51A37790574F974F55D021753A1891B74A883EAA20FDFBDA3A391B` |
| 备份目录 | `/var/backups/traffic-platform/20261127_174500` |

本次公开验收：

- `https://key123456.online/`、`/dashboard`、`/sources`、`/dashboard/trend`、`/dashboard/intersections` 均返回 `200`；发布的 JS/CSS 资源均返回 `200`。
- `/api/health` 为 `200`，平台状态 `ok`，当前指标源为 `digitraffic-lapinjarvi`，SQLite 持久化且 `demoEnabled=false`。
- `/api/traffic/digitraffic` 返回两个站点及四方向固定窗口观测；上游状态 `healthy=true`。
- `/api/admin/data-status` 仅列当前 Digitraffic 实时源和历史源，不显示已归档演示、杭州或摄像头源；当前来源事件数为 7,207（验收时）。
- 历史回填源首次运行扫描两站过去七日原始 CSV，发现 73,756 条有效观测、写入 7,187 个有数据窗口；实时窗口独立写入并与历史事件 ID 幂等去重。失败或缺少历史文件的日期在下一次六小时同步重试。
- `/api/dashboard/trend?range=24h&metric=vehicles` 返回 24 个桶，其中 13 个有真实观测；无数据桶保持空白。
- `go-traffic-platform`、`sub2api`、`nginx` 均为 `active`。
- 发布前后均保留服务器 SQLite 状态库；本次服务二进制和前端备份位于上表备份目录。

### 2026-11-25 生产发布

| 项目 | 实际结果 |
| --- | --- |
| 源码基线 | `bf756f4345095fb77ebd0f81250832b371ecd626`；本次部署记录随下一次文档提交发布 |
| 部署时间 | 2026-11-25 08:09（Asia/Shanghai） |
| Linux 二进制 | SHA-256 `63E247BA09FAD506E18BBA5853BD6A5282133E9847281A32BC56E8598EDD3E16` |
| 前端资源 | `index-etG1dDz_.js`、`index-CnLHc8Ry.css` |
| 公开域名 | `https://key123456.online/` |
| 服务状态 | `go-traffic-platform.service`、`nginx.service`、`sub2api.service` 均为 `active` |
| 数据存储 | `/var/lib/go-traffic-platform/state.db`，SQLite 持久化，重启后恢复 |
| 回滚备份 | `/var/backups/traffic-platform/20261125_080805` |

公开验收结果：

- `/api/health` 返回 `200`，`data.version` 为 `v1.0.0`，`data.status` 为 `ok`。
- `/api/admin/data-status` 返回 `200`，显示 SQLite 持久化、演示模式和数据源。
- `/`、`/dashboard`、`/alerts`、`/imports`、`/operations` 均返回 `200`。
- 六个页面在 1440、1024、390 px 视口共 18 个组合均为 `200`；页面无横向溢出、控制台错误或失败请求。原始验证数据见 [`online-acceptance/report.json`](online-acceptance/report.json)。
- 线上 CSV 导入返回 `202`。测试文件含 2 行，最终为 `partially_failed`；有效行成功，非法路口准确定位到物理行号 3，错误原文可查询。
- 线上告警从 `new` 依次切换为 `acknowledged`、`resolved`，操作人和备注已写入告警历史。
- 手动聚合返回 `202`，任务状态为 `succeeded`，可以查询到两次窗口运行记录。
- 重启 `go-traffic-platform.service` 后仍读取原 SQLite 状态，导入任务、告警历史与聚合记录均保留。
- `nginx -t` 成功；Sub2API 仍监听 `127.0.0.1:8888`，`/health` 返回 `200`，进程未重启。
- AirResume 的 `/opt/airesume-*`、两个旧 Nginx 站点配置和 ACME 残留探针已删除；检查未再发现 AirResume 文件或配置引用。

验收截图按六个路由和桌面、平板、手机三个视口保存在 [`online-acceptance/`](online-acceptance/)。
