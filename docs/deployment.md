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
2. 将最近的 `/opt/go-traffic-platform/server.*.bak` 安装回 `/opt/go-traffic-platform/server`。
3. 恢复上一步备份的前端目录或最近上传版本。
4. 仅在本次确实修改 Nginx 时，恢复对应站点配置备份并 `sudo nginx -t && sudo systemctl reload nginx`。
5. 恢复状态库备份前先停止服务；恢复后用 `/api/health` 和核心页面验收。
6. 不停止或修改 Sub2API，除非本次故障明确由共享 Nginx 配置引起，并先保存 `nginx -T` 输出。

## 当前部署状态

尚未完成本轮线上替换的证明。此前 SSH 在认证前于 `22` 和 `2222` 端口收到连接重置，因此不能声称服务器已更新。完成本轮后，应在本节追加：

- 部署时间与源码提交。
- 线上 `version`、`status`。
- 页面与 API HTTP 状态。
- Sub2API 保留检查结果。
- 回滚备份路径。

**当前以占位方式保留：线上部署待核验。**
