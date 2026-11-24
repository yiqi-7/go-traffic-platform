import { useEffect, useMemo, useState } from 'react'
import { Fragment } from 'react'
import { NavLink, Navigate, Route, Routes, useLocation } from 'react-router-dom'
import {
  Activity,
  AlertTriangle,
  ArrowDownRight,
  ArrowUpRight,
  BarChart3,
  Bell,
  Check,
  ChevronRight,
  Clock3,
  CloudUpload,
  Gauge,
  LayoutDashboard,
  ListFilter,
  Menu,
  RefreshCw,
  ServerCog,
  Settings2,
  ShieldCheck,
  Siren,
  Upload,
  X,
} from 'lucide-react'
import ReactEChartsCore from 'echarts-for-react/lib/core'
import * as echarts from 'echarts/core'
import { LineChart } from 'echarts/charts'
import { GridComponent, TooltipComponent } from 'echarts/components'
import { CanvasRenderer } from 'echarts/renderers'
import { api, errorMessage } from './api'
import type { Alert, AlertHistory, AggregationRun, DataStatus, ImportError, ImportJob, IntersectionSummary, Overview, Trend } from './types'
import { FluxField } from './components/FluxField'
import { SpotlightCard } from './components/SpotlightCard'
import { animate, createTimeline, stagger } from 'animejs'

const navItems = [
  { to: '/dashboard', label: '运行总览', icon: LayoutDashboard, section: '分析看板' },
  { to: '/dashboard/trend', label: '交通趋势', icon: Activity, section: '分析看板' },
  { to: '/dashboard/intersections', label: '路口排行', icon: BarChart3, section: '分析看板' },
  { to: '/alerts', label: '异常告警', icon: Bell, section: '分析看板' },
  { to: '/imports', label: '数据导入', icon: CloudUpload, section: '运营后台' },
  { to: '/operations', label: '任务与记录', icon: ServerCog, section: '运营后台' },
]

echarts.use([LineChart, GridComponent, TooltipComponent, CanvasRenderer])

function App() {
  return (
    <Routes>
      <Route path="*" element={<Shell />} />
    </Routes>
  )
}

function Shell() {
  const location = useLocation()
  const [mobileNavOpen, setMobileNavOpen] = useState(false)
  const [refreshKey, setRefreshKey] = useState(0)
  const [refreshing, setRefreshing] = useState(false)
  const [dataStatus, setDataStatus] = useState<DataStatus | null>(null)
  const current = navItems.find((item) => item.to === location.pathname) ?? navItems[0]
  const isAdmin = ['/imports', '/operations'].includes(location.pathname)
  const refreshData = () => {
    setRefreshing(true)
    setRefreshKey((value) => value + 1)
    window.setTimeout(() => setRefreshing(false), 700)
  }

  useEffect(() => {
    let active = true
    api.dataStatus().then((status) => { if (active) setDataStatus(status) }).catch(() => undefined)
    return () => { active = false }
  }, [refreshKey])

  useEffect(() => {
    if (window.matchMedia('(prefers-reduced-motion: reduce)').matches) return undefined
    const intro = createTimeline({ defaults: { ease: 'out(4)', duration: 620 } })
    intro.add('.page-wrap > *', { opacity: [0, 1], y: [14, 0] }, stagger(65))
    return () => { intro.cancel() }
  }, [location.pathname])

  return (
    <div className="app-shell">
      <aside className={`sidebar ${mobileNavOpen ? 'is-open' : ''}`}>
        <div className="brand-lockup">
          <div className="brand-mark"><span /><span /><span /></div>
          <div><div className="brand-name">潮汐</div><div className="brand-subtitle">交通运行分析</div></div>
        </div>
        <div className="side-context"><span className="live-dot" /> {dataStatus?.demoEnabled ? '演示数据 · 持续更新' : '实时数据 · 持续更新'} <span className="context-time">1m / 5m</span></div>
        <nav className="side-nav">
          <div className="nav-group-label">分析看板</div>
          {navItems.filter((item) => item.section === '分析看板').map((item) => <SidebarLink key={item.to} item={item} onClick={() => setMobileNavOpen(false)} />)}
          <div className="nav-group-label nav-group-spaced">运营后台</div>
          {navItems.filter((item) => item.section === '运营后台').map((item) => <SidebarLink key={item.to} item={item} onClick={() => setMobileNavOpen(false)} />)}
        </nav>
        <div className="sidebar-footer">
          <NavLink to="/operations" className="system-health"><span className="health-icon"><ShieldCheck size={16} /></span><div><strong>{dataStatus?.persistent ? `${dataStatus.storage} 持久化运行中` : '服务运行中'}</strong><span>{dataStatus?.demoEnabled ? '演示数据已启用' : `${dataStatus?.totalEvents ?? 0} 条真实数据事件`}</span></div><ChevronRight size={15} /></NavLink>
          <div className="user-card"><div className="avatar">林</div><div><strong>林默</strong><span>运营分析师</span></div><Settings2 size={16} /></div>
        </div>
      </aside>
      {mobileNavOpen && <button className="sidebar-scrim" aria-label="关闭导航" onClick={() => setMobileNavOpen(false)} />}
      <main className="main-content">
        <header className="topbar">
          <button className="mobile-menu" aria-label="打开导航" onClick={() => setMobileNavOpen(true)}><Menu size={21} /></button>
          <div className="breadcrumbs"><span>{isAdmin ? '运营后台' : '分析看板'}</span><ChevronRight size={14} /><strong>{current.label}</strong></div>
          <div className="topbar-actions"><span className="last-sync"><span className={`sync-dot ${refreshing ? 'is-refreshing' : ''}`} />{refreshing ? '正在更新数据' : (dataStatus?.demoEnabled ? '演示数据 · 每 5 分钟采样' : '实时数据 · 持续接入')}</span><button className={`icon-button ${refreshing ? 'is-refreshing' : ''}`} aria-label="刷新当前页面数据" onClick={refreshData} disabled={refreshing}><RefreshCw size={17} /></button><NavLink className="notice-button" aria-label="查看告警" to="/alerts"><Bell size={17} /></NavLink></div>
        </header>
        <div className="page-wrap">
          <Routes>
            <Route path="/dashboard" element={<OverviewPage refreshKey={refreshKey} onRefresh={refreshData} />} />
            <Route path="/dashboard/trend" element={<TrendPage refreshKey={refreshKey} />} />
            <Route path="/dashboard/intersections" element={<IntersectionsPage refreshKey={refreshKey} />} />
            <Route path="/alerts" element={<AlertsPage refreshKey={refreshKey} />} />
            <Route path="/imports" element={<ImportsPage refreshKey={refreshKey} />} />
            <Route path="/operations" element={<OperationsPage refreshKey={refreshKey} />} />
            <Route path="*" element={<Navigate to="/dashboard" replace />} />
          </Routes>
        </div>
      </main>
    </div>
  )
}

