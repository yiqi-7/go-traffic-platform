import { createContext, useContext, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react'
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
  CloudUpload,
  Database,
  Download,
  Gauge,
  LayoutDashboard,
  ListFilter,
  Menu,
  Moon,
  MonitorPlay,
  RefreshCw,
  ServerCog,
  ShieldCheck,
  Siren,
  Sun,
  Upload,
  X,
} from 'lucide-react'
import ReactEChartsCore from 'echarts-for-react/lib/core'
import * as echarts from 'echarts/core'
import { LineChart } from 'echarts/charts'
import { GridComponent, TooltipComponent } from 'echarts/components'
import { CanvasRenderer } from 'echarts/renderers'
import { api, downloadTrafficCSV, errorMessage, subscribeToRequests } from './api'
import type { Alert, AlertHistory, AggregationRun, DataStatus, ExternalSourceStatus, ImportError, ImportJob, IntersectionSummary, Overview, Trend } from './types'
import { DirectionalBalance } from './components/DirectionalBalance'
import { SpotlightCard } from './components/SpotlightCard'
import { DataSourcesPage } from './components/DataSourcesPage'
import { MonitoringPage } from './components/MonitoringPage'
import { createTimeline } from 'animejs'
import { ThemeContext, themeStorageKey, readStoredTheme, useTheme, type ThemeMode } from './theme'

const navItems = [
  { to: '/dashboard', label: '运行总览', icon: LayoutDashboard, section: '分析看板' },
  { to: '/dashboard/trend', label: '交通趋势', icon: Activity, section: '分析看板' },
  { to: '/monitoring', label: '监控画面', icon: MonitorPlay, section: '分析看板' },
  { to: '/dashboard/intersections', label: '监测点排行', icon: BarChart3, section: '分析看板' },
  { to: '/alerts', label: '异常告警', icon: Bell, section: '分析看板' },
  { to: '/sources', label: '数据来源', icon: Database, section: '分析看板' },
  { to: '/imports', label: '数据导入', icon: CloudUpload, section: '运营后台' },
  { to: '/operations', label: '任务与记录', icon: ServerCog, section: '运营后台' },
]

