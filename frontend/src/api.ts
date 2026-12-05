import type { Alert, AlertHistory, AggregationRun, DataStatus, DigitrafficTraffic, ImportError, ImportJob, IntersectionSummary, Overview, Page, Trend, WeathercamTraffic } from './types'

const API_BASE = import.meta.env.VITE_API_BASE_URL ?? '/api'

export function trafficExportURL(options: { source?: string; startTime?: string; endTime?: string } = {}) {
  const params = new URLSearchParams()
  if (options.source) params.set('source', options.source)
  if (options.startTime) params.set('startTime', options.startTime)
  if (options.endTime) params.set('endTime', options.endTime)
  const query = params.toString()
  return `${API_BASE}/traffic/export.csv${query ? `?${query}` : ''}`
}

export function downloadTrafficCSV(options: { source?: string; startTime?: string; endTime?: string } = {}) {
  const link = document.createElement('a')
  link.href = trafficExportURL(options)
  link.download = 'traffic-events.csv'
  link.rel = 'noopener'
  document.body.appendChild(link)
  link.click()
  link.remove()
}

export async function weathercamReplayURL(stationId: string, presetId: string) {
  const params = new URLSearchParams({ stationId, presetId })
  const response = await fetch(`${API_BASE}/traffic/weathercams/replay?${params.toString()}`)
  const contentType = response.headers.get('content-type') ?? ''
  if (!response.ok) {
    let message = '延迟回放暂不可用'
    if (contentType.includes('application/json')) {
      try {
        const envelope = await response.json() as { message?: string }
        message = envelope.message || message
      } catch { /* keep the human-readable fallback */ }
    }
    throw new Error(message)
  }
  if (!contentType.includes('video/mp4')) throw new Error('服务未返回可播放的 MP4 回放')
  return URL.createObjectURL(await response.blob())
}

type Envelope<T> = { code: number | string; message: string; data: T; requestId: string; pagination?: Omit<Page<T>, 'items'> }

let pendingRequests = 0
const requestListeners = new Set<(busy: boolean) => void>()
export function subscribeToRequests(listener: (busy: boolean) => void) {
  requestListeners.add(listener)
  listener(pendingRequests > 0)
  return () => { requestListeners.delete(listener) }
}
function notifyRequests() { requestListeners.forEach((listener) => listener(pendingRequests > 0)) }

async function requestEnvelope<T>(path: string, init?: RequestInit): Promise<Envelope<T>> {
  pendingRequests += 1
  notifyRequests()
  try {
    const response = await fetch(`${API_BASE}${path}`, init)
    const contentType = response.headers.get('content-type') ?? ''
    if (!contentType.includes('application/json')) {
      throw new Error(response.ok ? '服务返回了无法识别的数据' : '交通分析服务暂未连接')
    }
    const envelope = (await response.json()) as Envelope<T>
    if (!response.ok || envelope.code !== 0) throw new Error(envelope.message || '请求失败')
    return envelope
  } finally {
    pendingRequests -= 1
    notifyRequests()
  }
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
	return (await requestEnvelope<T>(path, init)).data
}

async function requestPage<T>(path: string): Promise<Page<T>> {
	const envelope = await requestEnvelope<T[]>(path)
	const pagination = envelope.pagination
	return { items: envelope.data ?? [], total: pagination?.total ?? envelope.data?.length ?? 0, page: pagination?.page ?? 1, pageSize: pagination?.pageSize ?? envelope.data?.length ?? 0, pages: pagination?.pages ?? 0 }
}