function SidebarLink({ item, onClick }: { item: typeof navItems[number]; onClick: () => void }) {
  const Icon = item.icon
  return <NavLink to={item.to} className={({ isActive }) => `side-link ${isActive ? 'active' : ''}`} onClick={onClick}><Icon size={18} strokeWidth={1.8} /><span>{item.label}</span></NavLink>
}

function PageIntro({ eyebrow, title, description, actions }: { eyebrow: string; title: string; description: string; actions?: React.ReactNode }) {
  return <div className="page-intro"><div><div className="eyebrow">{eyebrow}</div><h1>{title}</h1><p>{description}</p></div>{actions && <div className="intro-actions">{actions}</div>}</div>
}

function OverviewPage({ refreshKey, onRefresh }: { refreshKey: number; onRefresh: () => void }) {
  const [overview, setOverview] = useState<Overview | null>(null)
  const [trends, setTrends] = useState<Record<string, Trend>>({})
  const [alerts, setAlerts] = useState<Alert[]>([])
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(true)
  useEffect(() => {
    let current = true
    setLoading(true)
    setError('')
    Promise.allSettled([api.overview(), api.trend('24h', 'vehicles'), api.trend('24h', 'speed'), api.trend('24h', 'congestion'), api.alerts('all', 'all')] as const).then((results) => {
      if (!current) return
      const [overviewResult, vehicleResult, speedResult, congestionResult, alertResult] = results
      if (overviewResult.status === 'fulfilled') setOverview(overviewResult.value)
      if (vehicleResult.status === 'fulfilled') setTrends((value) => ({ ...value, vehicles: vehicleResult.value }))
      if (speedResult.status === 'fulfilled') setTrends((value) => ({ ...value, speed: speedResult.value }))
      if (congestionResult.status === 'fulfilled') setTrends((value) => ({ ...value, congestion: congestionResult.value }))
      if (alertResult.status === 'fulfilled') setAlerts(alertResult.value)
      const failed = results.filter((result): result is PromiseRejectedResult => result.status === 'rejected')
      if (failed.length) setError(failed.map((result) => errorMessage(result.reason)).join('；'))
      setLoading(false)
    })
    return () => { current = false }
  }, [refreshKey])
  useEffect(() => {
    if (window.matchMedia('(prefers-reduced-motion: reduce)').matches) return undefined
    const pulse = animate('.flow-center-pulse', { scale: [0.82, 1.2], opacity: [0.62, 0], duration: 2100, ease: 'out(2)', loop: true })
    return () => { pulse.pause() }
  }, [])

  return <>
    <div className="dashboard-intro"><div><div className="eyebrow">城市运行概览</div><h1>今天的城市，<br /><em>正在流动。</em></h1><p>把每一次经过路口的车流，转换成可以行动的判断。</p></div><div className="intro-actions"><span className="range-context"><Clock3 size={16} />过去 24 小时</span><button className="primary-button" onClick={onRefresh} disabled={loading}><RefreshCw size={16} className={loading ? 'spin' : ''} />{loading ? '正在读取' : '更新数据'}</button></div></div>
    {error && <ErrorStrip message={error} />}
    <section className="hero-stage hero-stage-glass">
      <div className="hero-copy"><div className="hero-kicker"><span className="live-dot" /> 当前监测网络</div><div className="hero-number">{overview ? formatNumber(overview.totalVehicles) : '—'}<span>辆 / 5 分钟</span></div><div className="hero-caption">当前城市流量</div><div className="hero-rule" /><div className="hero-detail"><span>平均速度</span><strong>{overview?.avgSpeed?.toFixed(1) ?? '—'} km/h</strong><span>拥堵指数</span><strong>{overview?.congestionIndex?.toFixed(1) ?? '—'} / 100</strong></div></div>
      <div className="city-flow-visual"><div className="beam-trails" aria-hidden="true"><i /><i /><i /></div><FluxField className="hero-flux" colors={['#65f5dd', '#5b9dff', '#f3b55e']} lineCount={19} opacity={0.72} /><div className="flow-grid" /><div className="flow-orbit orbit-one" /><div className="flow-orbit orbit-two" /><div className="flow-center"><span className="flow-center-pulse" /><strong>{overview?.hotspot.intersectionId ?? '—'}</strong><small>当前热点</small></div><div className="flow-legend"><span><i className="legend-line cyan" />车辆流动</span><span><i className="legend-line amber" />热点路口</span></div></div>
      <SpotlightCard className="hero-hotspot" spotlightColor="#66f4df" spotlightSize={220}><div className="eyebrow">当前关注路口</div><span className={`severity-pill ${severityForStatus(overview?.hotspot.status)}`}><span /> {statusLabel(overview?.hotspot.status ?? 'stable')}</span><h2>{overview?.hotspot.name ?? '—'}</h2><p>{overview?.hotspot.zone ?? '正在载入路口信息'}</p><div className="hero-hotspot-index"><strong>{overview?.hotspot.congestionIndex?.toFixed(1) ?? '—'}</strong><span>拥堵指数</span></div><NavLink to="/dashboard/intersections" className="hero-link">查看路口排行 <ArrowUpRight size={15} /></NavLink></SpotlightCard>
    </section>
    <section className="metric-strip">
      <MetricCard label="车流变化" value={trends.vehicles?.delta === undefined ? '—' : `${trends.vehicles.delta >= 0 ? '+' : '-'}${Math.abs(trends.vehicles.delta).toFixed(1)}`} unit="%" accent="cyan" icon={<Activity size={18} />} note="较 24 小时前" />
      <MetricCard label="平均速度" value={overview?.avgSpeed?.toFixed(1) ?? '—'} unit="km/h" accent="amber" change={trends.speed?.delta} icon={<Gauge size={18} />} note="城市均值" />
      <MetricCard label="待处理告警" value={overview ? String(overview.activeAlerts).padStart(2, '0') : '—'} unit="条" accent="rose" icon={<Bell size={18} />} note="新建与已确认" />
      <div className="metric-strip-note"><span className="eyebrow">统计窗口</span><strong>1 分钟 + 5 分钟</strong><span>最近事件 {overview?.dataFreshness ?? '读取中'}</span></div>
    </section>
    <section className="overview-grid editorial-grid">
      <SpotlightCard className="panel traffic-panel" spotlightColor="#5ba8ff" spotlightSize={300}><PanelHeader title="城市流量走势" meta="过去 24 小时 · 已完成窗口" action={<NavLink to="/dashboard/trend" className="text-link">查看趋势 <ArrowUpRight size={14} /></NavLink>} />{trends.vehicles ? <TrafficChart points={trends.vehicles.points} compact /> : loading ? <ChartSkeleton /> : <EmptyState icon={<Activity size={20} />} title="暂时没有趋势数据" message="刷新页面数据后再试。" />}</SpotlightCard>
      <SpotlightCard className="panel alerts-panel" spotlightColor="#f0a75b" spotlightSize={240}><PanelHeader title="需要关注" meta={String(alerts.filter((a) => a.status !== 'resolved').length) + ' 条待处理'} action={<NavLink to="/alerts" className="text-link">查看告警 <ArrowUpRight size={14} /></NavLink>} />{alerts.length > 0 ? <AlertRows alerts={alerts.slice(0, 3)} /> : loading ? <ListSkeleton /> : <EmptyState icon={<Bell size={20} />} title="暂无待处理告警" message="目前没有需要立即跟进的异常。" />}</SpotlightCard>
    </section>
  </>
}