type RegionContextValue = { region: string; regions: string[]; setRegion: (value: string) => void }
const RegionContext = createContext<RegionContextValue>({ region: '', regions: [], setRegion: () => undefined })
function useRegion() { return useContext(RegionContext) }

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
  const [mobileNavTrigger, setMobileNavTrigger] = useState<HTMLButtonElement | null>(null)
  const [isMobileViewport, setIsMobileViewport] = useState(false)
  const [refreshKey, setRefreshKey] = useState(0)
  const [refreshing, setRefreshing] = useState(false)
  const [announcement, setAnnouncement] = useState('')
  const [dataStatus, setDataStatus] = useState<DataStatus | null>(null)
  const [regions, setRegions] = useState<string[]>([])
  const [region, setRegionState] = useState(() => {
    try { return window.localStorage.getItem('traffic-platform-region') ?? '' }
    catch { return '' }
  })
  const [theme, setThemeState] = useState<ThemeMode>(readStoredTheme)
  const [statusError, setStatusError] = useState(false)
  const sidebarRef = useRef<HTMLElement>(null)
  const mainRef = useRef<HTMLElement>(null)
  const mobileNavWasOpen = useRef(false)
  // The page owns source-specific status. Keep the global header to one short
  // request state so the same source/expiry copy is not repeated everywhere.
  const syncLabel = refreshing ? '更新中' : statusError ? '状态异常' : !dataStatus ? '加载中' : '已同步'
  const refreshData = () => {
    setRefreshing(true)
    setAnnouncement('正在请求最新数据')
    setRefreshKey((value) => value + 1)
  }

  useEffect(() => subscribeToRequests((busy) => { setRefreshing(busy); setAnnouncement(busy ? '正在更新数据' : '数据请求结束，请查看页面状态') }), [])

  useEffect(() => {
    let active = true
    Promise.all([api.dataStatus(), api.regions()]).then(([status, nextRegions]) => { if (active) { setDataStatus(status); setRegions(nextRegions); setStatusError(false) } }).catch(() => { if (active) setStatusError(true) })
    return () => { active = false }
  }, [refreshKey])

  const setRegion = (value: string) => {
    setRegionState(value)
    try {
      if (value) window.localStorage.setItem('traffic-platform-region', value)
      else window.localStorage.removeItem('traffic-platform-region')
    } catch {
      // Filtering still works for this session when storage is unavailable.
    }
  }

  const setTheme = (value: ThemeMode) => {
    setThemeState(value)
    try {
      window.localStorage.setItem(themeStorageKey, value)
    } catch {
      // Theme state still applies for this session when storage is unavailable.
    }
  }

  useLayoutEffect(() => {
    document.documentElement.dataset.theme = theme
    document.documentElement.style.colorScheme = theme
    document.querySelector('meta[name="theme-color"]')?.setAttribute('content', theme === 'light' ? '#f8fafc' : '#0c0b10')
  }, [theme])

  // The persisted value may have been written by an older monitoring-page
  // camera filter. Keep only regions that the metric API actually supports;
  // otherwise every metric page would make valid requests with no matching
  // events and look blank after a refresh.
  useEffect(() => {
    if (!regions.length || !region) return
    const canonical = regions.find((item) => item.trim().toLocaleLowerCase() === region.trim().toLocaleLowerCase())
    if (!canonical) {
      setRegion('')
    } else if (canonical !== region) {
      setRegion(canonical)
    }
  }, [regions, region])

  useEffect(() => {
    const refreshVisibleData = () => {
      if (document.visibilityState === 'visible') setRefreshKey((value) => value + 1)
    }
    const timer = window.setInterval(refreshVisibleData, 30000)
    document.addEventListener('visibilitychange', refreshVisibleData)
    return () => {
      window.clearInterval(timer)
      document.removeEventListener('visibilitychange', refreshVisibleData)
    }
  }, [])

  useEffect(() => {
    const media = window.matchMedia('(max-width: 800px)')
    const update = () => setIsMobileViewport(media.matches)
    update()
    media.addEventListener('change', update)
    return () => media.removeEventListener('change', update)
  }, [])

  useEffect(() => {
    if (!isMobileViewport) setMobileNavOpen(false)
  }, [isMobileViewport])

  useEffect(() => {
    if (!mobileNavOpen || !isMobileViewport) return undefined
    mobileNavWasOpen.current = true
    const previousOverflow = document.body.style.overflow
    document.body.style.overflow = 'hidden'
    mainRef.current?.toggleAttribute('inert', true)
    const focusFirstLink = window.requestAnimationFrame(() => {
      sidebarRef.current?.querySelector<HTMLElement>('a[href], button:not([disabled])')?.focus()
    })
    const close = (event: KeyboardEvent) => {
      const focusable = sidebarRef.current ? Array.from(sidebarRef.current.querySelectorAll<HTMLElement>('a[href], button:not([disabled]), [tabindex]:not([tabindex="-1"])')) : []
      if (event.key === 'Escape') {
        event.preventDefault()
        setMobileNavOpen(false)
        mobileNavTrigger?.focus()
        return
      }
      if (event.key !== 'Tab' || focusable.length === 0) return
      const first = focusable[0]
      const last = focusable[focusable.length - 1]
      if (event.shiftKey && document.activeElement === first) {
        event.preventDefault()
        last.focus()
      } else if (!event.shiftKey && document.activeElement === last) {
        event.preventDefault()
        first.focus()
      }
    }
    document.addEventListener('keydown', close)
    return () => {
      window.cancelAnimationFrame(focusFirstLink)
      document.removeEventListener('keydown', close)
      document.body.style.overflow = previousOverflow
      mainRef.current?.toggleAttribute('inert', false)
    }
  }, [mobileNavOpen, isMobileViewport, mobileNavTrigger])

  useEffect(() => {
    if (mobileNavOpen || !mobileNavWasOpen.current) return
    mobileNavWasOpen.current = false
    window.requestAnimationFrame(() => mobileNavTrigger?.focus())
  }, [mobileNavOpen, mobileNavTrigger])

  useEffect(() => {
    setMobileNavOpen(false)
    if (isMobileViewport && document.activeElement?.closest('#primary-sidebar')) {
      window.requestAnimationFrame(() => {
        const heading = mainRef.current?.querySelector<HTMLElement>('h1')
        heading?.focus()
      })
    }
  }, [location.pathname])

  useEffect(() => {
    if (window.matchMedia('(prefers-reduced-motion: reduce)').matches) return undefined
    const intro = createTimeline({ defaults: { ease: 'out(4)', duration: 160 } })
    intro.add('.page-wrap > *', { opacity: [0, 1], y: [4, 0] }, 0)
    return () => { intro.cancel() }
  }, [location.pathname])

  const nextTheme = theme === 'dark' ? 'light' : 'dark'
  return (
    <ThemeContext.Provider value={{ theme, setTheme }}>
    <div className="app-shell">
      <aside ref={sidebarRef} id="primary-sidebar" className={`sidebar ${mobileNavOpen ? 'is-open' : ''}`} role={isMobileViewport && mobileNavOpen ? 'dialog' : undefined} aria-modal={isMobileViewport && mobileNavOpen ? true : undefined} aria-label="主导航" aria-hidden={isMobileViewport && !mobileNavOpen ? true : undefined}>
        <div className="brand-lockup">
          <div className="brand-mark"><span /><span /><span /></div>
          <div><div className="brand-name">潮汐</div><div className="brand-subtitle">交通运行分析</div></div>
        </div>
        <nav className="side-nav">
          <div className="nav-group-label">分析看板</div>
          {navItems.filter((item) => item.section === '分析看板').map((item) => <SidebarLink key={item.to} item={item} onClick={() => setMobileNavOpen(false)} tabIndex={isMobileViewport && !mobileNavOpen ? -1 : undefined} />)}
          <div className="nav-group-label nav-group-spaced">运营后台</div>
          {navItems.filter((item) => item.section === '运营后台').map((item) => <SidebarLink key={item.to} item={item} onClick={() => setMobileNavOpen(false)} tabIndex={isMobileViewport && !mobileNavOpen ? -1 : undefined} />)}
        </nav>
      </aside>
      {mobileNavOpen && <button className="sidebar-scrim" tabIndex={-1} aria-label="关闭导航" onClick={() => { setMobileNavOpen(false); mobileNavTrigger?.focus() }} />}
      <main ref={mainRef} className="main-content">
        <header className="topbar">
          <button ref={setMobileNavTrigger} className="mobile-menu" aria-label="打开导航" aria-expanded={mobileNavOpen} aria-controls="primary-sidebar" onClick={() => setMobileNavOpen(true)}><Menu size={21} /></button>
          <div className="topbar-actions"><button type="button" className="theme-toggle" aria-label={`切换到${nextTheme === 'light' ? '白天' : '黑夜'}模式`} title={`切换到${nextTheme === 'light' ? '白天' : '黑夜'}模式`} aria-pressed={theme === 'light'} onClick={() => setTheme(nextTheme)}>{theme === 'dark' ? <Sun size={17} strokeWidth={1.8} /> : <Moon size={17} strokeWidth={1.8} />}<span className="theme-toggle-label">{theme === 'dark' ? '白天' : '黑夜'}</span></button><label className="region-picker"><span>指标区域</span><select aria-label="选择交通指标区域" value={region} onChange={(event) => setRegion(event.target.value)}><option value="">全部指标区域</option>{region && !regions.includes(region) && <option value={region}>{region}</option>}{regions.map((item) => <option key={item} value={item}>{item}</option>)}</select></label><span className={`last-sync ${statusError ? 'source-sync-warning' : ''}`}><span className={`sync-dot ${refreshing ? 'is-refreshing' : ''}`} />{syncLabel}</span><button className={`icon-button ${refreshing ? 'is-refreshing' : ''}`} aria-label="刷新当前页面数据" onClick={refreshData} disabled={refreshing}><RefreshCw size={17} /></button></div>
        </header>
        <div className="sr-only" role="status" aria-live="polite" aria-atomic="true">{announcement || (refreshing ? '正在更新数据' : '')}</div>
        <RegionContext.Provider value={{ region, regions, setRegion }}><div className="page-wrap">
          <Routes>
            <Route path="/dashboard" element={<OverviewPage refreshKey={refreshKey} dataStatus={dataStatus} />} />
            <Route path="/dashboard/trend" element={<TrendPage refreshKey={refreshKey} />} />
            <Route path="/dashboard/intersections" element={<IntersectionsPage refreshKey={refreshKey} />} />
            <Route path="/alerts" element={<AlertsPage refreshKey={refreshKey} />} />
            <Route path="/sources" element={<DataSourcesPage refreshKey={refreshKey} region={region} />} />
            <Route path="/monitoring" element={<MonitoringPage refreshKey={refreshKey} />} />
            <Route path="/imports" element={<ImportsPage refreshKey={refreshKey} />} />
            <Route path="/operations" element={<OperationsPage refreshKey={refreshKey} />} />
            <Route path="*" element={<Navigate to="/dashboard" replace />} />
          </Routes>
        </div></RegionContext.Provider>
      </main>
    </div>
    </ThemeContext.Provider>
  )
}

function SidebarLink({ item, onClick, tabIndex }: { item: typeof navItems[number]; onClick: () => void; tabIndex?: number }) {
  const Icon = item.icon
  return <NavLink end={item.to === '/dashboard'} to={item.to} tabIndex={tabIndex} className={({ isActive }) => `side-link ${isActive ? 'active' : ''}`} onClick={onClick}><Icon size={18} strokeWidth={1.8} /><span>{item.label}</span></NavLink>
}

function PageIntro({ title, actions }: { title: string; actions?: React.ReactNode }) {
  return <div className="page-intro"><h1 tabIndex={-1}>{title}</h1>{actions && <div className="intro-actions">{actions}</div>}</div>
}

