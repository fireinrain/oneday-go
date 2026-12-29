// 交易日状态的按日缓存与刷新时机。
//
// 交易日接口的结果在自然日内不会变化：A 股是否开市由 trade_calendar 决定，
// 不会盘中修正。因此前端只在「当天第一次需要」时请求一次，后续刷新/重开页面
// 直接复用 localStorage，等到东八区零点后再取新一天的结果。

export interface TradingDaySnapshot {
  date: string // 东八区日期 YYYYMMDD
  isTradingDay: boolean
}

export const TRADING_DAY_CACHE_KEY = 'ffs-trading-day'

const CN_TIME_ZONE = 'Asia/Shanghai'

export function cnClockParts(now: Date) {
  const parts = new Intl.DateTimeFormat('en-GB', {
    timeZone: CN_TIME_ZONE,
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
    hourCycle: 'h23',
  }).formatToParts(now)
  const get = (type: Intl.DateTimeFormatPartTypes) => parts.find((p) => p.type === type)?.value ?? '0'
  return {
    year: get('year'),
    month: get('month'),
    day: get('day'),
    hour: Number(get('hour')),
    minute: Number(get('minute')),
    second: Number(get('second')),
  }
}

/** 东八区日期键（YYYYMMDD），用于判断缓存是否属于今天。 */
export function cnDateKey(now: Date): string {
  const { year, month, day } = cnClockParts(now)
  return `${year}${month}${day}`
}

/**
 * 距东八区下一个自然日 00:00 的毫秒数。
 * 东八区无夏令时，一天固定 24 小时，按当天已过时长反推即可。
 */
export function msUntilNextCnMidnight(now: Date): number {
  const { hour, minute, second } = cnClockParts(now)
  const elapsed = ((hour * 60 + minute) * 60 + second) * 1000 + now.getMilliseconds()
  return 24 * 60 * 60 * 1000 - elapsed
}

/** 读取当天的交易日缓存；无缓存、已过期或脏数据返回 null。 */
export function readCachedTradingDay(
  storage: Pick<Storage, 'getItem'>,
  today: string,
): TradingDaySnapshot | null {
  try {
    const raw = storage.getItem(TRADING_DAY_CACHE_KEY)
    if (!raw) return null
    const parsed: unknown = JSON.parse(raw)
    if (!parsed || typeof parsed !== 'object') return null
    const candidate = parsed as Partial<TradingDaySnapshot>
    if (
      candidate.date !== today ||
      typeof candidate.isTradingDay !== 'boolean'
    ) {
      return null
    }
    return { date: candidate.date, isTradingDay: candidate.isTradingDay }
  } catch {
    return null
  }
}

/** 写入交易日缓存；localStorage 不可用/配额满时静默降级为仅本次会话有效。 */
export function writeCachedTradingDay(
  storage: Pick<Storage, 'setItem'>,
  snapshot: TradingDaySnapshot,
): void {
  try {
    storage.setItem(TRADING_DAY_CACHE_KEY, JSON.stringify(snapshot))
  } catch {
    // 忽略：缓存失败不应影响页面状态。
  }
}