function TrendPage({ refreshKey }: { refreshKey: number }) {
  const [range, setRange] = useState('24h')
  const [metric, setMetric] = useState('vehicles')
  const [trend, setTrend] = useState<Trend | null>(null)
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(true)
  useEffect(() => {
    let current = true
    setLoading(true)
    setError('')
    api.trend(range, metric).then((data) => { if (current) setTrend(data) }).catch((e) => { if (current) setError(errorMessage(e)) }).finally(() => { if (current) setLoading(false) })
    return () => { current = false }
  }, [range, metric, refreshKey])
  const peakPoint = trend?.points.reduce((peak, point) => metricValue(point, metric) > metricValue(peak, metric) ? point : peak)
  const averageValue = trend?.points.length ? trend.points.reduce((sum, point) => sum + metricValue(point, metric), 0) / trend.points.length : null
  const latestPoint = trend?.points[trend.points.length - 1]
  return <>
    <PageIntro eyebrow="数据分析 · 时间变化" title="交通趋势" description="把每一次流动放回时间里，识别城市节奏的变化。" actions={<div className="segmented-control" role="group" aria-label="选择统计范围">{[['6h', '6 小时'], ['24h', '24 小时'], ['7d', '7 天']].map(([value, label]) => <button type="button" key={value} className={range === value ? 'selected' : ''} aria-pressed={range === value} onClick={() => setRange(value)}>{label}</button>)}</div>} />
    {error && <ErrorStrip message={error} />}
    <div className="trend-toolbar"><div className="metric-tabs" role="group" aria-label="选择分析指标">{[['vehicles', '车流量', Activity], ['speed', '平均速度', Gauge], ['congestion', '拥堵指数', Siren]].map(([value, label, Icon]) => { const MetricIcon = Icon as typeof Activity; return <button type="button" key={value as string} className={metric === value ? 'active' : ''} aria-pressed={metric === value} onClick={() => setMetric(value as string)}><MetricIcon size={17} />{label as string}</button> })}</div><span className="chart-note"><span className="live-dot" /> 每 5 分钟更新 · 仅显示已完成窗口</span></div>
    <div className="panel trend-main-panel" aria-busy={loading}>{trend ? <><div className="chart-hero-stat"><div><span>{metricLabel(metric)}</span><strong>{trend.points.length ? formatMetric(trend.points[trend.points.length - 1], metric) : '—'}</strong><small>{trend.unit}</small></div><div className={`trend-delta ${trend.delta >= 0 ? 'positive' : 'negative'}`}>{trend.delta >= 0 ? <ArrowUpRight size={15} /> : <ArrowDownRight size={15} />} {Math.abs(trend.delta).toFixed(1)}% <span>当前区间变化</span></div></div>{loading ? <div className="chart-updating">正在更新图表…</div> : <TrafficChart points={trend.points} metric={metric} />}</> : <ChartSkeleton large />}</div>
    <div className="trend-insights"><div className="panel insight-card"><span className="eyebrow">高峰时段</span><strong>{peakPoint ? formatMetric(peakPoint, metric) : '—'} {trend?.unit ?? ''}</strong><p>{peakPoint ? `${peakPoint.label} · 当前指标区间峰值` : '读取趋势数据后显示。'}</p></div><div className="panel insight-card"><span className="eyebrow">区间均值</span><strong>{averageValue === null ? '—' : `${averageValue.toFixed(1)} ${trend?.unit ?? ''}`}</strong><p>当前选择范围内的窗口均值。</p></div><div className="panel insight-card"><span className="eyebrow">最新统计</span><strong>{latestPoint ? formatMetric(latestPoint, metric) : '—'} {trend?.unit ?? ''}</strong><p>{latestPoint ? `${latestPoint.label} · 最新统计窗口` : '读取趋势数据后显示。'}</p></div></div>
  </>
}

