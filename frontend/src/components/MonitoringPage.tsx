import { useEffect, useMemo, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { AlertTriangle, Camera, ChevronLeft, ChevronRight, Download, ExternalLink, Film, Maximize2, MapPin, Minus, Plus, RotateCcw, Wifi, X } from 'lucide-react'
import { api, errorMessage, weathercamReplayURL } from '../api'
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

export function MonitoringPage({ refreshKey, region = '', onRegionChange }: { refreshKey: number; region?: string; onRegionChange?: (value: string) => void }) {
  const [data, setData] = useState<WeathercamTraffic | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [now, setNow] = useState(Date.now())
  const [selectedId, setSelectedId] = useState('')
  const [streamState, setStreamState] = useState<'connecting' | 'connected' | 'reconnecting' | 'disconnected' | 'error'>('disconnected')
  const [streamFrameURL, setStreamFrameURL] = useState('')
  const [streamObservedAt, setStreamObservedAt] = useState('')
  const [viewerOpen, setViewerOpen] = useState(false)
  const [zoom, setZoom] = useState(1)
  const [pan, setPan] = useState({ x: 0, y: 0 })
  const [replayState, setReplayState] = useState<'idle' | 'loading' | 'ready' | 'error'>('idle')
  const [replayError, setReplayError] = useState('')
  const [replayURL, setReplayURL] = useState('')
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(24)
  const [pageInput, setPageInput] = useState('1')
  const [regionFilter, setRegionFilter] = useState('all')
  const dragRef = useRef<{ pointerId: number; x: number; y: number; panX: number; panY: number } | null>(null)
  const viewerRef = useRef<HTMLDivElement>(null)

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

  // Keep the camera's slot stable between refreshes. Sorting by observation time
  // made every upstream sync reshuffle the grid, which is expensive to scan.
  const cameras = useMemo(() => [...(data?.snapshot.cameras ?? [])].sort((a, b) => {
    // The source identifiers are the durable slot key; display names can be
    // edited upstream and must not move a camera to another page.
    return a.stationId.localeCompare(b.stationId) || a.presetId.localeCompare(b.presetId) || (a.stationName || '').localeCompare(b.stationName || '', 'zh-CN')
  }), [data])
  const cameraRegion = (camera: WeathercamObservation) => camera.municipality?.trim() || camera.region?.trim() || '未标注区域'
  const regionOptions = useMemo(() => [...new Set(cameras.map(cameraRegion))].sort((a, b) => a.localeCompare(b, 'zh-CN')), [cameras])
  const filteredCameras = useMemo(() => regionFilter === 'all' ? cameras : cameras.filter((camera) => cameraRegion(camera).toLocaleLowerCase() === regionFilter.trim().toLocaleLowerCase()), [cameras, regionFilter])
  const pageCount = Math.max(1, Math.ceil(filteredCameras.length / pageSize))
  const visibleCameras = useMemo(() => filteredCameras.slice((page - 1) * pageSize, page * pageSize), [filteredCameras, page, pageSize])
  const rangeStart = filteredCameras.length ? (page - 1) * pageSize + 1 : 0
  const rangeEnd = Math.min(page * pageSize, filteredCameras.length)
  const goToPage = (nextPage: number) => {
    const bounded = Math.min(pageCount, Math.max(1, nextPage))
    const firstCamera = filteredCameras[(bounded - 1) * pageSize]
    setPage(bounded)
    setPageInput(String(bounded))
    if (firstCamera) setSelectedId(cameraKey(firstCamera))
  }
  const changePageSize = (nextSize: number) => {
    setPageSize(nextSize)
    setPage(1)
    setPageInput('1')
    if (filteredCameras[0]) setSelectedId(cameraKey(filteredCameras[0]))
  }
  const paginationItems = useMemo(() => {
    const values = new Set<number>([1, pageCount])
    for (let value = Math.max(1, page - 2); value <= Math.min(pageCount, page + 2); value += 1) values.add(value)
    return [...values].sort((a, b) => a - b)
  }, [page, pageCount])
  const selected = filteredCameras.find((camera) => cameraKey(camera) === selectedId) ?? filteredCameras[0]
  const staleCount = filteredCameras.filter((camera) => cameraIsStale(camera, now)).length
  const statusLabel = error ? '获取异常' : loading && !data ? '读取中' : !data ? '等待获取' : !data.status.enabled ? '未启用' : !data.status.configured ? '未配置' : data.status.lastError ? '获取异常' : staleCount > 0 ? '部分过期' : data.status.healthy && filteredCameras.length ? '已接入' : filteredCameras.length ? '已读取' : '暂无画面'
  const statusTone = error || data?.status.lastError || staleCount > 0 ? 'warning' : data?.status.healthy && filteredCameras.length ? 'healthy' : 'neutral'
  const selectedStationID = selected?.stationId
  const selectedPresetID = selected?.presetId

  useEffect(() => {
    setPage((value) => Math.min(value, pageCount))
  }, [pageCount])

  useEffect(() => {
    setPageInput(String(page))
  }, [page])

  useEffect(() => {
    setPage(1)
  }, [pageSize, regionFilter])

  useEffect(() => {
    if (regionFilter !== 'all' && !regionOptions.includes(regionFilter)) setRegionFilter('all')
  }, [regionFilter, regionOptions])

  useEffect(() => {
    setRegionFilter(region || 'all')
  }, [region])

  useEffect(() => {
    if (filteredCameras.length && (!selectedId || !filteredCameras.some((camera) => cameraKey(camera) === selectedId))) setSelectedId(cameraKey(filteredCameras[0]))
  }, [filteredCameras, selectedId])

  useEffect(() => {
    if (!selectedStationID || !selectedPresetID) return undefined
    let cancelled = false
    let socket: WebSocket | null = null
    let reconnectTimer: number | undefined
    setStreamState('connecting')
    setStreamObservedAt('')
    setZoom(1)
    setPan({ x: 0, y: 0 })
    setStreamFrameURL((previous) => { if (previous) URL.revokeObjectURL(previous); return '' })
    setReplayURL((previous) => { if (previous) URL.revokeObjectURL(previous); return '' })
    setReplayState('idle')
    setReplayError('')
    const connect = () => {
      if (cancelled) return
      const protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:'
      const query = new URLSearchParams({ stationId: selectedStationID, presetId: selectedPresetID })
      socket = new WebSocket(`${protocol}//${window.location.host}/api/traffic/weathercams/stream?${query.toString()}`)
      socket.binaryType = 'blob'
      socket.onopen = () => { if (!cancelled) setStreamState('connected') }
      socket.onmessage = (event) => {
        if (cancelled) return
        if (typeof event.data === 'string') {
          try {
            const message = JSON.parse(event.data) as { type?: string; observedAt?: string }
            if (message.type === 'frame' && message.observedAt) setStreamObservedAt(message.observedAt)
            if (message.type === 'error') setStreamState('error')
          } catch { setStreamState('error') }
          return
        }
        const nextURL = URL.createObjectURL(event.data as Blob)
        setStreamFrameURL((previous) => { if (previous) URL.revokeObjectURL(previous); return nextURL })
      }
      socket.onerror = () => { if (!cancelled) setStreamState('error') }
      socket.onclose = () => {
        if (cancelled) return
        setStreamState('reconnecting')
        reconnectTimer = window.setTimeout(connect, 5000)
      }
    }
    connect()
    return () => {
      cancelled = true
      if (reconnectTimer) window.clearTimeout(reconnectTimer)
      socket?.close()
      setStreamFrameURL((previous) => { if (previous) URL.revokeObjectURL(previous); return '' })
      setStreamState('disconnected')
    }
  }, [selectedStationID, selectedPresetID])

  useEffect(() => {
    if (!viewerOpen) return undefined
    const previousFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null
    const shell = document.querySelector<HTMLElement>('.app-shell')
    const wasInert = shell?.inert ?? false
    if (shell) shell.inert = true
    viewerRef.current?.querySelector<HTMLButtonElement>('button')?.focus()
    const close = (event: KeyboardEvent) => {
      if (event.key === 'Escape') setViewerOpen(false)
      if (event.key !== 'Tab') return
      const buttons = [...(viewerRef.current?.querySelectorAll<HTMLButtonElement>('button:not(:disabled)') ?? [])]
      const first = buttons[0]
      const last = buttons[buttons.length - 1]
      if (event.shiftKey && document.activeElement === first) { event.preventDefault(); last?.focus() }
      if (!event.shiftKey && document.activeElement === last) { event.preventDefault(); first?.focus() }
    }
    const fit = () => { setZoom(1); setPan({ x: 0, y: 0 }); dragRef.current = null }
    document.addEventListener('keydown', close)
    window.addEventListener('resize', fit)
    const previousOverflow = document.body.style.overflow
    document.body.style.overflow = 'hidden'
    return () => {
      document.removeEventListener('keydown', close)
      window.removeEventListener('resize', fit)
      document.body.style.overflow = previousOverflow
      if (shell) shell.inert = wasInert
      previousFocus?.focus({ preventScroll: true })
    }
  }, [viewerOpen])

  // Replay responses are blob URLs. Release them when the selected replay is
  // replaced or the page is unmounted so repeated generations do not retain
  // the MP4 bytes in the browser.
  useEffect(() => {
    return () => {
      if (replayURL) URL.revokeObjectURL(replayURL)
    }
  }, [replayURL])

  const openViewer = () => {
    setZoom(1)
    setPan({ x: 0, y: 0 })
    dragRef.current = null
    setViewerOpen(true)
  }

  const adjustZoom = (next: number) => {
    const value = Math.min(4, Math.max(1, next))
    setZoom(value)
    if (value === 1) setPan({ x: 0, y: 0 })
  }
  const handleWheel = (event: React.WheelEvent<HTMLDivElement>) => { event.preventDefault(); adjustZoom(zoom + (event.deltaY < 0 ? 0.25 : -0.25)) }
  const handlePointerDown = (event: React.PointerEvent<HTMLDivElement>) => {
    if (event.target instanceof Element && event.target.closest('button, a')) return
    if (zoom <= 1) return
    event.currentTarget.setPointerCapture(event.pointerId)
    dragRef.current = { pointerId: event.pointerId, x: event.clientX, y: event.clientY, panX: pan.x, panY: pan.y }
  }
  const handlePointerMove = (event: React.PointerEvent<HTMLDivElement>) => {
    const drag = dragRef.current
    if (!drag || drag.pointerId !== event.pointerId) return
    setPan({ x: drag.panX + event.clientX - drag.x, y: drag.panY + event.clientY - drag.y })
  }
  const streamLabel = streamState === 'connected' ? 'WebSocket 已连接' : streamState === 'connecting' ? '正在连接画面流' : streamState === 'reconnecting' ? '画面流重连中' : streamState === 'error' ? '画面流异常' : '画面流未连接'
  const activeImage = streamFrameURL || selected?.imageUrl || ''
  const generateReplay = async () => {
    if (!selected || replayState === 'loading') return
    setReplayState('loading')
    setReplayError('')
    try {
      const nextURL = await weathercamReplayURL(selected.stationId, selected.presetId)
      setReplayURL((previous) => { if (previous) URL.revokeObjectURL(previous); return nextURL })
      setReplayState('ready')
    } catch (reason) {
      setReplayState('error')
      setReplayError(errorMessage(reason))
    }
  }

  return <div className="monitoring-page">
    <div className="page-intro monitoring-page-intro"><h1 tabIndex={-1}>监控画面</h1></div>
    {error && <div className="error-strip" role="alert"><AlertTriangle size={16} />{error}。请使用页面顶部的刷新按钮重试。</div>}

    {cameras.length ? <div className="monitoring-layout">
      <section className="panel monitoring-grid-panel" aria-label="监控画面列表">
        <div className="monitoring-grid-header">
          <div className="monitoring-grid-heading"><div><h2>监控点</h2><span>{rangeStart}–{rangeEnd} / 共 {filteredCameras.length} 个</span></div><span className={`monitoring-status ${statusTone}`}>{statusLabel}{staleCount ? ` · ${staleCount} 个过期` : ''}</span></div>
          <div className="monitoring-grid-tools"><label className="sr-only" htmlFor="monitoring-region">按区域筛选</label><select id="monitoring-region" aria-label="按区域筛选" value={regionFilter} onChange={(event) => { const value = event.target.value; setRegionFilter(value); onRegionChange?.(value === 'all' ? '' : value); setPage(1); setPageInput('1') }}><option value="all">全部区域</option>{regionOptions.map((region) => <option key={region} value={region}>{region}</option>)}</select><label className="sr-only" htmlFor="monitoring-page-size">每页数量</label><select id="monitoring-page-size" aria-label="每页数量" value={pageSize} onChange={(event) => changePageSize(Number(event.target.value))}><option value={12}>12 个</option><option value={24}>24 个</option><option value={48}>48 个</option><option value={96}>96 个</option></select>{data?.snapshot.regionsLoading && <span className="monitoring-sync-meta">区域同步中</span>}</div>
        </div>
        <div className="monitoring-grid">{visibleCameras.map((camera) => {
          const stale = cameraIsStale(camera, now)
          const selectedCamera = selected && cameraKey(selected) === cameraKey(camera)
          return <button key={cameraKey(camera)} type="button" className={`monitoring-card ${selectedCamera ? 'is-selected' : ''}`} aria-pressed={selectedCamera} onClick={() => setSelectedId(cameraKey(camera))}>
            <span className="monitoring-card-image">{camera.imageUrl ? <img src={camera.thumbnailUrl || camera.imageUrl} alt={`${camera.stationName || camera.stationId} 监控画面`} loading="lazy" referrerPolicy="no-referrer" /> : <span className="monitoring-image-empty"><Camera size={22} />暂无图像</span>}<span className={`monitoring-card-state ${stale ? 'warning' : ''}`}>{stale ? '已过期' : '最新'}</span></span>
            <span className="monitoring-card-info"><strong>{camera.stationName || `监控点 ${camera.stationId}`} · {camera.presetId}</strong></span>
          </button>
        })}{filteredCameras.length === 0 && <div className="monitoring-filter-empty" role="status">{data?.snapshot.regionsLoading ? '区域信息同步中，请稍候。' : '这个区域暂时没有可用画面。'}</div>}</div>
        <div className="monitoring-pagination" aria-label="监控点分页"><span className="monitoring-pagination-count">第 {page} / {pageCount} 页</span><div className="monitoring-pagination-actions"><button type="button" onClick={() => goToPage(page - 1)} disabled={page <= 1} aria-label="上一页"><ChevronLeft size={16} /></button>{paginationItems.map((value, index) => <span key={value} className="monitoring-page-number-wrap">{index > 0 && value > paginationItems[index - 1] + 1 && <span className="monitoring-page-ellipsis" aria-hidden="true">…</span>}<button type="button" className={`monitoring-page-number ${value === page ? 'is-current' : ''}`} aria-current={value === page ? 'page' : undefined} onClick={() => goToPage(value)}>{value}</button></span>)}<label className="monitoring-page-jump"><span>跳转</span><input inputMode="numeric" pattern="[0-9]*" value={pageInput} aria-label="输入页码并按回车跳转" onChange={(event) => setPageInput(event.target.value.replace(/\D/g, ''))} onKeyDown={(event) => { if (event.key === 'Enter') goToPage(Number(pageInput) || 1) }} onBlur={() => setPageInput(String(page))} /><span>页</span></label><button type="button" onClick={() => goToPage(page + 1)} disabled={page >= pageCount} aria-label="下一页"><ChevronRight size={16} /></button></div></div>
      </section>
      <aside className="panel monitoring-detail-panel" aria-label="选中监控画面详情">
        {selected ? <><div className="panel-header"><div><h2>画面详情</h2><span>{selected.stationName || `监控点 ${selected.stationId}`} · {selected.presetId}</span></div><span className={`monitoring-status ${streamState === 'connected' ? 'healthy' : 'warning'}`}><Wifi size={13} /> {streamLabel}{(streamObservedAt || selected.observedAt) ? ` · ${formatDate(streamObservedAt || selected.observedAt)}` : ''}</span></div><div className="monitoring-detail-image stream-stage" onWheel={handleWheel} onPointerDown={handlePointerDown} onPointerMove={handlePointerMove} onPointerUp={() => { dragRef.current = null }} onPointerCancel={() => { dragRef.current = null }} onDoubleClick={openViewer} title="双击放大 · 滚轮缩放 · 拖动查看"><div className="stream-image-wrap" style={{ transform: `translate(${pan.x}px, ${pan.y}px) scale(${zoom})` }}>{activeImage ? <img src={activeImage} alt={`${selected.stationName || selected.stationId} 最新画面`} draggable={false} /> : <div className="monitoring-image-empty"><Camera size={28} />正在等待最新画面</div>}</div><button type="button" className="stream-hint" onClick={openViewer} aria-label="查看完整监控画面"><Maximize2 size={13} /> 查看全图</button></div><div className="stream-controls"><button type="button" onClick={() => adjustZoom(zoom - .25)} disabled={zoom <= 1} aria-label="缩小画面"><Minus size={15} /></button><span>{zoom.toFixed(2)}×</span><button type="button" onClick={() => adjustZoom(zoom + .25)} disabled={zoom >= 4} aria-label="放大画面"><Plus size={15} /></button><button type="button" onClick={() => adjustZoom(1)} disabled={zoom === 1 && pan.x === 0 && pan.y === 0} aria-label="重置画面"><RotateCcw size={14} /></button><button type="button" className="stream-replay-button" onClick={generateReplay} disabled={replayState === 'loading'}><Film size={14} /> {replayState === 'loading' ? '生成中…' : '生成延迟回放'}</button></div>{replayState === 'ready' && replayURL && <div className="monitoring-replay-actions" role="group" aria-label="延迟回放操作"><a className="monitoring-replay-link" href={replayURL} target="_blank" rel="noreferrer"><Film size={14} /> 查看 MP4</a><a className="monitoring-replay-link monitoring-replay-download" href={replayURL} download={`延迟回放-${selected.stationId}-${selected.presetId}.mp4`} aria-label={`下载 ${selected.stationName || selected.stationId} ${selected.presetId} 的延迟回放`}><Download size={14} /> 下载 MP4</a></div>}{replayState === 'error' && <p className="monitoring-replay-error" role="status">{replayError}</p>}<dl className="monitoring-detail-facts"><div><dt>位置坐标</dt><dd>{formatCoordinates(selected)}</dd></div><div><dt>采集状态</dt><dd>{selected.collectionStatus || '未提供'}</dd></div></dl><a className="monitoring-map-link" href={`https://www.openstreetmap.org/?mlat=${selected.latitude}&mlon=${selected.longitude}#map=15/${selected.latitude}/${selected.longitude}`} target="_blank" rel="noreferrer"><MapPin size={15} /> 在地图中查看位置 <ExternalLink size={14} /></a></> : <div className="empty-state"><span><Camera size={22} /></span><strong>尚未选择画面</strong><p>从左侧选择一个监控点查看详情。</p></div>}
      </aside>
      </div> : <section className="panel monitoring-empty-panel"><div className="empty-state"><span><Camera size={24} /></span><strong>{loading ? '正在读取监控画面' : data && !data.status.enabled ? '监控源未启用' : data && !data.status.configured ? '监控源尚未配置' : error ? '监控画面读取失败' : '暂无可用画面'}</strong><p>{error ? '请检查来源健康状态，稍后重试。' : '当前没有可展示的摄像头元数据。'}</p></div></section>}
    <details className="monitoring-footnote"><summary><Camera size={14} /> 画面仅供现场核验</summary><p>来源为公共摄像头快照。平台不会从画面推断车辆数、速度或拥堵分数；新帧会覆盖同一监控点的旧帧。</p></details>
    {viewerOpen && selected && createPortal(<div ref={viewerRef} className="monitoring-viewer" role="dialog" aria-modal="true" aria-label="放大监控画面" onClick={() => setViewerOpen(false)}>
      <div className="monitoring-viewer-toolbar" onClick={(event) => event.stopPropagation()}>
        <strong title={`${selected.stationName || selected.stationId} · ${selected.presetId}`}>{selected.stationName || selected.stationId} · {selected.presetId}</strong>
        <span>{streamLabel}</span>
        <button type="button" onClick={() => setViewerOpen(false)} aria-label="关闭放大画面"><X size={18} /></button>
      </div>
      <div className="monitoring-viewer-stage stream-stage" onClick={(event) => event.stopPropagation()} onWheel={handleWheel} onPointerDown={handlePointerDown} onPointerMove={handlePointerMove} onPointerUp={() => { dragRef.current = null }} onPointerCancel={() => { dragRef.current = null }} onDoubleClick={() => setViewerOpen(false)}>
        <div className="stream-image-wrap" style={{ transform: `translate(${pan.x}px, ${pan.y}px) scale(${zoom})` }}>
          {activeImage ? <img src={activeImage} alt="放大监控画面" draggable={false} /> : <div className="monitoring-image-empty"><Camera size={32} />正在等待最新画面</div>}
        </div>
      </div>
      <div className="monitoring-viewer-controls" onClick={(event) => event.stopPropagation()}>
        <button type="button" onClick={() => adjustZoom(zoom - .25)} disabled={zoom <= 1} aria-label="缩小完整画面"><Minus size={16} /></button>
        <span>{zoom.toFixed(2)}×</span>
        <button type="button" onClick={() => adjustZoom(zoom + .25)} disabled={zoom >= 4} aria-label="放大完整画面"><Plus size={16} /></button>
        <button type="button" onClick={() => adjustZoom(1)} className="monitoring-fit-button"><RotateCcw size={15} /> 显示全图</button>
        <span className="monitoring-viewer-help sr-only">滚轮缩放，拖动查看，Esc 关闭</span>
      </div>
    </div>, document.body)}
  </div>
}
