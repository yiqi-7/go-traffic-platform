---
name: 潮汐交通运行分析
description: 全宽交通运营工作台，默认采用 Corporate Clean 浅色企业简洁风，并保留黑夜镭射箔主题。
colors:
  corporate-blue: "#1e40af"
  primary-hover: "#1e3a8a"
  slate-mist: "#f8fafc"
  card-white: "#ffffff"
  surface-muted: "#f1f5f9"
  surface-inset: "#e2e8f0"
  text-strong: "#0f172a"
  text-main: "#334155"
  slate: "#64748b"
  slate-on-muted: "#475569"
  border-soft: "#e5e7eb"
  border-strong: "#d1d5db"
  action-blue: "#3b82f6"
  confirm-green: "#10b981"
  info-bg: "#eff6ff"
  info-border: "#bfdbfe"
  success-text: "#047857"
  success-bg: "#ecfdf5"
  success-border: "#a7f3d0"
  warning-text: "#92400e"
  warning-bg: "#fffbeb"
  warning-border: "#fcd34d"
  error-text: "#b91c1c"
  error-bg: "#fef2f2"
  error-border: "#fecaca"
typography:
  heading:
    fontFamily: 'Inter, ui-sans-serif, system-ui, -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, "Microsoft YaHei", sans-serif'
    fontSize: "30px"
    fontWeight: 700
    lineHeight: 1.25
    letterSpacing: "-0.01em"
  subheading:
    fontFamily: 'Inter, ui-sans-serif, system-ui, -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, "Microsoft YaHei", sans-serif'
    fontSize: "20px"
    fontWeight: 600
    lineHeight: 1.4
  body:
    fontFamily: 'Inter, ui-sans-serif, system-ui, -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, "Microsoft YaHei", sans-serif'
    fontSize: "16px"
    fontWeight: 400
    lineHeight: 1.65
  body-compact:
    fontSize: "14px"
    fontWeight: 400
    lineHeight: 1.6
  label:
    fontSize: "12px"
    fontWeight: 500
rounded:
  control: "8px"
  card: "12px"
  badge: "999px"
spacing:
  compact: "8px"
  field: "12px"
  element: "16px"
  panel: "24px"
components:
  button-primary:
    backgroundColor: "{colors.corporate-blue}"
    textColor: "{colors.card-white}"
    rounded: "{rounded.control}"
    padding: "8px 16px"
  button-primary-hover:
    backgroundColor: "{colors.primary-hover}"
    textColor: "{colors.card-white}"
  button-secondary:
    backgroundColor: "{colors.card-white}"
    textColor: "{colors.text-main}"
    rounded: "{rounded.control}"
    padding: "8px 16px"
  input:
    backgroundColor: "{colors.card-white}"
    textColor: "{colors.text-strong}"
    rounded: "{rounded.control}"
    padding: "8px 12px"
  panel:
    backgroundColor: "{colors.card-white}"
    textColor: "{colors.text-strong}"
    rounded: "{rounded.card}"
    padding: "24px"
  nav-active:
    backgroundColor: "{colors.corporate-blue}"
    textColor: "{colors.card-white}"
    rounded: "{rounded.control}"
  status-success:
    backgroundColor: "{colors.success-bg}"
    textColor: "{colors.success-text}"
    rounded: "{rounded.badge}"
    padding: "4px 10px"
---

# Design System: 潮汐交通运行分析

## Overview

**Creative North Star: "清晰可信的交通工作台"**

默认视觉采用 Corporate Clean 企业简洁风：浅灰蓝画布、白色面板、企业蓝行动项和深色文字。视觉层次服务于监测、比较、处置与数据核对，使用轻描边、短动效和稳定的操作位置。运行总览、监控画面、趋势、排行、告警、数据导入、运行记录与数据来源共享这一套视觉规则。