function IntersectionsPage({ refreshKey }: { refreshKey: number }) {
  const [items, setItems] = useState<IntersectionSummary[]>([])
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(true)
  const [selected, setSelected] = useState<IntersectionSummary | null>(null)
  const [focusOnly, setFocusOnly] = useState(false)
  const load = () => {
    setLoading(true)
    setError('')
    return api.intersections().then(setItems).catch((e) => setError(errorMessage(e))).finally(() => setLoading(false))
  }
  useEffect(() => { void load() }, [refreshKey])
  const visibleItems = focusOnly ? items.filter((item) => item.status !== 'stable') : items
  return <>
    <PageIntro eyebrow="数据分析 · 路口排行" title="路口排行" description="从一张榜单开始，找到最需要被看见的路口。" actions={<button className="ghost-button" type="button" aria-pressed={focusOnly} onClick={() => setFocusOnly((value) => !value)}><ListFilter size={15} /> {focusOnly ? '显示全部路口' : '只看需要关注'} <ChevronRight size={14} /></button>} />
    {error && <ErrorStrip message={error} />}
    <div className="rank-summary"><div><span>监测路口</span><strong>{items.length || '—'} <small>个</small></strong></div><div><span>高拥堵路口</span><strong className="text-rose">{items.filter((item) => item.status === 'critical').length || '—'} <small>个</small></strong></div><div><span>平均拥堵指数</span><strong>{items.length ? (items.reduce((sum, item) => sum + item.congestionIndex, 0) / items.length).toFixed(1) : '—'}</strong></div><div><span>窗口更新时间</span><strong className="text-cyan">{items.length ? freshnessLabel(items[0].updatedAt) : '—'}</strong></div></div>
    <div className="panel table-panel"><PanelHeader title="拥堵指数 Top 10" meta={focusOnly ? `已筛选 ${visibleItems.length} 个需要关注的路口` : '实时窗口 · 5 分钟聚合'} action={<button className="text-link-button" onClick={() => void load()} disabled={loading}><RefreshCw size={14} /> {loading ? '正在更新' : '更新排名'}</button>} /><div className="table-wrap"><table><thead><tr><th>排名</th><th>路口</th><th>区域</th><th>拥堵指数</th><th>当前车流</th><th>平均速度</th><th>状态</th><th /></tr></thead><tbody>{visibleItems.map((item) => <tr key={item.intersectionId} className={selected?.intersectionId === item.intersectionId ? 'is-selected' : ''} onClick={() => setSelected(item)}><td><span className={`rank-num ${item.rank <= 3 ? 'top' : ''}`}>{String(item.rank).padStart(2, '0')}</span></td><td><div className="intersection-name"><strong>{item.name}</strong><span>{item.intersectionId}</span></div></td><td><span className="zone-label">{item.zone}</span></td><td><div className="index-cell"><strong className={item.status === 'critical' ? 'text-rose' : item.status === 'watch' ? 'text-amber' : ''}>{item.congestionIndex.toFixed(1)}</strong><div className="micro-progress"><i style={{ width: `${item.congestionIndex}%` }} className={item.status} /></div></div></td><td>{formatNumber(item.totalVehicles)} <span className="muted-unit">辆</span></td><td>{item.avgSpeed.toFixed(1)} <span className="muted-unit">km/h</span></td><td><span className={`status-pill ${item.status}`}>{statusLabel(item.status)}</span></td><td><button className="row-more" aria-label={`查看 ${item.name}`} onClick={(event) => { event.stopPropagation(); setSelected(item) }}><ChevronRight size={16} /></button></td></tr>)}</tbody></table></div>{selected && <div className="selection-strip"><div><span className="eyebrow">已选路口</span><strong>{selected.name}</strong><span>{selected.zone} · {selected.intersectionId}</span></div><div><span>拥堵指数</span><strong className="text-amber">{selected.congestionIndex.toFixed(1)}</strong></div><div><span>平均速度</span><strong>{selected.avgSpeed.toFixed(1)} km/h</strong></div><button className="icon-button" aria-label="关闭路口详情" onClick={() => setSelected(null)}><X size={16} /></button></div>}</div>
  </>
}

