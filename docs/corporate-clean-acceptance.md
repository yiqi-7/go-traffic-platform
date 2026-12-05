# 企业简洁风适配与验收

日期：2026-11-30（北京时间）。

## 适配依据与范围

采用用户指定的 [StyleKit corporate-clean 中文规范](https://www.stylekit.top/api/design/corporate-clean/design.md?locale=zh)，按其 Implementation Contract 沿用 React、TypeScript、Vite、ECharts、路由及既有业务组件。本次未修改后端、数据计算或数据来源。

- 默认浅色主题采用企业蓝 `#1e40af`、画布 `#f8fafc`、白色内容面板与深色文字。焦点色 `#3b82f6` 仅用于交互提示。
- 保留黑夜主题及 `traffic-platform-theme` 中已有的用户选择。禁止浏览器存储时仍可打开页面并在本次会话切换主题、筛选区域。
- 按用户既有满宽工作台要求，保留全宽内容与原有断点；不采用参考文档面向展示页的 1120px 上限和 96px 区块间距。
- 使用 Inter 和本地系统中文回退，不引入外部字体请求。小字号文字在灰底时使用更深的 `#475569`。
- 卡片 12px、按钮与输入框 8px；使用浅描边、两级轻阴影、纯色主按钮。常规过渡 150ms，页面与图表过渡 160ms，支持减少动态效果。
- 全部浅色覆盖集中在 `frontend/src/corporate-clean.css`，删除旧暖灰紫主题覆盖，避免多个浅色规则互相覆盖。
- 双向分布保留全部监测站，在 240px 列表中滚动；来源图为每个方向分配 32px 行高，容器最高 420px 并支持键盘滚动。当前真实数据为 15 站、30 个方向，数量未截断。
- 移动告警操作移到正文下方，避免右侧按钮压窄正文；趋势指标标签可换行。

## 实际运行的检查

| 检查 | 结果 |
| --- | --- |
| `npm run build`（frontend） | TypeScript 与 Vite 构建通过 |
| `node --test tests/directionalSplit.test.mjs`（frontend） | 6 / 6 通过 |
| `git diff --check` | 通过 |
| 指定变更文件的前端设计检测 | 返回 `[]`；未扫描历史抓取文件 |
| 8 路由 × 1440px / 390px 浏览器视口 | 16 / 16，无文档及 body 横向溢出，页面运行错误为 0 |
| 初始主题、切换、刷新与跨路由 | 12 项检查通过 |
| 浏览器存储 getter / 方法抛错 | 两种场景均正常启动，无空白页 |
| 主题按钮、区域 select、弹窗 textarea 键盘焦点 | 2px 蓝色轮廓、2px offset |
| 减少动态效果下的 4 类控件悬停 | 无位移 |
| 监控缩略图 | 桌面和手机各 24 / 24 张图片成功载入 |
| 双击监控全图 | 两个视口下真实 1280×720 图片完整显示，Esc 关闭通过 |

覆盖路由：`/dashboard`、`/dashboard/trend`、`/dashboard/intersections`、`/alerts`、`/sources`、`/monitoring`、`/imports`、`/operations`。

验收使用本地生产构建预览和线上真实只读接口；未导入数据、执行聚合、更新告警或生成回放。截图和运行原始证据保存于 `.visual-audit/corporate-clean/`，未纳入源码提交。

独立最终目视评审结论为 `ship`：查看总览桌面与手机、数据来源手机、监控桌面与手机、手机整图查看器、手机告警共 7 张最终截图，未发现影响交付的材料性问题。评审不替代未覆盖的真机触摸或线上写入操作验证。

## 发布产物与限制

- JS：`index-DQ-mRsMN.js`，SHA-256 `A2C237BAB593FC22ED47DE1C951E028672098830685B8F088B645C66BB4C9345`。
- CSS：`index-C4144C9h.css`，SHA-256 `E8A54A34FA2D351D662E4B31B5322FFE536398C518C60DD8B340F06BBd03797E`。
- 静态部署包：`deploy/corporate-clean-20261130/frontend.tar.gz`。
- 本次上线包 SHA-256：`D2CE4468CA42597B4DEDC27EEA78EFAF54B416364E164E7A0695DDE8BF4F3261`。
- Vite 仍提示现有主 JS 包超过 500kB，本轮未进行依赖拆包。
- 手机检查使用浏览器模拟视口，未测试物理手机触摸；未进行完整 WCAG 认证；本次没有重新执行会写入线上数据的业务操作。
- 2026-12-01 已通过 SSH 更新 `/var/www/traffic-platform`，部署备份为 `/var/backups/traffic-platform/corporate-clean-20261201-082255`；`go-traffic-platform`、`nginx`、`sub2api` 均保持 active。
- 线上 `/`、`/dashboard`、`/monitoring`、`/sources`、`/api/health` 和新版 JS/CSS 资源均返回 200。线上主题刷新持久化检查通过；总览 live-region 横向溢出修复后，桌面与移动页面均无溢出。
