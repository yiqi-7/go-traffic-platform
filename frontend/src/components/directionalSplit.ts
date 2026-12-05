import type { DigitrafficSnapshot, DigitrafficStation, ExternalSourceStatus } from '../types'

export type DirectionalSplit = {
  station: DigitrafficStation
  state: 'ready' | 'missing' | 'invalid' | 'zero'
  firstPercent?: number
  windowStart?: number
  windowEnd?: number
}

export type DirectionalSyncCount = { available: number; total: number }

// Compare one cross-section in one source window. Never add neighboring stations.
export function directionalSplits(snapshot: DigitrafficSnapshot, region = ''): DirectionalSplit[] {
  return [...(snapshot.stations ?? [])].filter((station) => !region || station.municipality.trim().toLocaleLowerCase() === region.trim().toLocaleLowerCase()).sort((a, b) => a.id - b.id).map((station) => {
    const events = (snapshot.events ?? []).filter((item) => item.stationId === station.id)
    const firstDirection = events.filter((item) => item.direction === 1)
    const secondDirection = events.filter((item) => item.direction === 2)
    const pairs = firstDirection.flatMap((first) => {
      const start = Date.parse(first.windowStart)
      const end = Date.parse(first.windowEnd)
      if (!Number.isFinite(start) || !Number.isFinite(end) || end <= start) return []
      const second = secondDirection.find((item) => Date.parse(item.windowStart) === start && Date.parse(item.windowEnd) === end)
      return second ? [{ first, second, start, end }] : []
    }).sort((a, b) => b.end - a.end)
    const pair = pairs[0]
    if (!pair) return { station, state: 'missing' }
    const base = { station, windowStart: pair.start, windowEnd: pair.end }
    const first = pair.first.flowRateKplH
    const second = pair.second.flowRateKplH
    if (![first, second, first + second].every((value) => Number.isFinite(value) && value >= 0)) return { ...base, state: 'invalid' }
    if (first + second === 0) return { ...base, state: 'zero' }
    return { ...base, state: 'ready', firstPercent: first / (first + second) * 100 }
  })
}

export function countFreshDirectionalSplits(rows: readonly DirectionalSplit[], now = Date.now(), failedStations: ReadonlySet<number> = new Set()): DirectionalSyncCount {
  const available = rows.filter((row) => {
    if (failedStations.has(row.station.id)) return false
    if ((row.state !== 'ready' && row.state !== 'zero') || row.windowStart === undefined || row.windowEnd === undefined) return false
    if (row.windowEnd > now + 60_000) return false
    const windowMs = Math.max(300_000, row.windowEnd - row.windowStart)
    return now - row.windowEnd <= windowMs + 600_000
  }).length
  return { available, total: rows.length }
}

export function directionalSyncMessage(
  regional: DirectionalSyncCount,
  overall: DirectionalSyncCount,
  requestFailed = false,
): string {
  if (requestFailed) return '数据接口暂不可用 · 仍显示最近观测'
  if (regional.total === 0) return ''
  if (regional.available === 0) return `更新未完成 · 保留最近记录（0/${regional.total} 个监测站有新观测）`
  if (regional.available < regional.total) return `部分更新 · ${regional.available}/${regional.total} 个监测站有新观测`
  if (overall.available < overall.total) {
    const unavailableElsewhere = overall.total - overall.available
    return `本区域 ${regional.total} 个监测站已更新 · 其他区域 ${unavailableElsewhere} 个站点暂不可用`
  }
  return `${regional.available}/${regional.total} 个监测站已更新`
}

// A source-wide error is not a regional error. Only count this region's
// current, paired observations, while preserving retained records for display.
export function directionalSyncStatus(
  regionalRows: readonly DirectionalSplit[],
  allRows: readonly DirectionalSplit[],
  status: ExternalSourceStatus | undefined,
  requestFailed = false,
  now = Date.now(),
) {
  const failedStations = new Set(status?.stationFailures?.map((failure) => failure.stationId) ?? [])
  const regional = countFreshDirectionalSplits(regionalRows, now, failedStations)
  const overall = countFreshDirectionalSplits(allRows, now, failedStations)
  // A failed polling cycle can leave a still-fresh snapshot behind. Its rows
  // remain visible, but must never be described as newly synchronized.
  const syncFailed = status?.syncState === 'failed'
  const warning = requestFailed || syncFailed || regional.available < regional.total
  const state = requestFailed || syncFailed ? 'failed'
    : regional.total === 0 ? 'empty'
    : regional.available === 0 ? 'unavailable'
    : regional.available < regional.total ? 'partial'
    : 'ok'
  const message = requestFailed ? '刷新失败 · 保留最近观测'
    : syncFailed ? '同步失败 · 保留最近观测'
    : directionalSyncMessage(regional, overall)
  return { regional, overall, warning, state, message }
}