function AlertsPage({ refreshKey }: { refreshKey: number }) {
  const [level, setLevel] = useState('all')
  const [status, setStatus] = useState('all')
  const [alerts, setAlerts] = useState<Alert[]>([])
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(true)
  const [busyAlert, setBusyAlert] = useState<number | null>(null)
  const load = () => {
    setLoading(true)
    setError('')
    return api.alerts(level, status).then(setAlerts).catch((e) => setError(errorMessage(e))).finally(() => setLoading(false))
  }
  useEffect(() => { void load() }, [level, status, refreshKey])
  const active = alerts.filter((alert) => alert.status !== 'resolved').length
  return <>
    <PageIntro eyebrow="运营管理 · 异常" title="异常告警" description="让异常有明确的去向，从发现到处理都留有记录。" actions={<button className="primary-button" onClick={() => void load()} disabled={loading}><RefreshCw size={15} className={loading ? 'spin' : ''} /> {loading ? '正在读取' : '刷新告警'}</button>} />
    {error && <ErrorStrip message={error} />}
    <div className="alert-summary"><div className="alert-count"><span className="alert-count-icon"><Bell size={18} /></span><div><strong>{String(active).padStart(2, '0')}</strong><span>当前待处理</span></div></div><div><span>高优先级</span><strong className="text-rose">{alerts.filter((a) => a.level === 'critical' && a.status !== 'resolved').length}</strong></div><div><span>已处理告警</span><strong>{alerts.filter((a) => a.status === 'resolved').length}</strong></div><div><span>当前筛选完成率</span><strong>{alerts.length ? `${Math.round(alerts.filter((a) => a.status === 'resolved').length / alerts.length * 100)}%` : '—'}</strong></div></div>
    <div className="panel alerts-table-panel"><div className="filter-row"><div className="filter-tabs">{[['all', '全部'], ['critical', '高优先级'], ['warning', '预警'], ['info', '信息']].map(([value, label]) => <button type="button" key={value} className={level === value ? 'active' : ''} aria-pressed={level === value} onClick={() => setLevel(value)}>{label}</button>)}</div><select aria-label="选择告警状态" value={status} onChange={(event) => setStatus(event.target.value)}><option value="all">全部状态</option><option value="new">新建</option><option value="acknowledged">已确认</option><option value="resolved">已处理</option></select></div><AlertRows alerts={alerts} detailed busyAlert={busyAlert} onUpdate={load} onBusyChange={setBusyAlert} /></div>
  </>
}

