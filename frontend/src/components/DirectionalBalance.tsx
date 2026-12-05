import { useEffect, useState } from 'react'
import { api } from '../api'
import type { DigitrafficTraffic } from '../types'
import { directionalSplits, directionalSyncStatus } from './directionalSplit'
import './DirectionalBalance.css'

const clock = new Intl.DateTimeFormat('zh-CN', { timeZone: 'Asia/Shanghai', hour: '2-digit', minute: '2-digit', hour12: false })
const calendar = new Intl.DateTimeFormat('zh-CN', { timeZone: 'Asia/Shanghai', month: '2-digit', day: '2-digit' })
const windowLabel = (start: number, end: number) => `${calendar.format(start)} ${clock.format(start)}–${clock.format(end)}`
const syncLabel = (value?: string) => {
  const timestamp = value ? Date.parse(value) : NaN
  return Number.isFinite(timestamp) ? `最近同步 ${calendar.format(timestamp)} ${clock.format(timestamp)} · 北京时间` : ''
}

export function DirectionalBalance({ refreshKey, source, region = '' }: { refreshKey: number; source: string | null; region?: string }) {
  const [data, setData] = useState<DigitrafficTraffic | null>(null)
  const [loading, setLoading] = useState(true)
  const [failed, setFailed] = useState(false)
  const supported = Boolean(source && (source.toLocaleLowerCase().startsWith('digitraffic-') || source.toLocaleLowerCase().includes('digitraffic')))

  useEffect(() => {
    let current = true
    if (!supported) { setData(null); setLoading(false); setFailed(false); return }
    setLoading(true)
    void api.digitraffic().then((value) => {
      if (current) { setData(value); setFailed(false) }
    }).catch(() => { if (current) setFailed(true) })
      .finally(() => { if (current) setLoading(false) })
    return () => { current = false }
  }, [refreshKey, supported])

  const allRows = supported && data ? directionalSplits(data.snapshot) : []
  const rows = supported && data ? directionalSplits(data.snapshot, region) : []
  const now = Date.now()
  const sync = directionalSyncStatus(rows, allRows, data?.status, failed, now)
  const commonWindow = rows.length > 0 && rows[0].windowStart !== undefined && rows.every((row) => row.windowStart === rows[0].windowStart && row.windowEnd === rows[0].windowEnd)
  const emptyMessage = loading ? '正在读取双向观测' : failed ? '数据读取失败，当前没有可显示的最近观测' : region && data && rows.length === 0 ? '该区域暂无可用监测点' : '暂无双向观测'
  const statusMessage = supported && data ? sync.message : ''

  return <section className="direction-balance" aria-labelledby="direction-balance-title" aria-busy={loading || undefined}>
    <h2 id="direction-balance-title">双向车流分布</h2>
    {rows.length === 0 ? <p className="direction-balance-empty" role="status">{emptyMessage}</p> : <>
      <ul className="direction-balance-list" tabIndex={0} aria-label="各监测点双向车流分布">
        {rows.map((row) => {
          const first = row.station.direction1 || '方向 1'
          const second = row.station.direction2 || '方向 2'
          const rowFuture = row.windowEnd !== undefined && row.windowEnd > now + 60_000
          const ready = row.state === 'ready' && !rowFuture
          const firstPercent = Math.round((row.firstPercent ?? 0) * 10) / 10
          const secondPercent = Math.round((100 - firstPercent) * 10) / 10
          return <li key={row.station.id}>
            <div className="direction-balance-station"><span title={row.station.name}>监测点 {row.station.id}</span>{!commonWindow && row.windowStart !== undefined && row.windowEnd !== undefined && <time dateTime={new Date(row.windowEnd).toISOString()}>{windowLabel(row.windowStart, row.windowEnd)}</time>}</div>
            {ready ? <>
              <div className="direction-balance-labels"><span>往 {first}<strong>{firstPercent}%</strong></span><span>往 {second}<strong>{secondPercent}%</strong></span></div>
              <div className="direction-balance-track" aria-hidden="true"><span style={{ width: `${row.firstPercent}%` }} /><span style={{ width: `${100 - (row.firstPercent ?? 0)}%` }} /></div>
            </> : <p className="direction-balance-missing">{rowFuture ? '观测时间异常' : row.state === 'zero' ? '本窗口无车流' : row.state === 'invalid' ? '流量无效，暂不计算占比' : '等待双向同步观测'}</p>}
          </li>
        })}
      </ul>
      <footer className="direction-balance-footer">
        {statusMessage && <span className={`direction-balance-sync ${sync.warning ? 'direction-balance-warning' : ''}`} role="status">{statusMessage}</span>}
        {commonWindow && <span>观测窗口 {windowLabel(rows[0].windowStart!, rows[0].windowEnd!)} · 北京时间</span>}
        {data?.status.lastSuccessAt && <span>{syncLabel(data.status.lastSuccessAt)}</span>}
      </footer>
    </>}
  </section>
}