function OverviewPage({ refreshKey, dataStatus }: { refreshKey: number; dataStatus: DataStatus | null }) {
  const { region } = useRegion()
  const [overview, setOverview] = useState<Overview | null>(null)
  const [trends, setTrends] = useState<Record<string, Trend>>({})
  const [alerts, setAlerts] = useState<Alert[]>([])
  const [alertsLoaded, setAlertsLoaded] = useState(false)
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(true)
  useEffect(() => {
    let current = true
    setLoading(true)
    setError('')
    Promise.allSettled([api.overview(region), api.trend('24h', 'vehicles', undefined, undefined, undefined, region), Promise.all([api.alerts('all', 'new', undefined, undefined, 1, 3, region), api.alerts('all', 'acknowledged', undefined, undefined, 1, 3, region)]).then((groups) => groups.flat().sort((a, b) => Date.parse(b.triggeredAt) - Date.parse(a.triggeredAt)))] as const).then((results) => {
      if (!current) return
      const [overviewResult, vehicleResult, alertResult] = results
      if (overviewResult.status === 'fulfilled') setOverview(overviewResult.value)
      if (vehicleResult.status === 'fulfilled') setTrends((value) => ({ ...value, vehicles: vehicleResult.value }))
      if (alertResult.status === 'fulfilled') { setAlerts(alertResult.value); setAlertsLoaded(true) }
      const failed = results.filter((result): result is PromiseRejectedResult => result.status === 'rejected')
      if (failed.length) {
        const messages = Array.from(new Set(failed.map((result) => errorMessage(result.reason))))
        setError(messages.slice(0, 2).join('；'))
      }
      setLoading(false)
    })
    return () => { current = false }
  }, [refreshKey, region])
  const activeMetricSource = dataStatus?.activeMetricSource ?? ''
  const isDigitraffic = activeMetricSource.toLocaleLowerCase().startsWith('digitraffic-') || Boolean(dataStatus?.externalSources?.some((source) => source.name === activeMetricSource && source.kind === 'digitraffic-tms'))
  const activeSource = dataStatus?.dataSources.find((source) => source.name === dataStatus.activeMetricSource)
  const activeProvider = dataStatus?.externalSources?.find((source) => source.name === dataStatus.activeMetricSource)
  const emptyRealMode = Boolean(dataStatus && (isDigitraffic ? !activeSource?.eventCount : !dataStatus.demoEnabled && !hasIngestedEventSource(dataStatus)))
  const staleSource = Boolean(isDigitraffic && activeProvider && (!activeProvider.healthy || activeProvider.lastError?.toLowerCase().includes('stale')))
  const vehiclePoints = trends.vehicles?.points.filter((point) => point.hasData) ?? []
  const regionHasNoMetrics = Boolean(region && !loading && overview && !overview.totalVehicles && !vehiclePoints.length)
  const vehicleChange = vehiclePoints.length > 1 && vehiclePoints[0].totalVehicles > 0 ? (vehiclePoints[vehiclePoints.length - 1].totalVehicles - vehiclePoints[0].totalVehicles) / vehiclePoints[0].totalVehicles * 100 : null
  return <>
    <PageIntro title="运行总览" />
    {error && <ErrorStrip message={error} />}
    {regionHasNoMetrics && <div className="status-strip" role="status"><Database size={16} />该交通区域暂无指标数据，当前交通源尚未覆盖该区域；监控画面可在监控页单独按摄像头区域查看。</div>}
    <div className="overview-source"><Database size={15} /><span>{isDigitraffic ? `${region || '芬兰'} 官方数据` : dataStatus?.demoEnabled ? '演示数据' : hasIngestedEventSource(dataStatus) ? '已导入交通事件' : '等待交通数据接入'}</span>{staleSource && <span className="overview-source-warning">观测已过期</span>}{emptyRealMode && <NavLink to="/imports">导入 CSV <ArrowUpRight size={14} /></NavLink>}</div>
    {staleSource && <div className="sr-only" role="status">官方数据源最近一次同步已超过允许延迟，页面保留最近一次结果。</div>}
    <section className="hero-stage hero-stage-glass" aria-busy={loading || undefined}>
      <div className="hero-copy" title={overview?.countNormalized ? '不同观测窗口按小时折算后合计' : undefined}><div className="hero-number">{emptyRealMode ? '—' : overview ? formatNumber(overview.totalVehicles) : '—'}<span>{overview?.countNormalized ? '折算' : ''}{vehicleWindowUnit(overview?.windowSeconds)}</span></div><div className="hero-caption">{emptyRealMode ? '暂无可用车流' : `最近观测 ${overview?.dataFreshness ?? '读取中'}`}</div></div>
      <DirectionalBalance refreshKey={refreshKey} source={dataStatus ? dataStatus.activeMetricSource ?? '' : null} region={region} />
      <div className="hero-hotspot"><div className="hotspot-heading"><h2>重点监测方向</h2><span className={`severity-pill ${emptyRealMode ? 'info' : severityForStatus(overview?.hotspot.status)}`}>{emptyRealMode ? '暂无数据' : overview ? statusLabel(overview.hotspot.status) : '读取中'}</span></div><strong className="hotspot-name">{emptyRealMode ? '暂无观测' : overview?.hotspot.name ?? '—'}</strong>{overview?.hotspot.zone && <p>{overview.hotspot.zone}</p>}<NavLink to="/dashboard/intersections" className="hero-link">查看监测点排行 <ArrowUpRight size={15} /></NavLink></div>
    </section>
    <section className="metric-strip">
      <MetricCard label="车流变化" value={vehicleChange === null ? '—' : `${vehicleChange >= 0 ? '+' : '-'}${Math.abs(vehicleChange).toFixed(1)}`} unit="%" note={vehicleChange === null ? '观测不足或基准为零' : '过去 24 小时'} />
      <MetricCard label="平均速度" value={overview?.avgSpeed?.toFixed(1) ?? '—'} unit="km/h" note={overview?.countNormalized ? '按小时折算车数加权' : '按车辆数加权'} />
      <MetricCard label="平均拥堵分数" value={overview?.congestionIndex?.toFixed(1) ?? '—'} unit="/ 100" note="按速度推算" />
    </section>
    <section className="overview-grid editorial-grid">
      <SpotlightCard className="panel traffic-panel" spotlightColor="#5ba8ff" spotlightSize={300}><PanelHeader title="车流趋势" action={<NavLink to="/dashboard/trend" className="text-link">查看趋势 <ArrowUpRight size={14} /></NavLink>} />{trends.vehicles ? <TrafficChart points={trends.vehicles.points} unit={trends.vehicles.unit} compact height={218} /> : loading ? <ChartSkeleton /> : <EmptyState icon={<Activity size={20} />} title="暂时没有趋势数据" message="刷新页面后重试。" />}</SpotlightCard>
      <SpotlightCard className="panel alerts-panel" spotlightColor="#f0a75b" spotlightSize={240}><PanelHeader title="需要关注" meta={overview ? `${overview.activeAlerts} 条待处理` : undefined} action={<NavLink to="/alerts" className="text-link">查看告警 <ArrowUpRight size={14} /></NavLink>} />{alerts.length > 0 ? <AlertRows alerts={alerts.slice(0, 3)} /> : loading ? <ListSkeleton /> : <EmptyState icon={<Bell size={20} />} title={alertsLoaded ? '暂无待处理告警' : '告警读取失败'} message={alertsLoaded ? '目前没有需要跟进的异常。' : '请使用顶部刷新按钮重试。'} />}</SpotlightCard>
    </section>
  </>
}

