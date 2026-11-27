import { useEffect, useMemo, useState } from 'react'
import { AlertTriangle, Camera, ExternalLink, MapPin, RefreshCw } from 'lucide-react'
import { api, errorMessage } from '../api'
import type { WeathercamObservation, WeathercamTraffic } from '../types'
import './MonitoringPage.css'

const timeZone = 'Asia/Shanghai'

function formatDate(value?: string) {
  if (!value) return '暂无记录'
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return '暂无记录'
  return date.toLocaleString('zh-CN', { timeZone, month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hour12: false })
}

function formatCoordinates(camera: WeathercamObservation) {
  return `${camera.latitude.toFixed(4)}, ${camera.longitude.toFixed(4)}`
}

function cameraIsStale(camera: WeathercamObservation, now: number) {
  const observedAt = new Date(camera.observedAt).getTime()
  return !Number.isFinite(observedAt) || now - observedAt > 10 * 60 * 1000
}

function cameraKey(camera: WeathercamObservation) {
  return `${camera.stationId}:${camera.presetId}`
}

export function MonitoringPage({ refreshKey }: { refreshKey: number }) {
  const [data, setData] = useState<WeathercamTraffic | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [now, setNow] = useState(Date.now())
  const [selectedId, setSelectedId] = useState('')

  useEffect(() => {
    let active = true
    setLoading(true)
    api.weathercams().then((value) => {
      if (!active) return
      setData(value)
      setError('')
      setNow(Date.now())
    }).catch((reason) => {
      if (!active) return
      setError(errorMessage(reason))
      setNow(Date.now())
    }).finally(() => { if (active) setLoading(false) })
    return () => { active = false }
  }, [refreshKey])

  const cameras = useMemo(() => [...(data?.snapshot.cameras ?? [])].sort((a, b) => Date.parse(b.observedAt) - Date.parse(a.observedAt) || cameraKey(a).localeCompare(cameraKey(b))), [data])
  const selected = cameras.find((camera) => cameraKey(camera) === selectedId) ?? cameras[0]
  const staleCount = cameras.filter((camera) => cameraIsStale(camera, now)).length
  const sourceLabel = data?.snapshot.sourceName || data?.status.name || '公共监控源'
  const statusLabel = error ? '获取异常' : loading && !data ? '读取中' : !data ? '等待获取' : !data.status.enabled ? '未启用' : !data.status.configured ? '未配置' : data.status.lastError ? '获取异常' : staleCount > 0 ? '部分过期' : data.status.healthy && cameras.length ? '已接入' : cameras.length ? '已读取' : '暂无画面'
  const statusTone = error || data?.status.lastError || staleCount > 0 ? 'warning' : data?.status.healthy && cameras.length ? 'healthy' : 'neutral'

  return <>
    <div className="page-intro monitoring-page-intro"><div><h1 tabIndex={-1}>监控画面</h1><p>查看最新公共摄像头画面与来源状态，画面只用于现场观察，不参与车流指标计算。</p></div><span className="monitoring-refresh-note"><RefreshCw size={14} /> 每 5 分钟检查更新</span></div>
    {error && <div className="error-strip" role="alert"><AlertTriangle size={16} />{error}。请使用页面顶部的刷新按钮重试。</div>}
    <section className="panel monitoring-source-banner" aria-busy={loading || undefined}>
      <div className="monitoring-source-icon"><Camera size={20} /></div>
      <div className="monitoring-source-copy"><strong>{sourceLabel}</strong><span>{data?.status.lastSuccessAt ? `最近成功获取 ${formatDate(data.status.lastSuccessAt)}` : '尚未完成成功获取'}</span></div>
      <div className="monitoring-source-meta"><span className={`monitoring-status ${statusTone}`}>{statusLabel}</span><span>{cameras.length} 个画面{staleCount ? ` · ${staleCount} 个过期` : ''}</span></div>
    </section>

    {cameras.length ? <div className="monitoring-layout">
      <section className="panel monitoring-grid-panel" aria-label="监控画面列表">
        <div className="panel-header"><div><h2>最新画面</h2><span>按观测时间排序 · 点击查看详情</span></div></div>
        <div className="monitoring-grid">{cameras.map((camera) => {
          const stale = cameraIsStale(camera, now)
          const selectedCamera = selected && cameraKey(selected) === cameraKey(camera)
          return <button key={cameraKey(camera)} type="button" className={`monitoring-card ${selectedCamera ? 'is-selected' : ''}`} aria-pressed={selectedCamera} onClick={() => setSelectedId(cameraKey(camera))}>
            <span className="monitoring-card-image">{camera.imageUrl ? <img src={camera.thumbnailUrl || camera.imageUrl} alt={`${camera.stationName || camera.stationId} 监控画面`} loading="lazy" referrerPolicy="no-referrer" /> : <span className="monitoring-image-empty"><Camera size={22} />暂无图像</span>}<span className={`monitoring-card-state ${stale ? 'warning' : ''}`}>{stale ? '已过期' : '最新'}</span></span>
            <span className="monitoring-card-info"><strong>{camera.stationName || `监控点 ${camera.stationId}`} · {camera.presetId}</strong><span>{formatDate(camera.observedAt)} · {formatCoordinates(camera)}</span></span>
          </button>
        })}</div>
      </section>
      <aside className="panel monitoring-detail-panel" aria-label="选中监控画面详情">
        {selected ? <><div className="panel-header"><div><h2>画面详情</h2><span>{selected.stationName || `监控点 ${selected.stationId}`} · {selected.presetId}</span></div><span className={`monitoring-status ${cameraIsStale(selected, now) ? 'warning' : 'healthy'}`}>{cameraIsStale(selected, now) ? '已过期' : '可用'}</span></div><div className="monitoring-detail-image">{selected.imageUrl ? <img src={selected.imageUrl} alt={`${selected.stationName || selected.stationId} 最新画面`} /> : <div className="monitoring-image-empty"><Camera size={28} />暂无图像地址</div>}</div><dl className="monitoring-detail-facts"><div><dt>观测时间</dt><dd>{formatDate(selected.observedAt)}</dd></div><div><dt>位置坐标</dt><dd>{formatCoordinates(selected)}</dd></div><div><dt>采集状态</dt><dd>{selected.collectionStatus || '未提供'}</dd></div></dl><a className="monitoring-map-link" href={`https://www.openstreetmap.org/?mlat=${selected.latitude}&mlon=${selected.longitude}#map=15/${selected.latitude}/${selected.longitude}`} target="_blank" rel="noreferrer"><MapPin size={15} /> 在地图中查看位置 <ExternalLink size={14} /></a></> : <div className="empty-state"><span><Camera size={22} /></span><strong>尚未选择画面</strong><p>从左侧选择一个监控点查看详情。</p></div>}
      </aside>
    </div> : <section className="panel monitoring-empty-panel"><div className="empty-state"><span><Camera size={24} /></span><strong>{loading ? '正在读取监控画面' : data && !data.status.enabled ? '监控源未启用' : data && !data.status.configured ? '监控源尚未配置' : error ? '监控画面读取失败' : '暂无可用画面'}</strong><p>{error ? '请检查来源健康状态，稍后重试。' : '当前没有可展示的摄像头元数据；这不会影响交通指标统计。'}</p></div></section>}
    <p className="monitoring-footnote"><Camera size={14} /> 画面来自公共摄像头元数据源，仅用于现场核验；平台不会从画面推断车辆数、速度或拥堵分数。</p>
  </>
}