export const api = {
  regions: () => request<{ regions: string[] }>('/dashboard/regions').then((value) => value.regions ?? []),
  overview: (region?: string) => request<Overview>(`/dashboard/overview${region ? `?region=${encodeURIComponent(region)}` : ''}`),
  dataStatus: () => request<DataStatus>('/admin/data-status'),
  digitraffic: () => request<DigitrafficTraffic>('/traffic/digitraffic'),
  weathercams: () => request<WeathercamTraffic>('/traffic/weathercams'),
  trend: (range: string, metric: string, startTime?: string, endTime?: string, intersectionId?: string, region?: string) => {
    const params = new URLSearchParams()
    params.append('range', range)
    params.append('metric', metric)
    if (startTime) params.append('startTime', startTime)
    if (endTime) params.append('endTime', endTime)
    if (intersectionId) params.append('intersectionId', intersectionId)
    if (region) params.append('region', region)
    return request<Trend>(`/dashboard/trend?${params.toString()}`)
  },
  // The ranking page needs the complete observable set and paginates locally so
  // the rank remains global while users move between pages.
  intersections: (limit = 0, startTime?: string, endTime?: string, region?: string) => {
    const params = new URLSearchParams()
    params.append('limit', String(limit))
    if (startTime) params.append('startTime', startTime)
    if (endTime) params.append('endTime', endTime)
    if (region) params.append('region', region)
    return request<IntersectionSummary[]>(`/dashboard/intersections/top?${params.toString()}`).then((data) => data ?? [])
  },
  alerts: (level = 'all', status = 'all', startTime?: string, endTime?: string, page?: number, pageSize?: number, region?: string) => {
    const params = new URLSearchParams()
    params.append('level', level)
    params.append('status', status)
    if (startTime) params.append('startTime', startTime)
    if (endTime) params.append('endTime', endTime)
	if (page) params.append('page', String(page))
	if (pageSize) params.append('pageSize', String(pageSize))
    if (region) params.append('region', region)
    return request<Alert[]>(`/alerts?${params.toString()}`).then((data) => data ?? [])
  },
  alertsPage: (level = 'all', status = 'all', page = 1, pageSize = 20, region?: string) => {
		const params = new URLSearchParams({ level, status, page: String(page), pageSize: String(pageSize) })
    if (region) params.append('region', region)
		return requestPage<Alert>(`/alerts?${params.toString()}`)
	},
  updateAlert: (id: number, status: 'acknowledge' | 'resolve', operator?: string, comment?: string) => {
    const body: Record<string, any> = {}
    if (operator) body.operator = operator
    if (comment) body.comment = comment
    return request<Alert>(`/alerts/${id}/${status}`, { method: 'PATCH', body: JSON.stringify(body), headers: { 'Content-Type': 'application/json' } })
  },
  imports: (status?: string, startTime?: string, endTime?: string) => {
    const params = new URLSearchParams()
    if (status) params.append('status', status)
    if (startTime) params.append('startTime', startTime)
    if (endTime) params.append('endTime', endTime)
    return request<ImportJob[]>(`/admin/import-jobs?${params.toString()}`).then((data) => data ?? [])
  },
  importCSV: (file: File) => {
    const body = new FormData()
    body.append('file', file)
    return request<ImportJob>('/traffic/import', { method: 'POST', body })
  },
  importJob: (id: number) => request<ImportJob>(`/admin/import-jobs/${id}`),
  importErrors: (id: number) => request<ImportError[]>(`/admin/import-jobs/${id}/errors`).then((data) => data ?? []),
  runs: (taskName?: string, status?: string, startTime?: string, endTime?: string) => {
    const params = new URLSearchParams()
    if (taskName) params.append('taskName', taskName)
    if (status) params.append('status', status)
    if (startTime) params.append('startTime', startTime)
    if (endTime) params.append('endTime', endTime)
    return request<AggregationRun[]>(`/admin/aggregation-runs?${params.toString()}`).then((data) => data ?? [])
  },
  runAggregation: () => request<AggregationRun>('/admin/aggregation-runs/run', { method: 'POST' }),
  history: (startTime?: string, endTime?: string) => {
    const params = new URLSearchParams()
    if (startTime) params.append('startTime', startTime)
    if (endTime) params.append('endTime', endTime)
    return request<AlertHistory[]>(`/admin/alerts/history?${params.toString()}`).then((data) => data ?? [])
  },
}

export function errorMessage(error: unknown) {
  return error instanceof Error ? error.message : '服务暂时不可用'
}
