export type Overview = {
  totalVehicles: number
  activeAlerts: number
  avgSpeed: number
  congestionIndex: number
  hotspot: IntersectionSummary
  updatedAt: string
  dataFreshness: string
}

export type IntersectionSummary = {
  rank: number
  intersectionId: string
  name: string
  zone: string
  totalVehicles: number
  avgSpeed: number
  congestionIndex: number
  status: 'stable' | 'watch' | 'critical'
  updatedAt: string
}

export type TrendPoint = {
  label: string
  timestamp: string
  totalVehicles: number
  avgSpeed: number
  congestionIndex: number
}

export type Trend = {
  metric: string
  range: string
  points: TrendPoint[]
  delta: number
  unit: string
  updatedAt: string
}

export type Alert = {
  id: number
  intersectionId: string
  intersectionName: string
  level: 'critical' | 'warning' | 'info'
  ruleCode: string
  status: 'new' | 'acknowledged' | 'resolved'
  message: string
  triggeredAt: string
  resolvedAt?: string
}

export type ImportError = { rowNumber: number; rawContent?: string; message: string }
export type ImportJob = {
  id: number
  filename: string
  status: string
  totalRows: number
  successRows: number
  failedRows: number
  progress: number
  errorMessage?: string
  createdAt: string
  errors?: ImportError[]
}

export type DataSourceSummary = { name: string; eventCount: number; latestEvent?: string }
export type DataStatus = {
  storage: string
  persistent: boolean
  database: string
  lastPersisted?: string
  persistenceError?: string
  dataSources: DataSourceSummary[]
  demoEnabled: boolean
  totalEvents: number
  activeAlerts: number
  resolvedAlerts: number
  importTotal: number
  importSucceeded: number
  aggregationRuns: number
  aggregationFailed: number
  requestCount: number
  requestErrors: number
  dashboardRequests: number
  dashboardLatencyMs: number
  eventRejected: number
  lastRequestAt?: string
}

export type Page<T> = {
  items: T[]
  total: number
  page: number
  pageSize: number
  pages: number
}

export type AggregationRun = {
  id: number
  taskName: string
  windowType: string
  windowStart: string
  windowEnd: string
  status: string
  processedRows: number
  durationMs: number
  errorMessage?: string
}

export type AlertHistory = {
  id: number
  alertId: number
  fromStatus: string
  toStatus: string
  operator: string
  comment: string
  createdAt: string
}