function ImportsPage({ refreshKey }: { refreshKey: number }) {
  const [jobs, setJobs] = useState<ImportJob[]>([])
  const [dragging, setDragging] = useState(false)
  const [expandedJob, setExpandedJob] = useState<number | null>(null)
  const [message, setMessage] = useState('')
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(true)
  const [uploading, setUploading] = useState(false)
  const [errorDetails, setErrorDetails] = useState<Record<number, ImportError[]>>({})
  const load = () => { setLoading(true); setError(''); return api.imports().then(setJobs).catch((e) => setError(errorMessage(e))).finally(() => setLoading(false)) }
  useEffect(() => { void load() }, [refreshKey])
  const pollJob = async (jobId: number) => {
    for (let attempt = 0; attempt < 30; attempt += 1) {
      const current = await api.importJob(jobId)
      setJobs((items) => items.map((item) => item.id === current.id ? current : item))
      if (!['running', 'pending'].includes(current.status)) return current
      await new Promise((resolve) => window.setTimeout(resolve, 500))
    }
    return api.importJob(jobId)
  }
  const submit = (file?: File) => {
    if (!file) return
    setError('')
    if (!file.name.toLowerCase().endsWith('.csv') || file.size > 20 * 1024 * 1024) { setError('请选择 20 MB 以内的 CSV 文件。'); return }
    setUploading(true)
    setMessage('正在解析文件…')
    api.importCSV(file).then((job) => pollJob(job.id)).then((job) => { setMessage(`任务 IMP-${String(job.id).padStart(4, '0')}：成功 ${job.successRows} 行，失败 ${job.failedRows} 行`); return load() }).catch((e) => { setMessage(''); setError(errorMessage(e)) }).finally(() => setUploading(false))
  }
  return <>
    <PageIntro eyebrow="运营管理 · 数据接入" title="数据导入" description="把 CSV 变成可追踪的交通事件，失败行也会被清晰记录。" actions={<button className="ghost-button" onClick={() => void load()} disabled={loading}><RefreshCw size={15} className={loading ? 'spin' : ''} /> {loading ? '正在读取' : '刷新任务'}</button>} />
    {error && <ErrorStrip message={error} />}{message && <div className="success-strip"><Check size={16} /> {message}<button onClick={() => setMessage('')}><X size={14} /></button></div>}
    <label className={`upload-zone ${dragging ? 'dragging' : ''} ${uploading ? 'is-uploading' : ''}`} onDragOver={(event) => { event.preventDefault(); if (!uploading) setDragging(true) }} onDragLeave={() => setDragging(false)} onDrop={(event) => { event.preventDefault(); setDragging(false); if (!uploading) submit(event.dataTransfer.files[0]) }}><input type="file" accept=".csv,text/csv" disabled={uploading} onChange={(event) => submit(event.target.files?.[0])} /><div className="upload-icon">{uploading ? <RefreshCw className="spin" size={22} /> : <Upload size={22} />}</div><strong>{uploading ? '正在处理文件' : '拖拽 CSV 文件到这里'}</strong><span>{uploading ? '文件正在校验并写入交通时间线' : <>或 <em>选择本地文件</em> · 支持 UTF-8 编码，单文件不超过 20 MB</>}</span><small>字段：intersection_id · event_time · vehicle_count · avg_speed · source</small></label>
    <div className="panel table-panel jobs-panel"><PanelHeader title="导入任务" meta={`${jobs.length} 条记录`} action={<button className="text-link-button" onClick={() => void load()} disabled={loading}><RefreshCw size={14} className={loading ? 'spin' : ''} /> {loading ? '正在更新' : '更新列表'}</button>} /><div className="table-wrap"><table><thead><tr><th>任务</th><th>文件名</th><th>状态</th><th>进度</th><th>总行数</th><th>成功 / 失败</th><th>创建时间</th><th /></tr></thead><tbody>{jobs.length ? jobs.map((job) => <Fragment key={job.id}><tr><td><span className="job-id">IMP-{String(job.id).padStart(4, '0')}</span></td><td><strong>{job.filename}</strong></td><td><span className={`job-status ${job.status}`}>{jobStatus(job.status)}</span></td><td>{job.status === 'running' ? `${job.progress}%` : job.progress ? `${job.progress}%` : '—'}</td><td>{job.totalRows}</td><td><span className="text-cyan">{job.successRows}</span> / <span className={job.failedRows ? 'text-rose' : ''}>{job.failedRows}</span></td><td>{formatDate(job.createdAt)}</td><td><button className="row-more" aria-label={`查看 ${job.filename} 错误明细`} onClick={() => { const next = expandedJob === job.id ? null : job.id; setExpandedJob(next); if (next !== null && !errorDetails[job.id]) void api.importErrors(job.id).then((items) => setErrorDetails((value) => ({ ...value, [job.id]: items }))) }}><ChevronRight size={16} /></button></td></tr>{expandedJob === job.id && <tr><td colSpan={8}><div className="import-errors">{(errorDetails[job.id] ?? job.errors)?.length ? (errorDetails[job.id] ?? job.errors)?.map((item) => <div key={item.rowNumber}><strong>第 {item.rowNumber} 行</strong><span>{item.rawContent ? `${item.rawContent} · ` : ''}{item.message}</span></div>) : <span>{job.errorMessage ?? '该任务没有错误行。'}</span>}</div></td></tr>}</Fragment>) : <tr><td colSpan={8}><EmptyState icon={<CloudUpload size={20} />} title="还没有导入任务" message="上传第一份 CSV，开始建立交通数据时间线。" /></td></tr>}</tbody></table></div></div>
  </>
}