function TrendPage({ refreshKey }: { refreshKey: number }) {
  const { region } = useRegion()
  const [range, setRange] = useState('24h')
  const [metric, setMetric] = useState('vehicles')
  const [trend, setTrend] = useState<Trend | null>(null)
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(true)
  useEffect(() => {
    let current = true
    setLoading(true)
    setError('')
    setTrend(null)
    api.trend(range, metric, undefined, undefined, undefined, region).then((data) => { if (current) setTrend(data) }).catch((e) => { if (current) setError(errorMessage(e)) }).finally(() => { if (current) setLoading(false) })
    return () => { current = false }
  }, [range, metric, refreshKey, region])
  const measuredPoints = trend?.points.filter((point) => point.hasData) ?? []
  const latestObservation = measuredPoints[measuredPoints.length - 1]
  const peakPoint = measuredPoints.reduce<Trend['points'][number] | undefined>((peak, point) => !peak || metricValue(point, metric) > metricValue(peak, metric) ? point : peak, undefined)
  const averageValue = measuredPoints.length ? measuredPoints.reduce((sum, point) => sum + metricValue(point, metric), 0) / measuredPoints.length : null
  const measuredDelta = measuredPoints.length > 1 && metricValue(measuredPoints[0], metric) !== 0
    ? (metricValue(measuredPoints[measuredPoints.length - 1], metric) - metricValue(measuredPoints[0], metric)) / Math.abs(metricValue(measuredPoints[0], metric)) * 100
    : null
  return <>
    <PageIntro title="交通趋势" actions={<div className="segmented-control" role="group" aria-label="选择统计范围">{[['6h', '6 小时'], ['24h', '24 小时'], ['7d', '7 天']].map(([value, label]) => <button type="button" key={value} className={range === value ? 'selected' : ''} aria-pressed={range === value} onClick={() => setRange(value)}>{label}</button>)}</div>} />
    {error && <ErrorStrip message={error} />}
    <div className="trend-toolbar"><div className="metric-tabs" role="group" aria-label="选择分析指标">{[['vehicles', '车流量', Activity], ['speed', '平均速度', Gauge], ['congestion', '拥堵分数（速度推算）', Siren]].map(([value, label, Icon]) => { const MetricIcon = Icon as typeof Activity; return <button type="button" key={value as string} className={metric === value ? 'active' : ''} aria-pressed={metric === value} onClick={() => setMetric(value as string)}><MetricIcon size={17} />{label as string}</button> })}</div></div>
    <div className="panel trend-main-panel" aria-busy={loading || undefined}>{trend ? measuredPoints.length ? <><div className="chart-hero-stat"><div><span>{metricLabel(metric)}</span><strong>{latestObservation ? formatMetric(latestObservation, metric) : '—'}</strong><small>{trend.unit}</small></div>{measuredDelta !== null ? <div className={`trend-delta ${measuredDelta >= 0 ? 'positive' : 'negative'}`}>{measuredDelta >= 0 ? <ArrowUpRight size={15} /> : <ArrowDownRight size={15} />} {Math.abs(measuredDelta).toFixed(1)}% <span>已采集区间变化</span></div> : <span className="chart-note">观测不足或基准为零，暂不计算变化率</span>}</div><p className="chart-observed-at">最近观测 {latestObservation?.label}</p><TrafficChart points={trend.points} metric={metric} unit={trend.unit} /></> : <EmptyState icon={<Activity size={20} />} title={region ? `${region}暂无交通指标` : '当前范围暂无观测'} message={region ? '请切换交通区域，或前往监控页按摄像头区域查看画面。' : '接入观测后显示趋势。'} /> : loading ? <ChartSkeleton large /> : <EmptyState icon={<Activity size={20} />} title="趋势读取失败" message="请使用顶部刷新按钮重试。" />}</div>
    <div className="trend-insights"><div className="panel insight-card"><h2>观测峰值</h2><strong>{peakPoint ? formatMetric(peakPoint, metric) : '—'} {trend?.unit ?? ''}</strong><p>{peakPoint ? peakPoint.label : '暂无数据'}</p></div><div className="panel insight-card"><h2>窗口均值</h2><strong>{averageValue === null ? '—' : `${averageValue.toFixed(1)} ${trend?.unit ?? ''}`}</strong><p>{averageValue === null ? '暂无数据' : '有效观测'}</p></div></div>
  </>
}

