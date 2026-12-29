import { describe, expect, it } from 'vitest'
import {
  cnMarketStatusAt,
  cnSessionPhase,
  isCnAuctionWindow,
  isCnMarketOpenAt,
  isCnNight,
  isCnPoolRefreshWindow,
  isUsMarketOpen,
  usSessionPhase,
} from './marketSession'

// 北京时间 = UTC+8；以下用 UTC 实例构造东八区墙上时间，验证不依赖运行机器时区。
const cn = (iso: string) => new Date(iso)

describe('A 股交易时段（东八区）', () => {
  it('9:15 前未开盘，9:15-11:30 为 open，边界左闭右开', () => {
    expect(cnSessionPhase(cn('2026-12-29T01:14:00Z'))).toBe('closed') // 09:14
    expect(cnSessionPhase(cn('2026-12-29T01:15:00Z'))).toBe('open')   // 09:15
    expect(cnSessionPhase(cn('2026-12-29T03:29:00Z'))).toBe('open')   // 11:29
    expect(cnSessionPhase(cn('2026-12-29T03:30:00Z'))).toBe('lunch')  // 11:30
  })

  it('午休为 lunch，13:00 恢复，15:00 收盘', () => {
    expect(cnSessionPhase(cn('2026-12-29T04:59:00Z'))).toBe('lunch')  // 12:59
    expect(cnSessionPhase(cn('2026-12-29T05:00:00Z'))).toBe('open')   // 13:00
    expect(cnSessionPhase(cn('2026-12-29T06:59:00Z'))).toBe('open')   // 14:59
    expect(cnSessionPhase(cn('2026-12-29T07:00:00Z'))).toBe('closed') // 15:00
  })

  it('必须结合交易日历：非交易日即使在工作日时段也休市', () => {
    const tradingTime = cn('2026-12-29T02:30:00Z') // 10:30 周二
    // 模拟节假日：星期几仍是周二，但交易日历为 false
    expect(isCnMarketOpenAt(tradingTime, false)).toBe(false)
    expect(cnMarketStatusAt(tradingTime, false)).toBe('closed')
    expect(cnMarketStatusAt(tradingTime, true)).toBe('trading')
  })

  it('交易日状态未知时 fail-closed，不轮询', () => {
    const tradingTime = cn('2026-12-29T02:30:00Z')
    expect(cnMarketStatusAt(tradingTime, null)).toBeNull()
    expect(isCnMarketOpenAt(tradingTime, null)).toBe(false)
  })
})

describe('盘后低频窗口与竞价窗口', () => {
  it('可转债/曾涨停池仅在交易日 18:00-23:00 检查', () => {
    expect(isCnPoolRefreshWindow(cn('2026-12-29T09:59:00Z'), true)).toBe(false) // 17:59
    expect(isCnPoolRefreshWindow(cn('2026-12-29T10:00:00Z'), true)).toBe(true)  // 18:00
    expect(isCnPoolRefreshWindow(cn('2026-12-29T14:59:00Z'), true)).toBe(true)  // 22:59
    expect(isCnPoolRefreshWindow(cn('2026-12-29T15:00:00Z'), true)).toBe(false) // 23:00
    expect(isCnPoolRefreshWindow(cn('2026-12-29T11:00:00Z'), false)).toBe(false)
    expect(isCnPoolRefreshWindow(cn('2026-12-29T11:00:00Z'), null)).toBe(false)
  })

  it('集合竞价补刷窗口为交易日 9:25-9:31', () => {
    expect(isCnAuctionWindow(cn('2026-12-29T01:24:00Z'), true)).toBe(false) // 09:24
    expect(isCnAuctionWindow(cn('2026-12-29T01:25:00Z'), true)).toBe(true)  // 09:25
    expect(isCnAuctionWindow(cn('2026-12-29T01:31:59Z'), true)).toBe(true)  // 09:31
    expect(isCnAuctionWindow(cn('2026-12-29T01:32:00Z'), true)).toBe(false) // 09:32
    expect(isCnAuctionWindow(cn('2026-12-29T01:27:00Z'), false)).toBe(false)
  })

  it('夜间按东八区 23:00-07:00 判定', () => {
    expect(isCnNight(cn('2026-12-29T14:59:00Z'))).toBe(false) // 22:59
    expect(isCnNight(cn('2026-12-29T15:00:00Z'))).toBe(true)  // 23:00
    expect(isCnNight(cn('2026-12-29T22:59:00Z'))).toBe(true)  // 06:59
    expect(isCnNight(cn('2026-12-29T23:00:00Z'))).toBe(false) // 07:00
  })
})

describe('美股交易时段（纽约时间，自动处理 DST）', () => {
  it('冬令时 9:30-16:00', () => {
    expect(usSessionPhase(cn('2026-12-29T14:29:00Z'))).toBe('closed') // 09:29 EST
    expect(usSessionPhase(cn('2026-12-29T14:30:00Z'))).toBe('open')   // 09:30 EST
    expect(usSessionPhase(cn('2026-12-29T20:59:00Z'))).toBe('open')   // 15:59 EST
    expect(usSessionPhase(cn('2026-12-29T21:00:00Z'))).toBe('closed') // 16:00 EST
  })

  it('夏令时 9:30-16:00 对应 UTC 提前 1 小时', () => {
    expect(isUsMarketOpen(cn('2026-07-01T13:29:00Z'))).toBe(false) // 09:29 EDT
    expect(isUsMarketOpen(cn('2026-07-01T13:30:00Z'))).toBe(true)  // 09:30 EDT
    expect(isUsMarketOpen(cn('2026-07-01T19:59:00Z'))).toBe(true)  // 15:59 EDT
    expect(isUsMarketOpen(cn('2026-07-01T20:00:00Z'))).toBe(false) // 16:00 EDT
  })

  it('周末休市', () => {
    expect(isUsMarketOpen(cn('2026-12-26T15:00:00Z'))).toBe(false) // 周六 10:00 EST
  })
})
