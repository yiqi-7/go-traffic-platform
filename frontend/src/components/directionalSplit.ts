import type { DigitrafficSnapshot, DigitrafficStation } from '../types'

export type DirectionalSplit = {
  station: DigitrafficStation
  state: 'ready' | 'missing' | 'invalid' | 'zero'
  firstPercent?: number
  windowStart?: number
  windowEnd?: number
}

// Compare one cross-section in one fixed window. Never add neighboring stations.
export function directionalSplits(snapshot: DigitrafficSnapshot, region = ''): DirectionalSplit[] {
  return [...(snapshot.stations ?? [])].filter((station) => !region || station.municipality.trim().toLocaleLowerCase() === region.trim().toLocaleLowerCase()).sort((a, b) => a.id - b.id).map((station) => {
    const events = (snapshot.events ?? []).filter((item) => item.stationId === station.id)
    const firstDirection = events.filter((item) => item.direction === 1)
    const secondDirection = events.filter((item) => item.direction === 2)
    const pairs = firstDirection.flatMap((first) => {
      const start = Date.parse(first.windowStart)
      const end = Date.parse(first.windowEnd)
      if (!Number.isFinite(start) || !Number.isFinite(end) || end - start !== 300_000) return []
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