风格依据是用户指定的 [StyleKit Corporate Clean 中文规范](https://www.stylekit.top/api/design/corporate-clean/design.md?locale=zh)，本地原文保存在 [.stylekit-corporate-clean.zh.md](.stylekit-corporate-clean.zh.md)。本文件记录已落到代码的运营工作台适配；原文中的 1120px 页面上限、96px 区块间隔和营销式 hero 不适用于本项目。字体、颜色、形状和动效采用该风格，既有全宽布局与业务信息结构继续保留。

**Key Characteristics:**

- 浅色默认；黑夜镭射箔作为可切换主题保留。
- 全宽工作区与既有响应式断点，桌面空间用于图表、表格和监控网格。
- 企业蓝承担主行动、链接和选中态；辅助蓝只承担焦点与局部高亮。
- 单一字体栈、12px 面板圆角、8px 控件圆角和两级浅阴影。
- 状态同时具有文字与圆点或图标；缺测、过期、加载、错误与完成状态保持明确。

### 主题合并记录与代码归属

2026-11-30 根据用户明确指定的 corporate-clean 方向合并规范：默认主题由黑夜镭射箔改为浅色企业简洁；原主题继续通过 `dark` 模式使用。旧的 `world: laser-foil` 不再作为全局默认元数据；其来源在本节保留，避免后续设计工具错误恢复旧默认。

`frontend/src/theme.ts` 以 `traffic-platform-theme` 为存储键；已保存的 `dark` 和 `light` 选择继续生效。首次访问、无有效保存值或读取受限时默认 `light`。`frontend/index.html` 在应用启动前设置主题；`App.tsx` 同步根元素 `data-theme`、`color-scheme`、浏览器主题色和选择持久化。主题按钮表达下一步可切换的模式。浏览器禁用存储或存储读写失败时，主题切换和区域筛选仍在当前会话生效；主题回退为浅色，区域读取回退为全部区域，存储异常不能阻断界面操作。

`frontend/src/styles.css` 保留结构与黑夜主题；`frontend/src/corporate-clean.css` 是唯一浅色主题层，以 `[data-theme='light']` 限定作用域，并由 `main.tsx` 在基础样式后导入。新增浅色规则归入此层已有的导航、控件、容器、状态或监控分组；不得继续在多个文件尾部追加分散的 light 覆盖。历史 `--foil-*` 变量在浅色层映射到企业简洁的语义值，用于兼容现有组件，不代表浅色界面继续使用镭射材质。

主题只改变呈现、图表配色和相应动效，不改变路由、API、数据来源、区域选择、计算口径或处置流程。本文件是设计与实现约定；本轮测试和页面验收结论由独立验收记录提供。

## Colors

色值以顶部机器可读 token 和 `corporate-clean.css` 为准；浅色的主蓝保持单一用途和一致来源。

| 角色 | Token | 使用规则 |
|---|---|---|
| 主行动、链接、选中导航、趋势主线 | corporate-blue | 主按钮白字；悬停使用 primary-hover |
| 页面与卡片 | slate-mist / card-white | 浅灰蓝画布衬托白色卡片 |
| 内嵌区域与轨道 | surface-muted / surface-inset | 分组、比例轨道、加载占位 |
| 标题、正文、说明 | text-strong / text-main / slate | 优先通过颜色与字重区分层级，避免无限缩小字号 |
| 内嵌灰底上的次要文字 | slate-on-muted | 在 surface-muted 上使用 #475569，覆盖双向分布说明、排行序号与导出提示等 |
| 细边框与输入描边 | border-soft / border-strong | 容器 1px 边框；输入保持足够轮廓 |
| 焦点和局部选中提示 | action-blue | 不作为第二套大面积主色填充 |
| 正向圆点和进度 | confirm-green | 仅在成功或正向语义明确时使用，不直接充当小字号浅底状态文字 |

### 语义状态

状态文字使用深色版本，保留浅色底与描边。正常/完成使用 success，警告/过期/部分失败使用 warning，失败/严重告警使用 error，默认信息使用 corporate-blue + info-bg + info-border。普通状态标签同时使用说明文字和圆点或图标；监控图像上的警告另用深琥珀实底与白字，以适应图像背景。

语义状态的小字号文字以至少 4.5:1 的对比度为要求。slate 用于白底和页面画布上的次要文字；surface-muted（#f1f5f9）上的次要文字使用 slate-on-muted（#475569），主要内容继续使用 text-main。选中监控卡片的浅蓝底辅助文字也使用 #475569；新增配色需核对实际背景。浅色成功文字使用 success-text，不直接使用亮绿 confirm-green。

### 保留的黑夜主题

黑夜继续采用原镭射箔体系：画布 `#0c0b10`、面板 `#141319`、抬升面板 `#1a1920`、暗银 `#a3a2af`、亮银 `#e9e8f0`、文字 `#ececf2`、当前次级文字 `#c4c3cd` 与焦点银 `#c9c8d4`。原有银箔主按钮、深色图表和 16–22px 面板、12px 控件圆角保留；这些值不进入浅色默认 token。黑夜已有的局部材质效果限于原有组件，不随主题变更新增装饰流线。

## Typography

浅色字体栈为 `Inter, ui-sans-serif, system-ui, -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, "Microsoft YaHei", sans-serif`。只引用本地可用字体与系统中文回退，不加载外部字体服务；设备未安装 Inter 时直接使用系统字体。数字沿用同一字体栈，并在主要指标上启用 `tabular-nums`，保持对齐。

| 用途 | 字号 / 字重 / 行高 | 约定 |
|---|---|---|
| 页面标题 | 30px / 700 / 1.25 | 桌面与窄屏保持清楚的主层级，字距 -0.01em |
| 面板标题 | 20px / 600 / 1.4 | 趋势、监控列表、来源详情等容器标题 |
| 正文与详细说明 | 16px / 400 / 1.65 | 长说明区域限制到 70ch，不限制整个工作台 |
| 紧凑数据、表格与辅助说明 | 12–14px / 400–600 | 保留运营界面信息密度，不能代替长段正文 |
| 状态标签 | 12px / 500 | 标签保留完整文字和语义标记 |
| 主指标 | 沿用各组件的自适应字号 / 600 | 不把参考中的 60px 营销展示字号强加到所有指标 |

黑夜字体与既有排版继续由基础样式管理。浅色字体栈、正文密度和数字规则统一在主题层实现，不在业务页面逐个复制字体声明。

## Layout

工作台使用侧栏之外的全部可用宽度；`.topbar` 与 `.page-wrap` 保持 `width: 100%`、`max-width: none`。浅色顶部栏高度为 64px。桌面内容边距采用 `clamp(18px, 1.5vw, 30px)`，顶部 30px、底部 58px；801–1160px 时水平边距为 20px，1441px 及以上内容边距为 24px，800px 及以下为 18px。沿用现有栅格和间距，常用内容间隔 16px、面板内边距 24px，窄屏面板内边距 16px。

| 既有断点 | 保留行为 |
|---|---|
| 1441px 及以上 | 全宽内容区采用 24px 水平边距 |
| 1160px 及以下、801px 及以上 | 保留中等屏幕布局调整；顶部栏和内容边距 20px |
| 801–1040px | 总览前两部分并列，重点监测方向另起一行 |
| 800px 及以下 | 移动侧栏、主要内容单列；保留原有表格/记录的移动展示和工具栏换行 |
| 640px 及以下 | 空数据提示中的行动项按既有规则换行 |
| 470px 及以下 | 页面操作组占满可用宽度，并沿用原组件窄屏处理 |

断点表示现有布局规则的入口；同一组件最终布局由完整样式顺序决定，不能单凭早期媒体查询重建已被后续覆盖的布局。

运行总览保留“指标 / 双向车流分布 / 重点监测方向”的结构与手机端阅读顺序。双向比例保留同一监测点、同一固定 5 分钟窗口的原始流率口径，各站独立，不合并车数；零流量、缺测、窗口不同步和更新失败分别表达，超过 10 分钟标记过期。视觉变更不能改写这一业务约定，也不恢复已移除的装饰流线或重复指标。

**The Complete Observations Rule.** 双向分布列表与数据来源图表通过内部滚动限制占用高度，不通过截断数据改善首屏；保留当前全部 15 个站点及全部方向，后续数据数量变化仍按完整集合呈现。

`.direction-balance-list` 最高 240px，使用纵向内部滚动、细滚动条及 `tabIndex={0}`，保留可访问名称和键盘滚动。数据来源的 `.source-chart` 容器最高 420px，同样使用纵向内部滚动、细滚动条和 `tabIndex={0}`；内部图表高度为 `Math.max(250, items.length * 32 + 48)`，为每个方向保留 32px，不删除或限制方向数量。图表可访问名称说明可以滚动，并指引用户在方向观测明细查看精确数值。

## Elevation & Depth

深度来自 1px 描边与两级轻阴影；白色容器承载清晰的内容组，容器内部以分隔线和留白组织，不为每个数据项再套一层卡片。

- **Rest：** `0 1px 2px rgba(15,23,42,.06)`，用于主面板、主按钮和监控卡片。
- **Hover：** `0 4px 12px rgba(15,23,42,.08)`，用于可交互按钮与监控卡片；普通内容面板不强制上浮。
- **Focus：** 2px action-blue 实线环，`outline-offset: 2px`；输入聚焦同时强化主蓝描边，不改变盒子尺寸。
- **Overlay：** 弹层和移动侧栏遮罩采用 `rgba(15,23,42,.32)`，浅色模式不添加背景模糊。

## Shapes

主要容器、弹层、上传区域和监控卡片为 12px 圆角；按钮、输入、侧栏链接和分段控件为 8px；状态标签为 999px。内部分栏可以为直角、无独立背景，不应为了统一外框圆角而重新套卡片。内容边界用细描边建立；浅色按钮不使用镭射箔、渐变或重光晕。

## Components

### Buttons and fields

主按钮采用企业蓝底、白字、14px/500、8px 16px 内边距；保留既有可点击高度。悬停加深为 primary-hover，上移不超过 2px并使用 hover 阴影；按下缩放至 0.98。次级按钮、图标按钮、主题切换、回放和分页控件使用白底与细描边，悬停最多上移 1px。禁用时取消位移和阴影，并保持禁用语义与清晰标签。

通用表单使用白底、border-strong 描边与 8px 圆角。弹窗文本输入和文本域使用 16px、8px 12px 内边距；工具栏筛选与分页输入保留 14px 紧凑规格，窄屏区域选择保留 12px。焦点环覆盖按钮、链接、输入、下拉、文本域、折叠标题和可聚焦元素。

### Navigation and panels

侧栏与顶部栏为白底、轻边框，无装饰阴影或模糊。侧栏链接使用 14px，当前页为企业蓝底白字；分段选择器与当前分页使用同一选中语言。主题切换控件继续支持键盘操作，窄屏隐藏可见文字时保留可访问名称。

主面板 12px 圆角、24px 内边距，800px 及以下使用 16px。总览内部、洞察和排行摘要保持扁平层次；重点监测标题为紧凑 14px/600。表格通过分隔线、浅灰表头与悬停行呈现层次，不改变排序、数据或已有移动记录结构。

### Status, monitoring and charts

状态标签采用 12px/500、4px 10px 内边距，配语义文字与圆点或图标。错误条、成功条、空数据提醒、过期来源和任务结果共享对应状态色；状态不能只有颜色变化。

监控卡片保留真实图像与完整交互；外框 12px、浅阴影，悬停上移最多 2px，选中使用辅助蓝描边与浅蓝底。图片内容保持自然，不用装饰性滤镜替代真实画面。回放、下载、查看器和图像上的状态提示沿用业务功能。

浅色趋势图使用 corporate-blue 主线、浅蓝透明面积、白色提示框与深色文字，黑夜继续使用原银灰图表。图表首次与更新动画均为 160ms；不修改指标、坐标数据、采集缺口或提示信息的业务含义。

数据来源方向条形图的 x 轴统一使用 `splitNumber: 3` 与 `axisLabel.hideOverlap: true`，控制小屏刻度拥挤；该设置减少的是刻度密度，不是方向或观测数据。每方向高度、滚动容器上限与键盘支持遵循 Layout 的完整观测规则。

### Motion and reduced motion

浅色控件与监控卡片的常规过渡为 150ms ease-out；图表为 160ms。悬停位移上限 2px，按下缩放下限 0.98，焦点不引起布局移动。不要把短状态反馈扩展成循环装饰动画。

当系统设置 `prefers-reduced-motion: reduce` 时，浅色动画与过渡压到近乎即时；按钮、链接、监控卡片和图像使用 `transform: none !important`，确保普通、悬停与按下状态均不被高优先级交互样式重新引入变换，并使用自动滚动行为；图表停止动画。黑夜既有减少动态处理继续保留。

## Do's and Don'ts

### Do

- **Do** 默认使用 corporate-clean 浅色，并尊重已保存的黑夜或白天选择。
- **Do** 把浅色 token、控件与状态规则统一维护在 corporate-clean.css。
- **Do** 保留全宽工作台、现有断点、数据口径和可操作信息密度。
- **Do** 使用本地 Inter 与系统中文回退；正文 16px/1.65，紧凑数据标签 12–14px。
- **Do** 为所有交互保持可见焦点、禁用反馈与减少动态支持。
- **Do** 以深色文字、浅底和圆点或图标表达语义状态，并核对实际背景上的对比度。
- **Do** 用可聚焦的内部滚动区容纳全部站点与方向，保留精确数值的访问路径。
- **Do** 在浏览器存储不可用时继续允许当前会话内的主题切换和区域筛选。

### Don't

- **Don't** 将参考中的 1120px 页面上限或 96px 营销区块间隔带入工作台。
- **Don't** 将 laser-foil 重新标为全局默认，或清空用户保存的主题偏好。
- **Don't** 在多个文件末尾堆叠互相竞争的 light 覆盖。
- **Don't** 在浅色新增渐变按钮、重阴影、外部字体请求或多套主色蓝。
- **Don't** 用亮绿小字直接承载浅底成功状态，或只靠颜色区分状态。
- **Don't** 将设计文档更新当作构建、自动化测试或视觉验收已通过的证据。