function OperationsPage({ refreshKey }: { refreshKey: number }) {
  const visibleRunLimit = 20
  const [runs, setRuns] = useState<AggregationRun[]>([])
  const [history, setHistory] = useState<AlertHistory[]>([])
  const [running, setRunning] = useState(false)
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(true)
  const [dataStatus, setDataStatus] = useState<DataStatus | null>(null)
  const load = () => { setLoading(true); setError(''); return Promise.all([api.runs(), api.history(), api.dataStatus()]).then(([r, h, status]) => { setRuns(r); setHistory(h); setDataStatus(status) }).catch((e) => setError(errorMessage(e))).finally(() => setLoading(false)) }
  useEffect(() => { void load() }, [refreshKey])
  const runNow = () => { setRunning(true); setError(''); api.runAggregation().then(() => load()).catch((e) => setError(errorMessage(e))).finally(() => setRunning(false)) }
  const visibleRuns = runs.slice(0, visibleRunLimit)
  const runMeta = runs.length > visibleRunLimit ? `最近 ${visibleRuns.length} / 共 ${runs.length} 次执行` : `${runs.length} 次执行`
  return <>
    <PageIntro eyebrow="运营管理 · 任务状态" title="任务与记录" description="确认每一条数据链路都在稳定运行，并保留可追溯的处理记录。" actions={<div className="intro-actions"><button className="ghost-button" onClick={() => void load()} disabled={loading}><RefreshCw size={15} className={loading ? 'spin' : ''} /> {loading ? '正在读取' : '刷新记录'}</button><button className="primary-button" onClick={runNow} disabled={running}>{running ? <RefreshCw className="spin" size={15} /> : <Activity size={15} />} {running ? '执行中…' : '立即执行聚合'}</button></div>} />
    {error && <ErrorStrip message={error} />}
    <div className="ops-health-grid"><div className="panel ops-health-card"><span className="eyebrow">链路状态</span><div className="health-big"><span className="live-dot" /><strong>{dataStatus?.persistent ? `持久化链路已连接（${dataStatus.storage}）` : '演示链路已连接'}</strong></div><p>{dataStatus?.persistent ? `数据保存于 ${dataStatus.storage}，服务重启后仍可恢复。` : '数据接入、窗口聚合与告警状态保存在当前服务进程。'}</p><div className="pipeline"><PipelineStep label="数据接入" status="可用" /><i /><PipelineStep label="窗口聚合" status="每分钟" /><i /><PipelineStep label="告警规则" status="可用" /></div></div><div className="panel ops-kpi-card"><span className="eyebrow">数据源与任务</span><div className="ops-kpis"><div><strong>{dataStatus?.dataSources.length ?? '—'}</strong><span>数据源</span></div><div><strong>{dataStatus?.dataSources.reduce((sum, item) => sum + item.eventCount, 0).toLocaleString('zh-CN') ?? '—'}</strong><span>事件总数</span></div><div><strong>{runs.length ? formatNumber(runs[0].processedRows) : '—'}</strong><span>最新处理事件</span></div></div></div></div>
    <div className="operations-columns"><div className="panel table-panel"><PanelHeader title="聚合任务运行记录" meta={runMeta} action={<button className="text-link-button" onClick={() => void load()} disabled={loading}><RefreshCw size={14} className={loading ? 'spin' : ''} /> {loading ? '正在更新' : '刷新'}</button>} /><div className="table-wrap"><table><thead><tr><th>任务</th><th>窗口</th><th>状态</th><th>处理行数</th><th>耗时</th><th>完成时间</th></tr></thead><tbody>{visibleRuns.length ? visibleRuns.map((run) => <tr key={run.id}><td><strong>{run.taskName}</strong></td><td><span className="window-chip">{run.windowType}</span></td><td><span className={`job-status ${run.status}`}>{jobStatus(run.status)}</span></td><td>{formatNumber(run.processedRows)}</td><td>{run.durationMs} ms</td><td>{formatDate(run.windowEnd)}</td></tr>) : <tr><td colSpan={6}><EmptyState icon={<ServerCog size={20} />} title="还没有聚合记录" message="运行一次聚合任务后，记录会出现在这里。" /></td></tr>}</tbody></table></div></div><div className="panel history-panel"><PanelHeader title="告警处理记录" meta="最近操作" action={<NavLink to="/alerts" className="text-link">管理告警 <ArrowUpRight size={14} /></NavLink>} />{history.length ? history.slice(0, 5).map((item) => <div className="history-item" key={item.id}><div className="history-marker"><Check size={13} /></div><div><strong>告警 #{String(item.alertId).padStart(4, '0')} · {historyStatus(item.toStatus)}</strong><p>{item.comment}</p><span>{item.operator} · {formatDate(item.createdAt)}</span></div></div>) : <EmptyState icon={<Check size={20} />} title="还没有处理记录" message="告警状态变化会记录在这里。" />}</div></div>
  </>
}

function MetricCard({ label, value, unit, accent, change, icon, note }: { label: string; value: string; unit: string; accent: string; change?: number; icon: React.ReactNode; note: string }) {
  const tone = accent === 'amber' ? (change !== undefined && change >= 0 ? 'up' : 'down') : accent === 'rose' ? (change !== undefined && change <= 0 ? 'up' : 'down') : 'neutral'
  return <div className={`metric-card accent-${accent}`}><div className="metric-card-top"><span>{label}</span><span className="metric-icon">{icon}</span></div><div className="metric-value"><strong>{value}</strong><small>{unit}</small></div>{change === undefined ? <div className="metric-trend neutral"><span>{note}</span></div> : <div className={`metric-trend ${tone}`}>{change >= 0 ? <ArrowUpRight size={14} /> : <ArrowDownRight size={14} />}<strong>{Math.abs(change).toFixed(1)}%</strong><span>{note}</span></div>}</div>
}

function PanelHeader({ title, meta, action }: { title: string; meta?: string; action?: React.ReactNode }) { return <div className="panel-header"><div><h2>{title}</h2>{meta && <span>{meta}</span>}</div>{action}</div> }

function TrafficChart({ points, metric = 'vehicles', compact = false }: { points: Trend['points']; metric?: string; compact?: boolean }) {
  const values = points.map((point) => metric === 'speed' ? point.avgSpeed : metric === 'congestion' ? point.congestionIndex : point.totalVehicles)
  const option = useMemo(() => ({ animationDuration: 700, grid: { left: compact ? 8 : 12, right: 16, top: 20, bottom: compact ? 14 : 30, containLabel: !compact }, tooltip: { trigger: 'axis', backgroundColor: '#10252d', borderColor: '#23424b', textStyle: { color: '#dce8e9' }, valueFormatter: (value: number) => `${value.toLocaleString()} ${metric === 'vehicles' ? '辆' : metric === 'speed' ? 'km/h' : ''}` }, xAxis: { type: 'category', boundaryGap: false, data: points.map((point) => point.label), axisLine: { lineStyle: { color: '#29444a' } }, axisTick: { show: false }, axisLabel: { color: '#71878b', fontSize: 10, interval: compact ? 3 : 'auto' } }, yAxis: { type: 'value', splitNumber: 4, axisLabel: { color: '#71878b', fontSize: 10 }, splitLine: { lineStyle: { color: '#1d353b', type: 'dashed' } }, axisLine: { show: false } }, series: [{ data: values, type: 'line', smooth: 0.42, symbol: 'none', lineStyle: { width: compact ? 2 : 2.5, color: '#4ed1ca' }, areaStyle: { color: { type: 'linear', x: 0, y: 0, x2: 0, y2: 1, colorStops: [{ offset: 0, color: 'rgba(78,209,202,0.24)' }, { offset: 1, color: 'rgba(78,209,202,0)' }] } } }] }), [compact, metric, points, values])
  return <ReactEChartsCore echarts={echarts} option={option} style={{ height: compact ? 230 : 390, width: '100%' }} notMerge lazyUpdate />
}

function AlertRows({ alerts, detailed = false, busyAlert, onUpdate, onBusyChange }: { alerts: Alert[]; detailed?: boolean; busyAlert?: number | null; onUpdate?: () => void; onBusyChange?: (id: number | null) => void }) {
  const changeStatus = (alertId: number, action: 'acknowledge' | 'resolve') => {
    onBusyChange?.(alertId)
    return api.updateAlert(alertId, action).then(() => onUpdate?.()).catch(() => onUpdate?.()).finally(() => onBusyChange?.(null))
  }
  return <div className={`alert-rows ${detailed ? 'detailed' : ''}`}>{alerts.map((alert) => <div className="alert-row" key={alert.id}><div className={`alert-level ${alert.level}`}><AlertTriangle size={16} /></div><div className="alert-main"><div><strong>{alert.intersectionName}</strong><span className={`severity-pill ${alert.level}`}><span />{levelLabel(alert.level)}</span></div><p>{alert.message}</p><span className="alert-meta">{alert.ruleCode} · {formatDate(alert.triggeredAt)}</span></div><div className="alert-status-actions"><span className={`status-pill ${alert.status}`}>{busyAlert === alert.id ? '处理中' : alertStatus(alert.status)}</span>{detailed && alert.status !== 'resolved' && <div className="alert-actions">{alert.status === 'new' && <button disabled={busyAlert === alert.id} onClick={() => void changeStatus(alert.id, 'acknowledge')}><Check size={13} />确认</button>}<button disabled={busyAlert === alert.id} onClick={() => void changeStatus(alert.id, 'resolve')}><ShieldCheck size={13} />{busyAlert === alert.id ? '处理中' : '处理'}</button></div>}</div></div>)}</div>
}

function PipelineStep({ label, status }: { label: string; status: string }) { return <div className="pipeline-step"><span className="pipeline-icon"><Check size={14} /></span><div><strong>{label}</strong><span>{status}</span></div></div> }
function ChartSkeleton({ large = false }: { large?: boolean }) { return <div className={`skeleton-chart ${large ? 'large' : ''}`}><div /><div /><div /><div /><div /></div> }
function ListSkeleton() { return <div className="list-skeleton"><div /><div /><div /><div /></div> }
function EmptyState({ icon, title, message }: { icon: React.ReactNode; title: string; message: string }) { return <div className="empty-state"><span>{icon}</span><strong>{title}</strong><p>{message}</p></div> }
function ErrorStrip({ message }: { message: string }) { return <div className="error-strip"><AlertTriangle size={16} />{message}</div> }
function formatNumber(value: number) { return value.toLocaleString('zh-CN') }
function formatDate(value: string) { return new Date(value).toLocaleString('zh-CN', { month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hour12: false }) }
function freshnessLabel(value: string) { const minutes = Math.max(0, Math.floor((Date.now() - new Date(value).getTime()) / 60000)); return minutes < 1 ? '刚刚' : minutes < 60 ? `${minutes} min` : `${Math.floor(minutes / 60)} h` }
function metricValue(point: Trend['points'][number], metric: string) { return metric === 'speed' ? point.avgSpeed : metric === 'congestion' ? point.congestionIndex : point.totalVehicles }
function formatMetric(point: Trend['points'][number], metric: string) { return metric === 'vehicles' ? formatNumber(metricValue(point, metric)) : metricValue(point, metric).toFixed(1) }
function metricLabel(metric: string) { return metric === 'speed' ? '平均速度' : metric === 'congestion' ? '拥堵指数' : '车流量' }
function statusLabel(status: IntersectionSummary['status']) { return status === 'critical' ? '高拥堵' : status === 'watch' ? '关注' : '畅通' }
function severityForStatus(status?: IntersectionSummary['status']) { return status === 'critical' ? 'critical' : status === 'watch' ? 'warning' : 'info' }
function levelLabel(level: Alert['level']) { return level === 'critical' ? '高优先级' : level === 'warning' ? '预警' : '信息' }
function alertStatus(status: Alert['status']) { return status === 'new' ? '新建' : status === 'acknowledged' ? '已确认' : '已处理' }
function jobStatus(status: string) { return status === 'succeeded' ? '已完成' : status === 'partially_failed' ? '部分成功' : status === 'failed' ? '失败' : status === 'running' ? '执行中' : '等待中' }
function historyStatus(status: string) { return status === 'acknowledged' ? '已确认' : '已处理' }

export default App



