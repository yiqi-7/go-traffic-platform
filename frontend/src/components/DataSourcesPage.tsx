import { useEffect, useMemo, useState } from 'react'
import { AlertTriangle, ArrowUpRight, ChevronDown, Database } from 'lucide-react'
import ReactEChartsCore from 'echarts-for-react/lib/core'
import * as echarts from 'echarts/core'
import { BarChart } from 'echarts/charts'
import { GridComponent, TooltipComponent } from 'echarts/components'
import { CanvasRenderer } from 'echarts/renderers'
import { api, errorMessage } from '../api'
import type { DigitrafficEvent, DigitrafficStation, DigitrafficTraffic } from '../types'
import './DataSourcesPage.css'
import { useTheme } from '../theme'

echarts.use([BarChart, GridComponent, TooltipComponent, CanvasRenderer])
const dateFormat = (value?: string) => value ? new Date(value).toLocaleString('zh-CN', { timeZone: 'Asia/Shanghai', year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hour12: false }) : '暂无记录'
const timeFormat = (value: string) => new Date(value).toLocaleTimeString('zh-CN', { timeZone: 'Asia/Shanghai', hour: '2-digit', minute: '2-digit', hour12: false })
const directionName = (item: DigitrafficEvent, station?: DigitrafficStation) => (item.direction === 1 ? station?.direction1 : station?.direction2) || `方向 ${item.direction}`
const windowMinutes = (item: DigitrafficEvent) => {
  const start = Date.parse(item.windowStart)
  const end = Date.parse(item.windowEnd)
  return Number.isFinite(start) && Number.isFinite(end) && end > start ? Math.round((end - start) / 60000) : null
}
const windowLabel = (minutes: number | null) => minutes ? `${minutes} 分钟窗口` : '观测窗口'