function IntersectionsPage({ refreshKey }: { refreshKey: number }) {
  const { region } = useRegion()
  const [items, setItems] = useState<IntersectionSummary[]>([])
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(true)
  const [focusOnly, setFocusOnly] = useState(false)
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(20)
  const [pageInput, setPageInput] = useState('1')
  const load = () => {
    setLoading(true)
    setError('')
    return api.intersections(0, undefined, undefined, region).then((nextItems) => { setItems(nextItems); setPage(1); setPageInput('1') }).catch((e) => setError(errorMessage(e))).finally(() => setLoading(false))
  }
  useEffect(() => { void load() }, [refreshKey, region])
  const visibleItems = focusOnly ? items.filter((item) => item.status !== 'stable') : items
  const pageCount = Math.max(1, Math.ceil(visibleItems.length / pageSize))
  const boundedPage = Math.min(page, pageCount)
  const pageItems = visibleItems.slice((boundedPage - 1) * pageSize, boundedPage * pageSize)
  const rangeStart = visibleItems.length ? (boundedPage - 1) * pageSize + 1 : 0
  const rangeEnd = Math.min(boundedPage * pageSize, visibleItems.length)
  const goToPage = (nextPage: number) => {
    const bounded = Math.min(pageCount, Math.max(1, nextPage))
    setPage(bounded)
    setPageInput(String(bounded))
  }
  useEffect(() => { if (page > pageCount) setPage(pageCount); setPageInput(String(Math.min(page, pageCount))) }, [page, pageCount])
  return <>
    <PageIntro title="监测点排行" actions={<button className="ghost-button" type="button" aria-pressed={focusOnly} onClick={() => { setFocusOnly((value) => !value); setPage(1) }}><ListFilter size={15} /> {focusOnly ? '显示全部监测点' : '只看需要关注'} <ChevronRight size={14} /></button>} />
    {error && <ErrorStrip message={error} />}
    <div className="rank-summary"><div><span>需关注</span><strong className="text-rose">{loading && !items.length ? '—' : items.filter((item) => item.status !== 'stable').length} <small>个</small></strong></div><div><span>平均拥堵分数</span><strong>{items.length ? (items.reduce((sum, item) => sum + item.congestionIndex, 0) / items.length).toFixed(1) : '—'}</strong></div><div><span>最近更新</span><strong className="text-cyan">{items.length ? freshnessLabel(items[0].updatedAt) : '—'}</strong></div></div>
    <div className="panel table-panel" aria-busy={loading || undefined}><PanelHeader title="监测点列表" meta={visibleItems.length ? `第 ${rangeStart}–${rangeEnd} 项` : undefined} /><div className="table-wrap desktop-records"><table><thead><tr><th>排名</th><th>监测点</th><th>区域</th><th>拥堵分数（速度推算）</th><th>观测车数</th><th>平均速度</th><th>状态</th></tr></thead><tbody>{pageItems.map((item) => <tr key={item.intersectionId}><td><span className={`rank-num ${item.rank <= 3 ? 'top' : ''}`}>{String(item.rank).padStart(2, '0')}</span></td><td><div className="intersection-name"><div className="intersection-label"><strong>{item.name}</strong><span>{item.intersectionId}</span></div></div></td><td><span className="zone-label">{item.zone}</span></td><td><div className="index-cell"><strong className={item.status === 'critical' ? 'text-rose' : item.status === 'watch' ? 'text-amber' : ''}>{item.congestionIndex.toFixed(1)}</strong><div className="micro-progress"><i style={{ width: `${item.congestionIndex}%` }} className={item.status} /></div></div></td><td title={vehicleWindowUnit(item.windowSeconds)}>{formatNumber(item.totalVehicles)} <span className="muted-unit">{vehicleWindowUnit(item.windowSeconds)}</span></td><td>{item.avgSpeed.toFixed(1)} <span className="muted-unit">km/h</span></td><td><span className={`status-pill ${item.status}`}>{statusLabel(item.status)}</span></td></tr>)}</tbody></table></div><div className="mobile-intersection-list">{pageItems.map((item) => <article className="mobile-intersection" key={item.intersectionId}><div className="mobile-record-heading"><span className={`rank-num ${item.rank <= 3 ? 'top' : ''}`}>#{String(item.rank).padStart(2, '0')}</span><span className={`status-pill ${item.status}`}>{statusLabel(item.status)}</span></div><div className="intersection-label mobile-intersection-label"><strong>{item.name}</strong><span>{item.zone} · {item.intersectionId}</span></div><div className="mobile-intersection-stats"><span>拥堵分数（速度推算） <strong className={item.status === 'critical' ? 'text-rose' : item.status === 'watch' ? 'text-amber' : ''}>{item.congestionIndex.toFixed(1)}</strong></span><span>观测车数 <strong>{formatNumber(item.totalVehicles)} {vehicleWindowUnit(item.windowSeconds)}</strong></span><span>平均速度 <strong>{item.avgSpeed.toFixed(1)} km/h</strong></span></div></article>)}</div>{visibleItems.length === 0 && <EmptyState icon={<BarChart3 size={20} />} title={loading ? "正在读取监测数据" : focusOnly ? "没有需要关注的方向" : region ? `${region}暂无交通指标` : "暂无监测数据"} message={loading ? "请稍候。" : focusOnly ? "切换筛选查看全部监测点。" : region ? "请切换交通区域，或前往监控页按摄像头区域查看画面。" : "接入观测后显示。"} />}<div className="pagination-bar intersections-pagination"><span>共 {visibleItems.length} 个 · 第 {boundedPage} / {pageCount} 页</span><div><select aria-label="监测点每页显示数量" value={pageSize} onChange={(event) => { setPage(1); setPageInput('1'); setPageSize(Number(event.target.value)) }}><option value={10}>10 个</option><option value={20}>20 个</option><option value={50}>50 个</option><option value={100}>100 个</option></select><label className="sr-only" htmlFor="intersections-page-input">跳转页码</label><input className="pagination-page-input" id="intersections-page-input" inputMode="numeric" pattern="[0-9]*" value={pageInput} aria-label="输入监测点排行页码并按回车跳转" onChange={(event) => setPageInput(event.target.value.replace(/\D/g, ''))} onKeyDown={(event) => { if (event.key === 'Enter') goToPage(Number(pageInput) || 1) }} onBlur={() => setPageInput(String(boundedPage))} /><button className="ghost-button" aria-label="监测点排行上一页" disabled={boundedPage <= 1 || loading} onClick={() => goToPage(boundedPage - 1)}>上一页</button><button className="ghost-button" aria-label="监测点排行下一页" disabled={boundedPage >= pageCount || loading} onClick={() => goToPage(boundedPage + 1)}>下一页</button></div></div></div>
  </>
}

function AlertsPage({ refreshKey }: { refreshKey: number }) {
  const { region } = useRegion()
  const [level, setLevel] = useState('all')
  const [status, setStatus] = useState('all')
  const [alerts, setAlerts] = useState<Alert[]>([])
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(20)
  const [pages, setPages] = useState(0)
  const [total, setTotal] = useState(0)
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(true)
  const [busyAlert, setBusyAlert] = useState<number | null>(null)
  const [actionMessage, setActionMessage] = useState('')
  const [actionAlert, setActionAlert] = useState<{ alert: Alert; action: 'acknowledge' | 'resolve' } | null>(null)
  const load = () => {
    setLoading(true)
    setError('')
    return api.alertsPage(level, status, page, pageSize, region).then((result) => {
      setAlerts(result.items)
      setPages(result.pages)
      setTotal(result.total)
      if (result.pages > 0 && page > result.pages) setPage(result.pages)
    }).catch((e) => setError(errorMessage(e))).finally(() => setLoading(false))
  }
  useEffect(() => { void load() }, [level, status, page, pageSize, refreshKey, region])
  return <>
    <PageIntro title="异常告警" />
    {error && <ErrorStrip message={error} />}
    {actionMessage && <div className="success-strip" role="status" aria-live="polite" aria-atomic="true"><Check size={16} />{actionMessage}</div>}
    <div className="panel alerts-table-panel"><div className="filter-row"><div className="filter-tabs">{[['all', '全部'], ['critical', '高优先级'], ['warning', '预警'], ['info', '信息']].map(([value, label]) => <button type="button" key={value} className={level === value ? 'active' : ''} aria-pressed={level === value} onClick={() => { setPage(1); setLevel(value) }}>{label}</button>)}</div><select aria-label="选择告警状态" value={status} onChange={(event) => { setPage(1); setStatus(event.target.value) }}><option value="all">全部状态</option><option value="new">新建</option><option value="acknowledged">已确认</option><option value="resolved">已处理</option></select></div><>{alerts.length ? <AlertRows alerts={alerts} detailed busyAlert={busyAlert} onAction={setActionAlert} /> : loading ? <ListSkeleton /> : <EmptyState icon={<Bell size={20} />} title={region ? `${region}暂无告警` : "暂无告警"} message={region ? "请切换交通区域，或前往监控页按摄像头区域查看画面。" : "当前没有需要处理的异常。"} />}</><div className="pagination-bar"><span>共 {total} 条 · 第 {page} / {Math.max(pages, 1)} 页</span><div><select aria-label="每页显示条数" value={pageSize} onChange={(event) => { setPage(1); setPageSize(Number(event.target.value)) }}><option value={10}>10 条</option><option value={20}>20 条</option><option value={50}>50 条</option></select><button className="ghost-button" aria-label="上一页" disabled={page <= 1 || loading} onClick={() => setPage((value) => value - 1)}>上一页</button><button className="ghost-button" aria-label="下一页" disabled={page >= pages || loading} onClick={() => setPage((value) => value + 1)}>下一页</button></div></div></div>
    {actionAlert && <AlertActionDialog alert={actionAlert.alert} action={actionAlert.action} onCancel={() => setActionAlert(null)} onBusyChange={setBusyAlert} onComplete={() => { setActionMessage(`告警 #${String(actionAlert.alert.id).padStart(4, '0')} 已${actionAlert.action === 'acknowledge' ? '确认' : '处理'}`); setActionAlert(null); void load() }} />}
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
  const toggleJobDetails = (job: ImportJob) => {
    const next = expandedJob === job.id ? null : job.id
    setExpandedJob(next)
    if (next !== null && !errorDetails[job.id]) {
      void api.importErrors(job.id).then((items) => setErrorDetails((value) => ({ ...value, [job.id]: items }))).catch((e) => setError(errorMessage(e)))
    }
  }
  return <>
    <PageIntro title="数据导入" actions={<button type="button" className="ghost-button" onClick={() => downloadTrafficCSV()}><Download size={15} /> 导出当前有效数据</button>} />
    {error && <ErrorStrip message={error} />}{message && <div className="success-strip" role="status" aria-live="polite" aria-atomic="true"><Check size={16} /> {message}<button aria-label="关闭导入结果" onClick={() => setMessage('')}><X size={14} /></button></div>}
    <label className={`upload-zone ${dragging ? 'dragging' : ''} ${uploading ? 'is-uploading' : ''}`} aria-busy={uploading || undefined} onDragOver={(event) => { event.preventDefault(); if (!uploading) setDragging(true) }} onDragLeave={() => setDragging(false)} onDrop={(event) => { event.preventDefault(); setDragging(false); if (!uploading) submit(event.dataTransfer.files[0]) }}><input type="file" accept=".csv,text/csv" aria-describedby="upload-hint" disabled={uploading} onChange={(event) => { submit(event.target.files?.[0]); event.currentTarget.value = '' }} /><div className="upload-icon">{uploading ? <RefreshCw className="spin" size={22} /> : <Upload size={22} />}</div><strong>{uploading ? '正在处理文件' : '拖拽 CSV 文件到这里'}</strong><span id="upload-hint">{uploading ? '正在校验并写入时间线' : <>或 <em>选择本地文件</em> · UTF-8 · 最大 20 MB</>}</span></label><details className="upload-fields"><summary>查看字段要求</summary><small>intersection_id · event_time · vehicle_count · avg_speed · source</small></details>
    <div className="panel table-panel jobs-panel" aria-busy={loading || undefined}><PanelHeader title="导入任务" meta={jobs.length ? `${jobs.length} 条任务` : undefined} /><div className="table-wrap desktop-records"><table><thead><tr><th>任务</th><th>文件名</th><th>状态</th><th>进度</th><th>总行数</th><th>成功 / 失败</th><th>创建时间</th><th /></tr></thead><tbody>{jobs.length ? jobs.map((job) => <Fragment key={job.id}><tr><td><span className="job-id">IMP-{String(job.id).padStart(4, '0')}</span></td><td><strong>{job.filename}</strong></td><td><span className={`job-status ${job.status}`}>{jobStatus(job.status)}</span></td><td>{job.status === 'running' ? `${job.progress}%` : job.progress ? `${job.progress}%` : '—'}</td><td>{job.totalRows}</td><td><span className="text-cyan">{job.successRows}</span> / <span className={job.failedRows ? 'text-rose' : ''}>{job.failedRows}</span></td><td>{formatDate(job.createdAt)}</td><td><button className="row-more" aria-label={`查看 ${job.filename} 错误明细`} aria-expanded={expandedJob === job.id} onClick={() => toggleJobDetails(job)}><ChevronRight size={16} /></button></td></tr>{expandedJob === job.id && <tr><td colSpan={8}><ImportErrors job={job} errors={errorDetails[job.id]} /></td></tr>}</Fragment>) : <tr><td colSpan={8}><EmptyState icon={<CloudUpload size={20} />} title="还没有导入任务" message="上传 CSV 后在这里查看处理结果。" /></td></tr>}</tbody></table></div><div className="mobile-record-list">{jobs.length ? jobs.map((job) => <ImportJobCard key={job.id} job={job} expanded={expandedJob === job.id} errors={errorDetails[job.id]} onToggle={() => toggleJobDetails(job)} />) : <EmptyState icon={<CloudUpload size={20} />} title="还没有导入任务" message="上传 CSV 后在这里查看处理结果。" />}</div></div>
  </>
}

function ImportErrors({ job, errors }: { job: ImportJob; errors?: ImportError[] }) {
  return <div className="import-errors">{errors?.length ? errors.map((item) => <div key={item.rowNumber}><strong>第 {item.rowNumber} 行</strong><span>{item.rawContent ? `${item.rawContent} · ` : ''}{item.message}</span></div>) : <span>{job.errorMessage ?? (job.failedRows ? '正在读取错误明细。' : '该任务没有错误行。')}</span>}</div>
}

function ImportJobCard({ job, expanded, errors, onToggle }: { job: ImportJob; expanded: boolean; errors?: ImportError[]; onToggle: () => void }) {
  return <article className="mobile-record">
    <div className="mobile-record-heading"><span className="job-id">IMP-{String(job.id).padStart(4, '0')}</span><span className={`job-status ${job.status}`}>{jobStatus(job.status)}</span></div>
    <strong className="mobile-record-title">{job.filename}</strong>
    <div className="mobile-record-progress"><span>进度</span><strong>{job.status === 'running' || job.progress ? `${job.progress}%` : '—'}</strong></div>
    <div className="mobile-record-meta"><span>总行数 <strong>{job.totalRows}</strong></span><span>成功 / 失败 <strong><i className="text-cyan">{job.successRows}</i> / <i className={job.failedRows ? 'text-rose' : ''}>{job.failedRows}</i></strong></span><span>创建时间 <strong>{formatDate(job.createdAt)}</strong></span></div>
    <button type="button" className="mobile-record-toggle" aria-expanded={expanded} onClick={onToggle}>{expanded ? '收起错误明细' : '查看错误明细'}<ChevronRight size={16} /></button>
    {expanded && <ImportErrors job={job} errors={errors} />}
  </article>
}

function OperationsPage({ refreshKey }: { refreshKey: number }) {
  const [runs, setRuns] = useState<AggregationRun[]>([])
  const [history, setHistory] = useState<AlertHistory[]>([])
  const [running, setRunning] = useState(false)
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(true)
  const [dataStatus, setDataStatus] = useState<DataStatus | null>(null)
  const load = () => { setLoading(true); setError(''); return Promise.all([api.runs(), api.history(), api.dataStatus()]).then(([r, h, status]) => { setRuns(r); setHistory(h); setDataStatus(status) }).catch((e) => setError(errorMessage(e))).finally(() => setLoading(false)) }
  useEffect(() => { void load() }, [refreshKey])
  const runNow = () => { setRunning(true); setError(''); api.runAggregation().then(() => load()).catch((e) => setError(errorMessage(e))).finally(() => setRunning(false)) }
  const visibleRuns = runs.slice(0, 8)
  const runMeta = runs.length > visibleRuns.length ? `最近 ${visibleRuns.length} / 共 ${runs.length} 次执行` : undefined
  return <>
    <PageIntro title="任务与记录" actions={<button className="primary-button" onClick={runNow} disabled={running}>{running ? <RefreshCw className="spin" size={15} /> : <Activity size={15} />} {running ? '执行中…' : '立即执行聚合'}</button>} />
    {error && <ErrorStrip message={error} />}
    <div className="ops-health-grid" aria-busy={loading || undefined}><div className="panel ops-health-card"><h2>服务状态</h2><div className="health-big"><span className="live-dot" /><strong>{!dataStatus ? '读取中' : dataStatus.persistent ? `${dataStatus.storage} · 已持久化` : '内存存储'}</strong></div>{dataStatus && !dataStatus.persistent && <p>服务重启后记录会清空。</p>}</div><div className="panel ops-kpi-card"><h2>运行质量</h2><div className="ops-kpis"><div><strong>{dataStatus?.requestCount ?? '—'}</strong><span>业务请求</span></div><div><strong className={dataStatus?.requestErrors ? 'text-rose' : 'text-cyan'}>{dataStatus ? `${dataStatus.requestErrors}/${dataStatus.requestCount}` : '—'}</strong><span>错误 / 请求</span></div><div><strong>{dataStatus?.dashboardLatencyMs ? `${dataStatus.dashboardLatencyMs.toFixed(1)} ms` : '—'}</strong><span>看板平均耗时</span></div></div></div></div>
    <details className="ops-disclosure" open={Boolean(dataStatus?.eventRejected || dataStatus?.aggregationFailed || dataStatus?.externalSources?.some((source) => source.lastError))}><summary><span>数据质量与接入状态</span><small>{(dataStatus?.eventRejected ?? 0) + (dataStatus?.aggregationFailed ?? 0) ? `${(dataStatus?.eventRejected ?? 0) + (dataStatus?.aggregationFailed ?? 0)} 项质量异常` : '查看详情'}</small></summary><div className="panel ops-detail-card"><div className="ops-splits"><div><span>拒绝事件</span><strong>{dataStatus?.eventRejected ?? 0}</strong></div><div><span>聚合失败</span><strong>{dataStatus?.aggregationFailed ?? 0}</strong></div>{dataStatus?.externalSources?.map((source) => <div key={`external-${source.name}`}><span>{sourceDisplayName(source.name, source.kind)}</span><strong>{externalStatusLabel(source)}</strong></div>)}</div></div></details>
    <div className="operations-columns"><div className="panel table-panel"><PanelHeader title="聚合任务运行记录" meta={runMeta} /><div className="table-wrap desktop-records"><table><thead><tr><th>任务</th><th>窗口</th><th>状态</th><th>处理行数</th><th>耗时</th><th>完成时间</th></tr></thead><tbody>{visibleRuns.length ? visibleRuns.map((run) => <tr key={run.id}><td><strong>{run.taskName}</strong></td><td><span className="window-chip">{run.windowType}</span></td><td><span className={`job-status ${run.status}`}>{jobStatus(run.status)}</span></td><td>{formatNumber(run.processedRows)}</td><td>{run.durationMs} ms</td><td>{formatDate(run.windowEnd)}</td></tr>) : <tr><td colSpan={6}><EmptyState icon={<ServerCog size={20} />} title="还没有聚合记录" message="运行一次聚合任务后，记录会出现在这里。" /></td></tr>}</tbody></table></div><div className="mobile-record-list">{visibleRuns.length ? visibleRuns.map((run) => <article className="mobile-record" key={run.id}><div className="mobile-record-heading"><span className="window-chip">{run.windowType}</span><span className={`job-status ${run.status}`}>{jobStatus(run.status)}</span></div><strong className="mobile-record-title">{run.taskName}</strong><div className="mobile-record-meta"><span>处理行数 <strong>{formatNumber(run.processedRows)}</strong></span><span>耗时 <strong>{run.durationMs} ms</strong></span><span>完成时间 <strong>{formatDate(run.windowEnd)}</strong></span></div></article>) : <EmptyState icon={<ServerCog size={20} />} title="还没有聚合记录" message="运行一次聚合任务后，记录会出现在这里。" />}</div></div><div className="panel history-panel"><PanelHeader title="告警处理记录" action={<NavLink to="/alerts" className="text-link">管理告警 <ArrowUpRight size={14} /></NavLink>} />{history.length ? history.slice(0, 5).map((item) => <div className="history-item" key={item.id}><div className="history-marker"><Check size={13} /></div><div><strong>告警 #{String(item.alertId).padStart(4, '0')} · {historyStatus(item.toStatus)}</strong><p>{item.comment}</p><span>{item.operator} · {formatDate(item.createdAt)}</span></div></div>) : <EmptyState icon={<Check size={20} />} title="还没有处理记录" message="告警状态变化会记录在这里。" />}</div></div>
  </>
}

function MetricCard({ label, value, unit, note }: { label: string; value: string; unit: string; note: string }) {
  return <div className="metric-card" title={note} aria-label={`${label} ${value} ${unit}`}><div className="metric-card-top">{label}</div><div className="metric-value"><strong>{value}</strong><small>{unit}</small></div></div>
}

function PanelHeader({ title, meta, action }: { title: string; meta?: string; action?: React.ReactNode }) { return <div className="panel-header"><div><h2>{title}</h2>{meta && <span>{meta}</span>}</div>{action}</div> }

function TrafficChart({ points, metric = 'vehicles', unit, compact = false, height }: { points: Trend['points']; metric?: string; unit?: string; compact?: boolean; height?: number }) {
  const { theme } = useTheme()
  const values = points.map((point) => point.hasData ? (metric === 'speed' ? point.avgSpeed : metric === 'congestion' ? point.congestionIndex : point.totalVehicles) : null)
  const option = useMemo(() => {
    const span = points.length > 1 ? Date.parse(points[points.length - 1].timestamp) - Date.parse(points[0].timestamp) : 0
    const labels = points.map((point) => trendAxisLabel(point.timestamp, span))
    const palette = theme === 'light' ? { tooltip: '#ffffff', border: '#d1d5db', text: '#0f172a', axis: '#64748b', split: '#e5e7eb', line: '#1e40af', area: 'rgba(30,64,175,.1)' } : { tooltip: '#222128', border: '#696873', text: '#f3f2f7', axis: '#504d5b', split: '#383540', line: '#cfccd9', area: 'rgba(207,204,217,.14)' }
    return { animation: !window.matchMedia('(prefers-reduced-motion: reduce)').matches, animationDuration: 160, animationDurationUpdate: 160, grid: { left: compact ? 8 : 12, right: 16, top: 20, bottom: 12, containLabel: true }, tooltip: { trigger: 'axis', backgroundColor: palette.tooltip, borderColor: palette.border, textStyle: { color: palette.text }, valueFormatter: (value: number | null) => value === null ? '未采集 / 等待历史回填' : `${value.toLocaleString()} ${unit ?? (metric === 'vehicles' ? '辆' : metric === 'speed' ? 'km/h' : '')}` }, xAxis: { type: 'category', boundaryGap: false, data: labels, axisLine: { lineStyle: { color: palette.axis } }, axisTick: { show: false }, axisLabel: { color: palette.text, fontSize: 12, interval: compact ? 3 : 'auto' } }, yAxis: { type: 'value', splitNumber: 4, axisLabel: { color: palette.text, fontSize: 12 }, splitLine: { lineStyle: { color: palette.split, type: 'dashed' } }, axisLine: { show: false } }, series: [{ data: values, type: 'line', connectNulls: true, smooth: 0.42, symbol: compact ? 'none' : 'circle', symbolSize: compact ? 0 : 5, lineStyle: { width: compact ? 2 : 2.5, color: palette.line }, areaStyle: { color: theme === 'light' ? palette.area : { type: 'linear', x: 0, y: 0, x2: 0, y2: 1, colorStops: [{ offset: 0, color: palette.area }, { offset: 1, color: 'rgba(0,0,0,0)' }] } } }] }
  }, [compact, metric, points, unit, values, theme])
  return <ReactEChartsCore echarts={echarts} option={option} style={{ height: height ?? (compact ? 230 : 390), width: '100%' }} notMerge lazyUpdate />
}

function trendAxisLabel(timestamp: string, spanMs: number) {
  const date = new Date(timestamp)
  if (Number.isNaN(date.getTime())) return ''
  const options: Intl.DateTimeFormatOptions = spanMs >= 24 * 60 * 60 * 1000
    ? { month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hour12: false }
    : { hour: '2-digit', minute: '2-digit', hour12: false }
  return date.toLocaleString('zh-CN', { ...options, timeZone: 'Asia/Shanghai' })
}

function AlertRows({ alerts, detailed = false, busyAlert, onAction }: { alerts: Alert[]; detailed?: boolean; busyAlert?: number | null; onAction?: (value: { alert: Alert; action: 'acknowledge' | 'resolve' }) => void }) {
  return <div className={`alert-rows ${detailed ? 'detailed' : ''}`}>
    {alerts.map((alert) => (
      <div className="alert-row" key={alert.id}>
        <div className={`alert-level ${alert.level}`}><AlertTriangle size={16} /></div>
        <div className="alert-main">
          <div><strong>{alert.intersectionName}</strong><span className={`severity-pill ${alert.level}`}><span />{levelLabel(alert.level)}</span></div>
          <p>{alert.message}</p>
          <span className="alert-meta">{detailed ? `${alert.ruleCode} · ` : ''}{formatDate(alert.triggeredAt)}</span>
        </div>
        <div className="alert-status-actions">
          <span className={`status-pill ${alert.status}`}>{busyAlert === alert.id ? '处理中' : alertStatus(alert.status)}</span>
          {detailed && alert.status !== 'resolved' && <div className="alert-actions">
            {alert.status === 'new' && <button disabled={busyAlert === alert.id} onClick={() => onAction?.({ alert, action: 'acknowledge' })}><Check size={13} />确认</button>}
            <button disabled={busyAlert === alert.id} onClick={() => onAction?.({ alert, action: 'resolve' })}><ShieldCheck size={13} />处理</button>
          </div>}
        </div>
      </div>
    ))}
  </div>
}

function AlertActionDialog({ alert, action, onCancel, onComplete, onBusyChange }: { alert: Alert; action: 'acknowledge' | 'resolve'; onCancel: () => void; onComplete: () => void; onBusyChange: (id: number | null) => void }) {
  const [operator, setOperator] = useState('林默')
  const [comment, setComment] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const operatorRef = useRef<HTMLInputElement>(null)
  const dialogRef = useRef<HTMLFormElement>(null)
  const returnFocusRef = useRef<HTMLElement | null>(null)
  const busyRef = useRef(false)
  const cancelRef = useRef(onCancel)
  cancelRef.current = onCancel
  busyRef.current = busy
  const actionLabel = action === 'acknowledge' ? '确认告警' : '完成处理'
  useEffect(() => {
    returnFocusRef.current = document.activeElement instanceof HTMLElement ? document.activeElement : null
    operatorRef.current?.focus()
    const close = (event: KeyboardEvent) => {
      if (event.key === 'Escape' && !busyRef.current) {
        cancelRef.current()
        return
      }
      if (event.key !== 'Tab' || !dialogRef.current) return
      const focusable = Array.from(dialogRef.current.querySelectorAll<HTMLElement>('button:not([disabled]), input:not([disabled]), textarea:not([disabled]), select:not([disabled]), [href], [tabindex]:not([tabindex="-1"])'))
      if (focusable.length === 0) return
      const first = focusable[0]
      const last = focusable[focusable.length - 1]
      if (event.shiftKey && document.activeElement === first) { event.preventDefault(); last.focus() }
      else if (!event.shiftKey && document.activeElement === last) { event.preventDefault(); first.focus() }
    }
    document.addEventListener('keydown', close)
    return () => {
      document.removeEventListener('keydown', close)
      window.requestAnimationFrame(() => {
        if (returnFocusRef.current?.isConnected) returnFocusRef.current.focus()
        else document.querySelector<HTMLElement>('.page-intro h1, .dashboard-intro h1')?.focus()
      })
    }
  }, [])
  const submit = (event: React.FormEvent) => {
    event.preventDefault()
    setError('')
    setBusy(true)
    onBusyChange(alert.id)
    api.updateAlert(alert.id, action, operator.trim(), comment.trim()).then(onComplete).catch((e) => setError(errorMessage(e))).finally(() => { setBusy(false); onBusyChange(null) })
  }
  return <div className="dialog-backdrop" role="presentation" onMouseDown={(event) => { if (event.currentTarget === event.target && !busy) onCancel() }}>
    <form ref={dialogRef} className="alert-dialog" role="dialog" aria-modal="true" aria-labelledby="alert-action-title" aria-describedby="alert-action-description" onSubmit={submit}>
      <div className="dialog-heading"><div><span>告警 #{String(alert.id).padStart(4, '0')}</span><h2 id="alert-action-title">{actionLabel}</h2></div><button type="button" className="icon-button" aria-label="关闭处理窗口" onClick={onCancel} disabled={busy}><X size={17} /></button></div>
      <p id="alert-action-description">{alert.intersectionName} · {alert.message}</p>
      {error && <div className="dialog-error" role="alert" aria-live="assertive"><AlertTriangle size={15} />{error}</div>}
      <label>操作人<input ref={operatorRef} value={operator} maxLength={80} onChange={(event) => setOperator(event.target.value)} required /></label>
      <label>处理备注<textarea value={comment} maxLength={500} rows={4} placeholder={action === 'acknowledge' ? '例如：已通知现场巡检组' : '例如：现场恢复正常，车流已回落'} onChange={(event) => setComment(event.target.value)} /></label>
      <div className="dialog-actions"><button type="button" className="ghost-button" onClick={onCancel} disabled={busy}>取消</button><button type="submit" className="primary-button" disabled={busy || !operator.trim()}>{busy ? '正在提交…' : actionLabel}</button></div>
    </form>
  </div>
}


function ChartSkeleton({ large = false }: { large?: boolean }) { return <div className={`skeleton-chart ${large ? 'large' : ''}`}><div /><div /><div /><div /><div /></div> }
function ListSkeleton() { return <div className="list-skeleton"><div /><div /><div /><div /></div> }
function EmptyState({ icon, title, message }: { icon: React.ReactNode; title: string; message: string }) { return <div className="empty-state"><span>{icon}</span><strong>{title}</strong><p>{message}</p></div> }
function ErrorStrip({ message }: { message: string }) { return <div className="error-strip" role="alert" aria-live="assertive"><AlertTriangle size={16} />{message}</div> }
function hasIngestedEventSource(status: DataStatus | null) { return Boolean(status?.dataSources.some((source) => source.name !== 'simulator' && source.eventCount > 0)) }
function sourceDisplayName(name: string, kind?: string) {
  if (kind === 'digitraffic-tms' || name.toLocaleLowerCase() === 'digitraffic-lapinjarvi') return 'Fintraffic · Digitraffic'
  if (name.toLocaleLowerCase().startsWith('digitraffic-')) return `${name.replace(/^digitraffic-/, '') || '官方'} · Digitraffic`
  return kind === 'camera-metadata' ? '摄像头元数据' : name
}
function externalStatusLabel(source: ExternalSourceStatus) { return !source.enabled ? '未启用' : !source.configured ? '未配置' : source.lastError ? '获取异常' : source.healthy ? '已连通' : '等待获取' }
function vehicleWindowUnit(seconds?: number) {
  if (!seconds || seconds <= 0) return '辆 / 观测窗口'
  if (seconds === 3600) return '辆 / 小时'
  return seconds % 60 === 0 ? `辆 / ${seconds / 60} 分钟` : `辆 / ${seconds} 秒`
}
function formatNumber(value: number) { return value.toLocaleString('zh-CN') }
function formatDate(value: string) { return new Date(value).toLocaleString('zh-CN', { month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hour12: false }) }
function freshnessLabel(value: string) { const minutes = Math.max(0, Math.floor((Date.now() - new Date(value).getTime()) / 60000)); return minutes < 1 ? '刚刚' : minutes < 60 ? `${minutes} min` : `${Math.floor(minutes / 60)} h` }
function metricValue(point: Trend['points'][number], metric: string) { return metric === 'speed' ? point.avgSpeed : metric === 'congestion' ? point.congestionIndex : point.totalVehicles }
function formatMetric(point: Trend['points'][number], metric: string) { return point.hasData ? (metric === 'vehicles' ? formatNumber(metricValue(point, metric)) : metricValue(point, metric).toFixed(1)) : '—' }
function metricLabel(metric: string) { return metric === 'speed' ? '平均速度' : metric === 'congestion' ? '拥堵分数（速度推算）' : '车流量' }
function statusLabel(status: IntersectionSummary['status']) { return status === 'critical' ? '高拥堵' : status === 'watch' ? '关注' : '畅通' }
function severityForStatus(status?: IntersectionSummary['status']) { return status === 'critical' ? 'critical' : status === 'watch' ? 'warning' : 'info' }
function levelLabel(level: Alert['level']) { return level === 'critical' ? '高优先级' : level === 'warning' ? '预警' : '信息' }
function alertStatus(status: Alert['status']) { return status === 'new' ? '新建' : status === 'acknowledged' ? '已确认' : '已处理' }
function jobStatus(status: string) { return status === 'succeeded' ? '已完成' : status === 'partially_failed' ? '部分成功' : status === 'failed' ? '失败' : status === 'running' ? '执行中' : '等待中' }
function historyStatus(status: string) { return status === 'acknowledged' ? '已确认' : '已处理' }

export default App
