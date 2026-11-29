import { test } from 'node:test'
import assert from 'node:assert/strict'
import { directionalSplits } from '../src/components/directionalSplit.ts'

const base = Date.parse('2026-11-28T05:00:00Z')
const event = (stationId, direction, flowRateKplH, offset = 0) => ({
  stationId, direction, flowRateKplH,
  windowStart: new Date(base + offset).toISOString(),
  windowEnd: new Date(base + offset + 300_000).toISOString(),
  event: { vehicleCount: 0 },
})
const snapshot = (events, ids = [23014]) => ({ stations: ids.map((id) => ({ id })), events })

test('uses unrounded flow rates and keeps each station independent in stable order', () => {
  const rows = directionalSplits(snapshot([
    event(23014, 1, 7), event(23014, 2, 3),
    event(23015, 1, 100), event(23015, 2, 300),
  ], [23015, 23014]))
  assert.deepEqual(rows.map((row) => [row.station.id, row.firstPercent]), [[23014, 70], [23015, 25]])
})

test('missing directions and mismatched windows never imply 100% flow', () => {
  for (const events of [[event(23014, 1, 5)], [event(23014, 1, 5), event(23014, 2, 5, 300_000)]]) {
    const [row] = directionalSplits(snapshot(events))
    assert.equal(row.state, 'missing')
    assert.equal(row.firstPercent, undefined)
  }
})

test('chooses the newest common window, not the newest record of each direction', () => {
  const [row] = directionalSplits(snapshot([
    event(23014, 1, 1), event(23014, 2, 3),
    event(23014, 1, 3, 300_000), event(23014, 2, 1, 300_000),
    event(23014, 1, 999, 600_000),
  ]))
  assert.equal(row.firstPercent, 75)
  assert.equal(row.windowStart, base + 300_000)
})

test('zero total has no percentage; a measured zero in just one direction is valid', () => {
  assert.equal(directionalSplits(snapshot([event(23014, 1, 0), event(23014, 2, 0)]))[0].state, 'zero')
  assert.equal(directionalSplits(snapshot([event(23014, 1, 0), event(23014, 2, 10)]))[0].firstPercent, 0)
  assert.equal(directionalSplits(snapshot([event(23014, 1, 10), event(23014, 2, 0)]))[0].firstPercent, 100)
})

test('invalid flow values are not silently counted as zero', () => {
  for (const value of [-1, NaN, Infinity, null, undefined]) {
    assert.equal(directionalSplits(snapshot([event(23014, 1, value), event(23014, 2, 4)]))[0].state, 'invalid')
  }
})

test('invalid timestamps are not comparable, while longer source windows remain valid', () => {
  const invalid = [event(23014, 1, 5), event(23014, 2, 4)].map((item) => ({ ...item, windowEnd: 'invalid' }))
  assert.equal(directionalSplits(snapshot(invalid))[0].state, 'missing')
  const hourly = [event(23014, 1, 5), event(23014, 2, 4)].map((item) => ({ ...item, windowEnd: new Date(base + 3_600_000).toISOString() }))
  assert.equal(directionalSplits(snapshot(hourly))[0].firstPercent, 5 / 9 * 100)
})
