export type Overview = {
  totalVehicles: number
  windowSeconds?: number
  countNormalized?: boolean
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
  windowSeconds?: number
  avgSpeed: number
  congestionIndex: number
  status: 'stable' | 'watch' | 'critical'
  updatedAt: string
}

export type TrendPoint = {
  label: string
  timestamp: string
  hasData: boolean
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
  intervalSeconds?: number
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
export type ExternalSourceStatus = {
  name: string
  kind: string
  configured: boolean
  enabled: boolean
  healthy: boolean
  lastSuccessAt?: string
  lastError?: string
  recordsObserved: number
  recordsInserted?: number
  recordsDuplicate?: number
  recordsRejected?: number
  lastAttemptAt?: string
  syncState?: 'ok' | 'partial' | 'failed'
  stationsTotal?: number
  stationsAvailable?: number
  stationFailures?: { stationId: number; reason: string }[]
}
export type DigitrafficStation = {
  id: number
  externalId: string
  name: string
  municipality: string
  roadNumber: number
  latitude: number
  longitude: number
  bearing: number
  direction1: string
  direction2: string
  flowSensor1: number
  flowSensor2: number
  speedSensor1: number
  speedSensor2: number
  intersectionId1: string
  intersectionId2: string
}
export type DigitrafficEvent = {
  event: { id: string; intersectionId: string; eventTime: string; vehicleCount: number; avgSpeed: number; source: string; windowSeconds?: number; measurementKind?: 'rate' | 'raw' }
  stationId: number
  direction: number
  flowRateKplH: number
  countEstimated: boolean
  windowStart: string
  windowEnd: string
  flowSensorId: number
  speedSensorId: number
}
export type DigitrafficSnapshot = {
  stations: DigitrafficStation[]
  events: DigitrafficEvent[]
  dataUpdatedTime?: string
}
export type DigitrafficTraffic = {
  status: ExternalSourceStatus
  snapshot: DigitrafficSnapshot
  semantics: string
}

export type WeathercamObservation = {
  stationId: string
  stationName: string
  presetId: string
  imageUrl: string
  thumbnailUrl?: string
  observedAt: string
  latitude: number
  longitude: number
  collectionStatus?: string
  region?: string
  regionCode?: number
  municipality?: string
}

export type WeathercamSnapshot = {
  sourceName: string
  observedAt?: string
  dataUpdatedTime?: string
  cameras: WeathercamObservation[]
  regionsLoading?: boolean
}

export type WeathercamTraffic = {
  status: ExternalSourceStatus
  snapshot: WeathercamSnapshot
}

export type DataStatus = {
  storage: string
  persistent: boolean
  database: string
  lastPersisted?: string
  persistenceError?: string
  dataSources: DataSourceSummary[]
  externalSources?: ExternalSourceStatus[]
  activeMetricSource?: string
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
