// 市场交易时段纯函数：只负责时区换算与时段判断，不依赖 Vue/DOM/网络。
//
// A 股交易日由后端 `/api/trading-day` 与交易日历决定，这里不猜测节假日；
// `cnMarketStatusAt` 在交易日状态未知（null）时返回 null，调用方应按“不轮询”处理。
import { cnClockParts } from './tradingDay'

export type CnSessionPhase = 'open' | 'lunch' | 'closed'
export type CnMarketStatus = 'trading' | 'lunch' | 'closed'

/** A 股连续竞价时段（东八区）：9:15-11:30、13:00-15:00，左闭右开。 */
export function cnSessionPhase(now: Date): CnSessionPhase {
  const { hour, minute } = cnClockParts(now)
  const hm = hour * 100 + minute
  if ((hm >= 915 && hm < 1130) || (hm >= 1300 && hm < 1500)) return 'open'
  if (hm >= 1130 && hm < 1300) return 'lunch'
  return 'closed'
}

/**
 * 将交易日状态与当前时钟合并为界面/轮询可用的状态。
 * tradingDay=null 表示交易日历尚未取到（或请求失败），返回 null，调用方应停止实时轮询。
 */
export function cnMarketStatusAt(now: Date, tradingDay: boolean | null): CnMarketStatus | null {
  if (tradingDay === null) return null
  if (!tradingDay) return 'closed'
  const phase = cnSessionPhase(now)
  return phase === 'open' ? 'trading' : phase
}

export function isCnMarketOpenAt(now: Date, tradingDay: boolean | null): boolean {
  return cnMarketStatusAt(now, tradingDay) === 'trading'
}

/** 东八区小时，用于新闻/热榜夜间降频判断。 */
export function cnHour(now: Date): number {
  return cnClockParts(now).hour
}

/** 东八区夜间：23:00-07:00（用于热榜等非实时行情降频/停止）。 */
export function isCnNight(now: Date): boolean {
  const h = cnHour(now)
  return h >= 23 || h < 7
}


/**
 * 盘后落库数据的低频检查窗口：仅交易日 18:00-23:00（东八区）。
 * 可转债放量池/曾涨停池等由后台 18:00 左右重扫落库，前端只在该窗口低频检查。
 */
export function isCnPoolRefreshWindow(now: Date, tradingDay: boolean | null): boolean {
  if (tradingDay !== true) return false
  const h = cnHour(now)
  return h >= 18 && h < 23
}


/**
 * 集合竞价补刷窗口：仅确认的交易日 9:25-9:31（东八区，含 9:31 分钟）。
 * 集合竞价快照只在盘前有效，窗口外不再轮询。
 */
export function isCnAuctionWindow(now: Date, tradingDay: boolean | null): boolean {
  if (tradingDay !== true) return false
  const { hour, minute } = cnClockParts(now)
  const hm = hour * 100 + minute
  return hm >= 925 && hm <= 931
}

export type UsSessionPhase = 'open' | 'closed'

const US_WEEKDAYS = new Set(['Mon', 'Tue', 'Wed', 'Thu', 'Fri'])
const usFormatter = new Intl.DateTimeFormat('en-US', {
  timeZone: 'America/New_York',
  weekday: 'short',
  hour: '2-digit',
  minute: '2-digit',
  hourCycle: 'h23',
})

function usClockParts(now: Date) {
  const parts = usFormatter.formatToParts(now)
  const get = (type: Intl.DateTimeFormatPartTypes) => parts.find((p) => p.type === type)?.value ?? ''
  return {
    weekday: get('weekday'),
    hour: Number(get('hour')),
    minute: Number(get('minute')),
  }
}

/**
 * 美股常规交易时段：纽约时间周一至周五 9:30-16:00（左闭右开，自动处理 EST/EDT）。
 * 说明：未接入美股交易所节假日历，节假日仍按工作日时段判断；该边界记录在轮询设计文档。
 */
export function usSessionPhase(now: Date): UsSessionPhase {
  const { weekday, hour, minute } = usClockParts(now)
  if (!US_WEEKDAYS.has(weekday)) return 'closed'
  const hm = hour * 60 + minute
  return hm >= 9 * 60 + 30 && hm < 16 * 60 ? 'open' : 'closed'
}

export function isUsMarketOpen(now: Date): boolean {
  return usSessionPhase(now) === 'open'
}
