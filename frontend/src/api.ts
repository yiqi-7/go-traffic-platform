import type { Alert, AlertHistory, AggregationRun, DataStatus, ImportError, ImportJob, IntersectionSummary, Overview, Trend } from './types'

const API_BASE = import.meta.env.VITE_API_BASE_URL ?? '/api'

type Envelope<T> = { code: number | string; message: string; data: T; requestId: string }

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const response = await fetch(`${API_BASE}${path}`, init)
  const envelope = (await response.json()) as Envelope<T>
  if (!response.ok || envelope.code !== 0) throw new Error(envelope.message || '请求失败')
  return envelope.data
}

export const api = {
  overview: () => request<Overview>('/dashboard/overview'),
  dataStatus: () => request<DataStatus>('/admin/data-status'),
  trend: (range: string, metric: string, startTime?: string, endTime?: string, intersectionId?: string) => {
    const params = new URLSearchParams()
    params.append('range', range)
    params.append('metric', metric)
    if (startTime) params.append('startTime', startTime)
    if (endTime) params.append('endTime', endTime)
    if (intersectionId) params.append('intersectionId', intersectionId)
    return request<Trend>(`/dashboard/trend?${params.toString()}`)
  },
  intersections: (limit = 10, startTime?: string, endTime?: string) => {
    const params = new URLSearchParams()
    params.append('limit', String(limit))
    if (startTime) params.append('startTime', startTime)
    if (endTime) params.append('endTime', endTime)
    return request<IntersectionSummary[]>(`/dashboard/intersections/top?${params.toString()}`).then((data) => data ?? [])
  },
  alerts: (level = 'all', status = 'all', startTime?: string, endTime?: string) => {
    const params = new URLSearchParams()
    params.append('level', level)
    params.append('status', status)
    if (startTime) params.append('startTime', startTime)
    if (endTime) params.append('endTime', endTime)
    return request<Alert[]>(`/alerts?${params.toString()}`).then((data) => data ?? [])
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
