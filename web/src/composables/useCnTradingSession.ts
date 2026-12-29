// 全站共享的 A 股交易时段状态。
//
// 数据源：GET /api/trading-day（后端按交易日历判定，整年未收录时才按工作日近似）。
// 缓存策略：成功结果按东八区自然日写入 localStorage，当天重开页面不再请求；
// 跨日自动刷新；网络失败不落缓存，5 分钟后重试，期间交易日状态为 null，
// 所有实时轮询应 fail-closed（未知即不轮询），避免节假日/断网时继续空转。
import { computed, effectScope, ref, watch, type ComputedRef, type Ref } from 'vue'
import { http } from '../api'
import { isAdmin } from '../auth'
import { cnDateKey, msUntilNextCnMidnight, readCachedTradingDay, writeCachedTradingDay } from '../utils/tradingDay'
import { cnMarketStatusAt, cnSessionPhase, isCnAuctionWindow, isCnPoolRefreshWindow, type CnMarketStatus } from '../utils/marketSession'

const TRADING_RETRY_MS = 300_000
// 1s tick：让 9:15 / 11:30 / 13:00 / 15:00 等边界在 1s 内生效。
// 单例定时器全局只跑一份，开销可忽略。
const CLOCK_TICK_MS = 1_000

const tradingDay = ref<boolean | null>(null)
const now = ref(new Date())

let initialized = false
let globalScope: ReturnType<typeof effectScope> | null = null
let clockTimer: ReturnType<typeof setInterval> | null = null
let tradingTimer: ReturnType<typeof setTimeout> | null = null
let tradingGeneration = 0

function clearTradingTimer() {
  if (tradingTimer !== null) {
    clearTimeout(tradingTimer)
    tradingTimer = null
  }
}

function scheduleTradingRefresh(delay: number, generation: number) {
  clearTradingTimer()
  tradingTimer = setTimeout(() => {
    tradingTimer = null
    if (generation !== tradingGeneration || !isAdmin.value) return
    void refreshTradingDay(generation)
  }, delay)
}

async function refreshTradingDay(generation: number) {
  // 跨日或失败重试时先清空上一轮状态，避免把昨天的“交易/休市”沿用到今天。
  tradingDay.value = null
  try {
    const res = await http.get('/api/trading-day')
    if (generation !== tradingGeneration || !isAdmin.value) return
    const data = res.data
    if (typeof data?.is_trading_day !== 'boolean') throw new Error('invalid trading-day payload')
    tradingDay.value = data.is_trading_day
    const serverDate = typeof data?.date === 'string' && /^\d{8}$/.test(data.date)
      ? data.date
      : cnDateKey(new Date())
    writeCachedTradingDay(localStorage, { date: serverDate, isTradingDay: data.is_trading_day })
    scheduleTradingRefresh(msUntilNextCnMidnight(new Date()) + 1000, generation)
  } catch {
    if (generation !== tradingGeneration || !isAdmin.value) return
    // 失败只做重试，不落缓存；最多睡到次日零点附近，避免越过自然日。
    const delay = Math.min(TRADING_RETRY_MS, msUntilNextCnMidnight(new Date()) + 1000)
    scheduleTradingRefresh(delay, generation)
  }
}

function startTradingDayWatch() {
  stopTradingDayWatch()
  const generation = tradingGeneration
  const cached = readCachedTradingDay(localStorage, cnDateKey(new Date()))
  if (cached) {
    tradingDay.value = cached.isTradingDay
    scheduleTradingRefresh(msUntilNextCnMidnight(new Date()) + 1000, generation)
    return
  }
  void refreshTradingDay(generation)
}

function stopTradingDayWatch() {
  tradingGeneration += 1
  clearTradingTimer()
}

function tickClock() {
  now.value = new Date()
}

function onVisibility() {
  if (!document.hidden) tickClock()
}

function ensureStarted() {
  if (initialized) return
  initialized = true
  tickClock()
  clockTimer = setInterval(tickClock, CLOCK_TICK_MS)
  if (typeof document !== 'undefined') {
    document.addEventListener('visibilitychange', onVisibility)
  }
  // 自建长期 effect scope：模块级共享状态随应用生命周期存在，不随首次调用组件卸载而失效。
  globalScope = effectScope(true)
  globalScope.run(() => {
    watch(
      isAdmin,
      (v) => {
        if (v) startTradingDayWatch()
        else {
          stopTradingDayWatch()
          tradingDay.value = null
        }
      },
      { immediate: true },
    )
  })
}

export interface CnTradingSession {
  tradingDay: Ref<boolean | null>
  phase: ComputedRef<'open' | 'lunch' | 'closed'>
  marketStatus: ComputedRef<CnMarketStatus | null>
  isOpen: ComputedRef<boolean>
  statusLabel: ComputedRef<string>
  poolRefreshWindow: ComputedRef<boolean>
  auctionWindow: ComputedRef<boolean>
}

/**
 * 获取共享 A 股交易会话状态；可被任意页面/App 调用，内部只初始化一次。
 * `isOpen` 为 true 当且仅当：交易日已确认 + 当前处于 9:15-11:30 或 13:00-15:00。
 */
export function useCnTradingSession(): CnTradingSession {
  ensureStarted()
  const phase = computed(() => cnSessionPhase(now.value))
  const marketStatus = computed<CnMarketStatus | null>(() => {
    return cnMarketStatusAt(now.value, tradingDay.value)
  })
  const isOpen = computed(() => marketStatus.value === 'trading')
  const poolRefreshWindow = computed(() => isCnPoolRefreshWindow(now.value, tradingDay.value))
  const auctionWindow = computed(() => isCnAuctionWindow(now.value, tradingDay.value))
  const statusLabel = computed(() => {
    if (marketStatus.value === 'trading') return '交易'
    if (marketStatus.value === 'lunch') return '午休'
    if (marketStatus.value === 'closed') return '休市'
    return ''
  })
  return { tradingDay, phase, marketStatus, isOpen, statusLabel, poolRefreshWindow, auctionWindow }
}