export function DataSourcesPage({ refreshKey, region = '' }: { refreshKey: number; region?: string }) {
  const { theme } = useTheme()
  const [data, setData] = useState<DigitrafficTraffic | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [now, setNow] = useState(Date.now())
  const [metric, setMetric] = useState<'flow' | 'speed'>('flow')
  useEffect(() => {
    let active = true
    const load = async () => {
      setLoading(true)
      try { const value = await api.digitraffic(); if (active) { setData(value); setError('') } }
      catch (reason) { if (active) setError(errorMessage(reason)) }
      finally { if (active) { setLoading(false); setNow(Date.now()) } }
    }
    void load()
    return () => { active = false }
  }, [refreshKey])
  const stations = useMemo(() => (data?.snapshot.stations ?? []).filter((station) => !region || station.municipality?.trim().toLocaleLowerCase() === region.trim().toLocaleLowerCase()), [data, region])
  const stationIds = useMemo(() => new Set(stations.map((station) => station.id)), [stations])
  const items = useMemo(() => [...(data?.snapshot.events ?? [])].filter((item) => !region || stationIds.has(item.stationId)).sort((a, b) => a.stationId - b.stationId || a.direction - b.direction), [data, region, stationIds])
  const stale = items.some((item) => {
    const end = Date.parse(item.windowEnd)
    const start = Date.parse(item.windowStart)
    const windowMs = Number.isFinite(start) && Number.isFinite(end) && end > start ? end - start : 5 * 60000
    return now - end > windowMs + 10 * 60000
  })
  const windowLengths = useMemo(() => Array.from(new Set(items.map(windowMinutes).filter((value): value is number => value !== null))), [items])
  const windowSummary = windowLengths.length === 1 ? windowLabel(windowLengths[0]) : windowLengths.length > 1 ? '多种观测窗口' : '观测窗口'
  const option = useMemo(() => {
    const palette = theme === 'light' ? { tooltip: '#ffffff', border: '#d1d5db', text: '#0f172a', axis: '#64748b', split: '#e5e7eb', bar: '#1e40af' } : { tooltip: '#222128', border: '#696873', text: '#f3f2f7', axis: '#c4c3cd', split: '#33313d', bar: '#d6d3e2' }
    return { animation: !window.matchMedia('(prefers-reduced-motion: reduce)').matches, animationDuration: 160, animationDurationUpdate: 160, grid: { left: 12, right: 52, top: 8, bottom: 22, containLabel: true }, tooltip: { trigger: 'axis', backgroundColor: palette.tooltip, borderColor: palette.border, textStyle: { color: palette.text }, valueFormatter: (value: number) => `${value} ${metric === 'flow' ? '辆 / 小时' : 'km/h'}` }, xAxis: { type: 'value', splitNumber: 3, axisLabel: { color: palette.axis, fontSize: 12, hideOverlap: true }, splitLine: { lineStyle: { color: palette.split, type: 'dashed' } } }, yAxis: { type: 'category', inverse: true, data: items.map((item) => `${item.stationId} · ${directionName(item, stations.find((station) => station.id === item.stationId))}`), axisLabel: { color: palette.text, fontSize: 12, width: 112, overflow: 'truncate' }, axisLine: { show: false }, axisTick: { show: false } }, series: [{ type: 'bar', barMaxWidth: 24, data: items.map((item) => metric === 'flow' ? item.flowRateKplH : item.event.avgSpeed), itemStyle: { color: palette.bar, borderRadius: [0, 3, 3, 0] }, label: { show: true, position: 'right', color: palette.text, fontSize: 12 } }] }
  }, [items, metric, stations, theme])
  const statusLabel = error ? '获取异常' : !data ? loading ? '读取中' : '等待获取' : !data.status.enabled ? '未启用' : !data.status.configured ? '未配置' : stale ? '数据已过期' : data.status.lastError ? '获取异常' : data.status.healthy && items.length ? '已接入' : '等待获取'
  return <>
    <div className="page-intro source-page-intro"><h1 tabIndex={-1}>数据来源</h1></div>
    {error && <div className="error-strip" role="alert"><AlertTriangle size={16} />{error}。请使用页面顶部的刷新按钮重试。</div>}
    <section className="panel source-detail-panel source-summary" aria-busy={loading || undefined}>
      <div className="source-heading"><div><h2>{region || '芬兰'} · 道路监测</h2><p>{stations.length ? `${stations.length} 个监测站 · ` : ''}Fintraffic 官方数据 · {windowSummary} · 每 60 秒更新</p></div><span className={`source-state ${stale || error || data?.status.lastError ? 'source-state-warning' : ''}`}>{statusLabel}</span></div>
      {(stale || data?.status.lastError) && <div className="error-strip" role="status"><AlertTriangle size={16} />{stale ? `观测窗口结束超过允许延迟（窗口时长 + 10 分钟），${data?.status.lastError ? '上游数据暂未更新。' : ''}以下保留最近一次成功获取的结果，请勿作为当前路况。` : `上游数据暂未更新：${data?.status.lastError}${items.length > 0 ? '。以下为最近一次成功获取的观测。' : ''}`}</div>}
      <div className="source-chart-heading"><h3>各方向最新观测</h3><div className="segmented-control" role="group" aria-label="选择原始观测指标"><button type="button" className={metric === 'flow' ? 'selected' : ''} aria-pressed={metric === 'flow'} onClick={() => setMetric('flow')}>流率 · 辆 / 小时</button><button type="button" className={metric === 'speed' ? 'selected' : ''} aria-pressed={metric === 'speed'} onClick={() => setMetric('speed')}>速度 · km/h</button></div></div>
      {items.length > 0 ? <div className="source-chart" role="img" tabIndex={0} aria-label={`${items.length} 个监测方向的${metric === 'flow' ? '原始流率' : '平均速度'}条形图，可滚动查看，精确数值可展开方向观测明细查看`}><ReactEChartsCore echarts={echarts} option={option} style={{ height: Math.max(250, items.length * 32 + 48), width: '100%' }} notMerge /></div> : <div className="empty-state"><span><Database size={22} /></span><strong>{loading ? '正在读取观测' : '尚未取得完整观测'}</strong><p>获取成功后显示各方向的流率与速度。</p></div>}
      <details className="source-attribution"><summary>来源与时间</summary><span>数据：Fintraffic / digitraffic.fi · 时间均为北京时间（UTC+8） · <a href="https://creativecommons.org/licenses/by/4.0/" target="_blank" rel="noreferrer">CC BY 4.0</a></span></details>
    </section>
    <details className="source-disclosure source-observations">
      <summary><span>方向观测明细</span><ChevronDown size={18} aria-hidden="true" /></summary>
      <div className="table-wrap desktop-records"><table><thead><tr><th>监测点 / 方向</th><th>观测窗口</th><th>流率（辆 / 小时）</th><th>估算车数（辆 / 窗口）</th><th>速度（km/h）</th></tr></thead><tbody>{items.map((item) => { const start = Date.parse(item.windowStart); const end = Date.parse(item.windowEnd); const windowMs = Number.isFinite(start) && Number.isFinite(end) && end > start ? end - start : 5 * 60000; return <tr key={item.event.id}><td><strong>{item.stationId} · {directionName(item, stations.find((station) => station.id === item.stationId))}</strong></td><td>{dateFormat(item.windowStart)} – {timeFormat(item.windowEnd)} · {windowLabel(windowMinutes(item))}{now - end > windowMs + 10 * 60000 && <span className="source-stale-label">已过期</span>}</td><td>{item.flowRateKplH.toLocaleString('zh-CN')}</td><td>{item.event.vehicleCount}</td><td>{item.event.avgSpeed.toFixed(1)}</td></tr> })}{items.length === 0 && <tr><td colSpan={5}>{loading ? '正在读取观测…' : '暂无完整观测记录'}</td></tr>}</tbody></table></div>
      <div className="mobile-record-list">{items.length ? items.map((item) => { const start = Date.parse(item.windowStart); const end = Date.parse(item.windowEnd); const windowMs = Number.isFinite(start) && Number.isFinite(end) && end > start ? end - start : 5 * 60000; return <article className="mobile-record" key={item.event.id}><strong className="mobile-record-title">{item.stationId} · {directionName(item, stations.find((station) => station.id === item.stationId))}</strong><p className="source-chart-note">{dateFormat(item.windowStart)} – {timeFormat(item.windowEnd)} · {windowLabel(windowMinutes(item))}</p><div className="mobile-record-meta"><span>原始流率 <strong>{item.flowRateKplH} 辆 / 小时</strong></span><span>估算车数 <strong>{item.event.vehicleCount} 辆 / 窗口</strong></span><span>平均速度 <strong>{item.event.avgSpeed.toFixed(1)} km/h</strong></span></div>{now - end > windowMs + 10 * 60000 && <span className="source-stale-label">已过期</span>}</article> }) : <p className="source-disclosure-empty">{loading ? '正在读取观测…' : '暂无完整观测记录'}</p>}</div>
    </details>
    <details className="source-disclosure">
      <summary><span>指标计算口径</span><ChevronDown size={18} aria-hidden="true" /></summary>
      <div className="source-method-content"><p>窗口估算车数由官方流率（辆 / 小时）按当前观测窗口长度换算并取整；重复读取不会重复累加。</p><p>实时平均速度取自同一方向、同一窗口的速度传感器；历史回填按官方逐车记录计数并计算平均速度。拥堵分数与告警由平台规则推算，不是 Fintraffic 发布的官方拥堵指数。</p><p>当前看板仅统计已启用的官方交通源，观测窗口结束后允许延迟为窗口时长加 10 分钟，超过该时间才标记为过期。</p></div>
    </details>
    <section className="source-station-list"><h2>真实监测位置</h2>{stations.map((station) => <div className="source-station-row" key={station.id}><div><strong>{station.name}</strong><span>{station.id} · {station.municipality} · {station.roadNumber} 号公路</span></div><span>{station.latitude.toFixed(6)}, {station.longitude.toFixed(6)}</span><a href={`https://www.openstreetmap.org/?mlat=${station.latitude}&mlon=${station.longitude}#map=15/${station.latitude}/${station.longitude}`} target="_blank" rel="noreferrer">查看位置 <ArrowUpRight size={14} /></a></div>)}</section>
  </>
}
