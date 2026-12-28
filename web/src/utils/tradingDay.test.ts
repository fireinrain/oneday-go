import { describe, expect, it } from 'vitest'
import {
  TRADING_DAY_CACHE_KEY,
  cnDateKey,
  msUntilNextCnMidnight,
  readCachedTradingDay,
  writeCachedTradingDay,
} from './tradingDay'

function memoryStorage(initial: Record<string, string> = {}) {
  const data = new Map(Object.entries(initial))
  return {
    getItem: (key: string) => data.get(key) ?? null,
    setItem: (key: string, value: string) => {
      data.set(key, value)
    },
  }
}

describe('tradingDay 按日缓存', () => {
  it('按东八区计算日期键，不依赖设备本地时区', () => {
    // 2026-12-28 15:59:59 UTC = 东八区 23:59:59
    expect(cnDateKey(new Date('2026-12-28T15:59:59Z'))).toBe('20261228')
    // 2026-12-28 16:00:00 UTC = 东八区次日 00:00:00
    expect(cnDateKey(new Date('2026-12-28T16:00:00Z'))).toBe('20261229')
  })

  it('计算到东八区下一个自然日的毫秒数', () => {
    expect(msUntilNextCnMidnight(new Date('2026-12-28T15:59:59.000Z'))).toBe(1000)
    expect(msUntilNextCnMidnight(new Date('2026-12-28T16:00:00.000Z'))).toBe(24 * 60 * 60 * 1000)
    expect(msUntilNextCnMidnight(new Date('2026-12-28T04:00:00.000Z'))).toBe(12 * 60 * 60 * 1000)
  })

  it('当天缓存命中，跨天或脏数据视为无效', () => {
    const storage = memoryStorage()
    writeCachedTradingDay(storage, { date: '20261228', isTradingDay: false })
    expect(readCachedTradingDay(storage, '20261228')).toEqual({
      date: '20261228',
      isTradingDay: false,
    })
    expect(readCachedTradingDay(storage, '20261229')).toBeNull()

    storage.setItem(TRADING_DAY_CACHE_KEY, '{bad json')
    expect(readCachedTradingDay(storage, '20261228')).toBeNull()
    storage.setItem(TRADING_DAY_CACHE_KEY, JSON.stringify({ date: '20261228', isTradingDay: 'yes' }))
    expect(readCachedTradingDay(storage, '20261228')).toBeNull()
  })

  it('存储不可用时不抛出异常', () => {
    const storage = {
      getItem: () => {
        throw new Error('blocked')
      },
      setItem: () => {
        throw new Error('quota')
      },
    }
    expect(readCachedTradingDay(storage, '20261228')).toBeNull()
    expect(() =>
      writeCachedTradingDay(storage, { date: '20261228', isTradingDay: true }),
    ).not.toThrow()
  })
})