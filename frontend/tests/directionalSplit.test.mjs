import { test } from 'node:test'
import assert from 'node:assert/strict'
import { countFreshDirectionalSplits, directionalSplits, directionalSyncMessage } from '../src/components/directionalSplit.ts'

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

test('partial station failure reports fresh station count instead of total source failure', () => {
  const rows = directionalSplits(snapshot([
    event(23014, 1, 7), event(23014, 2, 3),
    event(23015, 1, 100), event(23015, 2, 300),
  ], [23014, 23015, 23016]))
  const counts = countFreshDirectionalSplits(rows, base + 300_000)
  assert.deepEqual(counts, { available: 2, total: 3 })
  assert.equal(directionalSyncMessage(counts, counts), '部分更新 · 2/3 个监测站有新观测')
})

test('regional health is not degraded by a failed station in another region', () => {
  assert.equal(directionalSyncMessage({ available: 2, total: 2 }, { available: 2, total: 3 }), '本区域 2 个监测站已更新 · 其他区域 1 个站点暂不可用')
})

test('zero-flow windows are fresh observations; stale, future, missing and invalid windows are not', () => {
  const rows = directionalSplits(snapshot([
    event(23014, 1, 0), event(23014, 2, 0),
    ...[event(23015, 1, 2, -3_600_000), event(23015, 2, 2, -3_600_000)],
    event(23016, 1, 1, 300_000), event(23016, 2, 1, 300_000),
    { ...event(23017, 1, 1), windowStart: 'invalid' }, event(23017, 2, 1),
  ], [23014, 23015, 23016, 23017, 23018]))
  const counts = countFreshDirectionalSplits(rows, base + 300_000)
  assert.deepEqual(counts, { available: 1, total: 5 })
  assert.equal(directionalSyncMessage(counts, counts), '部分更新 · 1/5 个监测站有新观测')
})

test('when no station has fresh observations, preserve the latest records with an explicit count', () => {
  assert.equal(directionalSyncMessage({ available: 0, total: 4 }, { available: 0, total: 4 }), '更新未完成 · 保留最近记录（0/4 个监测站有新观测）')
})

test('failed refresh states that the last observations remain visible', () => {
  assert.equal(directionalSyncMessage({ available: 2, total: 2 }, { available: 2, total: 2 }, true), '数据接口暂不可用 · 仍显示最近观测')
})
