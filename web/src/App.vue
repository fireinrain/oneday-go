<script setup lang="ts">
import { RouterView, useRoute, useRouter } from 'vue-router'
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { ADMIN_PAGES, PAGE_PERMISSIONS, ROLE_LABEL, can, displayName, email, isAdmin, login, logout, role, verify } from './auth'
import AlertCenter from './components/AlertCenter.vue'
import KlineSwitchHost from './components/KlineSwitchHost.vue'
import ThemePicker from './components/ThemePicker.vue'
import { startAlertEngine, stopAlertEngine } from './alerts/localAlerts'
import { http } from './api'
import { useDialog } from './composables/useDialog'
import { cnDateKey, msUntilNextCnMidnight, readCachedTradingDay, writeCachedTradingDay } from './utils/tradingDay'

const route = useRoute()
const router = useRouter()

const collapsed = ref(localStorage.getItem('ffs-sidebar') === '1')
const isMobile = ref(false)
const mobileMenuOpen = ref(false)

function checkMobile() {
  isMobile.value = window.innerWidth <= 768
  // 只设「首次进入」的默认值：用户手动展开/收起后写进 localStorage，
  // 窗口缩放不应再把他的选择覆盖掉。
  if (!localStorage.getItem('ffs-sidebar')) {
    collapsed.value = window.innerWidth <= 1024
  }
}

function toggleCollapse() {
  if (isMobile.value) {
    mobileMenuOpen.value = !mobileMenuOpen.value
  } else {
    collapsed.value = !collapsed.value
    localStorage.setItem('ffs-sidebar', collapsed.value ? '1' : '0')
  }
}

function closeMobileMenu() {
  mobileMenuOpen.value = false
}

const navs = [
  { path: '/hot-rank', label: '全网热榜', icon: '☀', perm: 'data:read' },
  { path: '/watchlist', label: '自选观察', icon: '☆', perm: 'data:read' },
  { path: '/review', label: '每日复盘', icon: '◧', perm: 'data:read' },
  { path: '/ff', label: '资金趋势', icon: '◉', perm: 'data:read' },
  { path: '/cloud', label: '大盘云图', icon: '☁', perm: 'data:read' },
  { path: '/live', label: '盘面动态', icon: '✳', perm: 'data:read' },
  { path: '/track', label: '涨停跟踪', icon: '⊕', perm: 'data:read' },
  { path: '/pick', label: '策略选股', icon: '◆', perm: 'pick:run' },
  { path: '/game', label: '模拟游戏', icon: '◈', perm: 'game:play' },
  { path: '/portfolio', label: '组合模拟', icon: '▦', perm: 'portfolio:write' },
  { path: '/diary', label: '复盘日记', icon: '✎', perm: 'diary:write' },
  { path: '/reports', label: '每日报告', icon: '▤', perm: 'reports:read' },
  { path: '/xuanxue', label: '玄学预测', icon: '☯', perm: 'data:read' },
  { path: '/nt', label: '国家投资', icon: '⚖', perm: 'data:read' },
  { path: '/quotes', label: '股市名言', icon: '❝', perm: 'data:read' },
  { path: '/data', label: '数据管理', icon: '⛁', perm: 'data:read' },
]

const active = computed(() => route.path)
const isLoginPage = computed(() => route.path === '/login')

// 受限菜单按权限点过滤：只读观察员只看得到有权限的页
const visibleNavs = computed(() => navs.filter((n) => !n.perm || can(n.perm)))

// 登录弹窗
const loginOpen = ref(false)
const loginEmail = ref('')
const pwd = ref('')
const loginErr = ref('')
const loggingIn = ref(false)
let redirect: string | null = null

function go(n: { path: string; label?: string; admin?: boolean; perm?: string }) {
  const needed = n.perm || (n.admin ? PAGE_PERMISSIONS[n.path] : undefined)
  if (needed && !can(needed)) {
    redirect = n.path
    loginErr.value = `当前账号缺少访问「${n.label || n.path}」的权限，请切换有权限的账号`
    loginOpen.value = true
    closeMobileMenu()
    return
  }
  router.push(n.path)
  closeMobileMenu()
}

function openLogin() {
  // 游客直接进独立登录页；已登录但缺权限时才用弹窗切换账号。
  if (!isAdmin.value) {
    router.push({ path: '/login', query: route.fullPath === '/' ? {} : { redirect: route.fullPath } })
    return
  }
  redirect = null
  loginErr.value = ''
  loginOpen.value = true
}

function closeLogin() {
  loginOpen.value = false
  pwd.value = ''
  loginErr.value = ''
}

const { dialogRef: loginDialogRef } = useDialog(loginOpen, { onClose: closeLogin })
const mobileDialogOpen = computed(() => isMobile.value && mobileMenuOpen.value)
const { dialogRef: mobileDialogRef } = useDialog(mobileDialogOpen, { onClose: closeMobileMenu })

async function submitLogin() {
  if (!loginEmail.value.trim() || !pwd.value) {
    loginErr.value = '请输入邮箱和密码'
    return
  }
  loggingIn.value = true
  loginErr.value = ''
  try {
    await login(loginEmail.value.trim(), pwd.value)
    const to = redirect || route.path
    redirect = null
    closeLogin()
    if (to !== route.path) router.push(to)
  } catch (e: any) {
    loginErr.value = e?.message || '登录失败'
  } finally {
    loggingIn.value = false
  }
}

function doLogout() {
  void logout()
  router.push('/login')
}

watch(
  () => `${route.query.login || ''}|${route.query.denied || ''}`,
  (key) => {
    if (!key.startsWith('1|')) return
    if (!isAdmin.value) {
      // 游客不带登录态参数，避免登录后重定向回带 login=1 的地址再次触发弹窗。
      const raw = typeof route.query.redirect === 'string' ? route.query.redirect : route.path
      const redirectPath = raw && raw.startsWith('/') && !raw.startsWith('//') ? raw : '/review'
      void router.replace({ path: '/login', query: { redirect: redirectPath } })
      return
    }
    const denied = typeof route.query.denied === 'string' ? route.query.denied : ''
    redirect = denied || null
    loginErr.value = denied
      ? `当前账号没有访问 ${denied} 页面的权限，请切换有权限的账号或联系管理员`
      : ''
    loginOpen.value = true
  },
)

const isFullscreen = ref(false)

function toggleFullscreen() {
  if (!document.fullscreenElement) {
    document.documentElement.requestFullscreen().catch(() => {})
  } else {
    document.exitFullscreen().catch(() => {})
  }
}

function onFullscreenChange() {
  isFullscreen.value = !!document.fullscreenElement
}

const nowTime = ref('')
const isTradingDay = ref<boolean | null>(null)
let clockTimer: ReturnType<typeof setInterval> | null = null

// A股盘面状态：交易日 9:15-11:30/13:00-15:00=交易，11:30-13:00=午休，其余/非交易日=休市。
// 依赖 nowTime 的秒级 tick，确保边界自动切换。
const marketStatus = computed<'trading' | 'lunch' | 'closed' | null>(() => {
  if (isTradingDay.value !== true) return isTradingDay.value === false ? 'closed' : null
  void nowTime.value
  const now = new Date()
  const hm = now.getHours() * 100 + now.getMinutes()
  if ((hm >= 915 && hm < 1130) || (hm >= 1300 && hm < 1500)) return 'trading'
  if (hm >= 1130 && hm < 1300) return 'lunch'
  return 'closed'
})

const marketStatusLabel = computed(() => {
  if (marketStatus.value === 'trading') return '交易'
  if (marketStatus.value === 'lunch') return '午休'
  if (marketStatus.value === 'closed') return '休市'
  return ''
})

function updateClock() {
  const now = new Date()
  const y = now.getFullYear()
  const mo = String(now.getMonth() + 1).padStart(2, '0')
  const d = String(now.getDate()).padStart(2, '0')
  const h = String(now.getHours()).padStart(2, '0')
  const m = String(now.getMinutes()).padStart(2, '0')
  const s = String(now.getSeconds()).padStart(2, '0')
  nowTime.value = `${y}-${mo}-${d} ${h}:${m}:${s}`
}

// 交易日状态每天只请求一次：成功结果（含服务端日期）缓存在 localStorage，
// 当天刷新/重开页面直接复用，等到东八区零点后再强制刷新。
// 网络失败不写缓存，5 分钟后重试，避免一次失败让状态空一整天。
const TRADING_RETRY_MS = 300_000
let tradingTimer: ReturnType<typeof setTimeout> | null = null
let tradingGeneration = 0

function clearTradingTimer() {
  if (tradingTimer) clearTimeout(tradingTimer)
  tradingTimer = null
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
  // 跨日或失败重试时先清掉上一轮状态，避免把昨天的「交易/休市」显示到今天。
  isTradingDay.value = null
  try {
    const res = await http.get('/api/trading-day')
    if (generation !== tradingGeneration || !isAdmin.value) return
    const data = res.data
    if (typeof data?.is_trading_day !== 'boolean') throw new Error('invalid trading-day payload')
    isTradingDay.value = data.is_trading_day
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
    isTradingDay.value = cached.isTradingDay
    scheduleTradingRefresh(msUntilNextCnMidnight(new Date()) + 1000, generation)
    return
  }
  void refreshTradingDay(generation)
}

function stopTradingDayWatch() {
  tradingGeneration += 1
  clearTradingTimer()
}

// 交易日历需登录才能访问：仅在已登录时检查/拉取，游客不发请求；退出登录立刻停止并清空角标。
watch(
  isAdmin,
  (v) => {
    if (v) startTradingDayWatch()
    else {
      stopTradingDayWatch()
      isTradingDay.value = null
    }
  },
  { immediate: true },
)

onMounted(() => {
  verify()
  updateClock()
  clockTimer = setInterval(updateClock, 1000)
  document.addEventListener('fullscreenchange', onFullscreenChange)
  checkMobile()
  window.addEventListener('resize', checkMobile)
  // 预警判定是纯前端的：页面打开时每 5s 跑一轮，切回标签页立刻补一轮。
  // 只启动一次（模块内部幂等），与登录状态无关——游客没有规则，扫描会直接跳过。
  startAlertEngine()
})

onUnmounted(() => {
  if (clockTimer) { clearInterval(clockTimer); clockTimer = null }
  stopTradingDayWatch()
  stopAlertEngine()
  document.removeEventListener('fullscreenchange', onFullscreenChange)
  window.removeEventListener('resize', checkMobile)
})
</script>

<template>
  <RouterView v-if="isLoginPage" />
  <div v-else class="app-shell">
    <aside class="sidebar" :class="{ collapsed }">
      <div class="logo">
        <span class="dot" :class="marketStatus ?? ''" />
        <span class="nav-label">日盈一个点</span>
        <span v-if="!collapsed && marketStatus" class="market-tag" :class="marketStatus">{{ marketStatusLabel }}</span>
      </div>
      <div v-if="!collapsed" class="logo-sub">
        <span class="clock">{{ nowTime }}</span>
      </div>
      <nav>
        <div
          v-for="n in visibleNavs"
          :key="n.path"
          class="nav-item"
          :class="{ active: active === n.path }"
          role="button"
          tabindex="0"
          :aria-current="active === n.path ? 'page' : undefined"
          @click="go(n)"
          @keydown.enter.prevent="go(n)"
          @keydown.space.prevent="go(n)"
          :title="collapsed ? n.label : undefined"
        >
          <span>{{ n.icon }}</span>
          <span class="nav-label">{{ n.label }}</span>
        </div>
      </nav>
      <div class="account">
        <div v-if="isAdmin" class="acct-row">
          <span class="acct-name nav-label" :title="email">
            {{ ROLE_LABEL[role] }}<template v-if="displayName || email"> · {{ displayName || email }}</template>
          </span>
          <button class="ghost acct-btn" @click="doLogout">退出</button>
        </div>
        <div v-else class="acct-row">
          <span class="acct-name muted nav-label">游客</span>
          <button class="ghost acct-btn" @click="openLogin">登录</button>
        </div>
      </div>
      <div class="sidebar-footer">
        <button
          class="ghost fs-btn"
          @click="toggleFullscreen"
          :title="isFullscreen ? '退出全屏' : '全屏'"
          :aria-label="isFullscreen ? '退出全屏' : '全屏'"
        >
          <svg v-if="!isFullscreen" viewBox="0 0 16 16" width="14" height="14" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round">
            <path d="M2 6V2h4M10 2h4v4M14 10v4h-4M6 14H2v-4"/>
          </svg>
          <svg v-else viewBox="0 0 16 16" width="14" height="14" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round">
            <path d="M6 2v4H2M10 2v4h4M14 10v4h-4M2 10v4h4"/>
          </svg>
        </button>
        <ThemePicker compact />
        <button
          class="fold-btn ghost"
          @click="toggleCollapse"
          :title="isMobile ? '菜单' : (collapsed ? '展开侧边栏' : '收起侧边栏')"
          :aria-label="isMobile ? '菜单' : (collapsed ? '展开侧边栏' : '收起侧边栏')"
          :aria-expanded="isMobile ? mobileMenuOpen : !collapsed"
        >
          {{ isMobile ? '☰' : (collapsed ? '»' : '«') }}
        </button>
      </div>
    </aside>
    <main class="main" :class="{ tight: route.path === '/cloud' }">
      <header v-if="isMobile" class="mobile-topbar">
        <button class="ghost topbar-btn" @click="toggleCollapse" aria-label="菜单">☰</button>
        <span class="topbar-title">日盈一个点</span>
        <div class="topbar-right">
          <span
            v-if="marketStatus"
            class="topbar-market"
            :class="marketStatus"
          >{{ marketStatusLabel }}</span>
          <ThemePicker compact :up="false" />
        </div>
      </header>
      <RouterView />
    </main>

    <div v-if="loginOpen" class="login-mask" @click.self="closeLogin">
      <div ref="loginDialogRef" class="login-card" role="dialog" aria-modal="true" aria-labelledby="app-login-title" tabindex="-1">
        <h3 id="app-login-title">用户/管理员登录</h3>
        <div class="muted" style="font-size: 12px; margin-bottom: 12px">
          使用管理员分配的用户名或邮箱登录；游客可直接浏览其它页面。
        </div>
        <input
          v-model="loginEmail"
          type="email"
          placeholder="用户或管理员邮箱/用户名"
          aria-label="账号"
          autocomplete="username"
          autofocus
          @keyup.enter="submitLogin"
        />
        <input
          v-model="pwd"
          type="password"
          placeholder="用户或管理员密码"
          aria-label="密码"
          autocomplete="current-password"
          style="margin-top: 8px"
          @keyup.enter="submitLogin"
        />
        <div v-if="loginErr" class="down" role="alert" style="font-size: 12px; margin-top: 8px">{{ loginErr }}</div>
        <div class="flex gap8" style="justify-content: flex-end; margin-top: 16px">
          <button class="ghost" @click="closeLogin">取消</button>
          <button :disabled="loggingIn" @click="submitLogin">
            {{ loggingIn ? '登录中…' : '登录' }}
          </button>
        </div>
      </div>
    </div>

    <div v-if="isMobile && mobileMenuOpen" class="mobile-overlay" @click="closeMobileMenu">
      <div ref="mobileDialogRef" class="mobile-menu" role="dialog" aria-modal="true" aria-label="导航菜单" tabindex="-1" @click.stop>
        <div class="mobile-menu-header">
          <span class="dot" style="width:9px;height:9px;border-radius:50%;background:var(--up);box-shadow:0 0 10px var(--up);display:inline-block"></span>
          <span style="font-weight:700;margin-left:8px">日盈一个点</span>
          <button class="ghost" style="margin-left:auto;padding:4px 10px" aria-label="关闭菜单" @click="closeMobileMenu">✕</button>
        </div>
        <nav class="mobile-nav">
          <div
            v-for="n in visibleNavs"
            :key="n.path"
            class="nav-item"
            :class="{ active: active === n.path }"
            role="button"
            tabindex="0"
            :aria-current="active === n.path ? 'page' : undefined"
            @click="go(n)"
            @keydown.enter.prevent="go(n)"
            @keydown.space.prevent="go(n)"
          >
            <span>{{ n.icon }}</span>
            <span>{{ n.label }}</span>
          </div>
        </nav>
        <!-- 账号与主题以前只在桌面侧边栏，手机抽屉里没有 → 移动端根本登不上也切不了主题 -->
        <div class="mobile-account">
          <div v-if="isAdmin" class="acct-row">
            <span class="acct-name" :title="email">
              {{ ROLE_LABEL[role] }}<template v-if="displayName || email"> · {{ displayName || email }}</template>
            </span>
            <button class="ghost acct-btn" @click="doLogout(); closeMobileMenu()">退出</button>
          </div>
          <div v-else class="acct-row">
            <span class="acct-name muted">游客</span>
            <button class="ghost acct-btn" @click="openLogin(); closeMobileMenu()">登录</button>
          </div>
        </div>
        <div class="mobile-actions">
          <button class="ghost" @click="toggleFullscreen">{{ isFullscreen ? '退出全屏' : '全屏' }}</button>
          <ThemePicker />
        </div>
      </div>
    </div>
    <!-- 全站预警中心：规则存浏览器本地，页面打开时每 5s 判定 + 铃铛/未读/提示音/桌面通知 -->
    <AlertCenter />
    <KlineSwitchHost />
  </div>
</template>

<style scoped>
.account {
  margin-top: auto;
  padding: 8px 12px;
  border-top: 1px solid var(--line, #30363d);
}
.acct-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  font-size: 12px;
}
.sidebar.collapsed .account {
  padding: 8px 6px;
}
.acct-btn {
  padding: 2px 8px;
  font-size: 12px;
}
.login-mask {
  position: fixed;
  inset: 0;
  background: rgba(0, 0, 0, 0.55);
  display: flex;
  align-items: center;
  justify-content: center;
  z-index: 1000;
}
.login-card {
  width: min(360px, 92vw);
  background: var(--panel, #161b22);
  border: 1px solid var(--line, #30363d);
  border-radius: 10px;
  padding: 20px;
}
.login-card h3 {
  margin: 0 0 8px;
}
.login-card input {
  width: 100%;
  box-sizing: border-box;
}
.logo {
  display: flex;
  align-items: center;
  flex-wrap: nowrap;
}
.market-tag {
  font-size: 11px;
  font-weight: 600;
  padding: 1px 6px;
  border-radius: 4px;
  margin-left: 8px;
  white-space: nowrap;
}
.market-tag.trading {
  color: var(--up);
  background: color-mix(in srgb, var(--up) 12%, transparent);
}
.market-tag.lunch {
  color: var(--gold);
  background: color-mix(in srgb, var(--gold) 12%, transparent);
}
.market-tag.closed {
  color: var(--down);
  background: color-mix(in srgb, var(--down) 12%, transparent);
}
.logo-sub {
  display: flex;
  align-items: center;
  margin: -14px 8px 16px 25px;
  font-size: 11px;
}
.clock {
  font-weight: 400;
  color: var(--text-dim);
  font-variant-numeric: tabular-nums;
}
.mobile-overlay {
  position: fixed;
  inset: 0;
  background: rgba(0, 0, 0, 0.5);
  z-index: 900;
  display: flex;
  align-items: flex-start;
  justify-content: flex-start;
}
.mobile-topbar {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 10px 12px;
  background: var(--bg-soft);
  border-bottom: 1px solid var(--border);
}
.topbar-btn {
  padding: 4px 10px;
  font-size: 16px;
  line-height: 1;
}
/* 移动顶栏里的主题按钮和 topbar-btn 等高 */
.topbar-right .theme-picker :deep(.theme-trigger) {
  padding: 4px 10px;
  font-size: 16px;
}
/* 侧栏底栏三按钮严格等宽等高：用 grid 避免 flex 对「按钮」和「包裹主题的 div」分配不一致 */
.sidebar-footer {
  display: grid;
  grid-template-columns: repeat(3, 1fr);
}
.sidebar-footer > button,
.sidebar-footer .theme-picker :deep(.theme-trigger) {
  height: 34px;
  width: 100%;
  justify-content: center;
}
.sidebar-footer .theme-picker {
  min-width: 0;
}
/* 折叠态侧栏底栏仍是纵向排列 */
.sidebar.collapsed .sidebar-footer {
  display: flex;
  flex-direction: column;
}
.topbar-title {
  font-weight: 700;
  font-size: 15px;
}
.topbar-right {
  margin-left: auto;
  display: flex;
  align-items: center;
  gap: 8px;
}
.topbar-market {
  font-size: 11px;
  font-weight: 600;
  padding: 1px 6px;
  border-radius: 4px;
  white-space: nowrap;
  color: var(--text-dim);
  background: var(--panel);
}
.topbar-market.trading {
  color: var(--up);
  background: color-mix(in srgb, var(--up) 12%, transparent);
}
.topbar-market.lunch {
  color: var(--gold);
  background: color-mix(in srgb, var(--gold) 12%, transparent);
}
.topbar-market.closed {
  color: var(--down);
  background: color-mix(in srgb, var(--down) 12%, transparent);
}
.mobile-menu {
  width: min(260px, 82vw);
  /* 100dvh：iOS 地址栏收起/展开时 100vh 会高于可视区，底部按钮被顶出屏幕 */
  height: 100vh;
  height: 100dvh;
  background: var(--bg-soft);
  border-right: 1px solid var(--border);
  padding: 16px 12px;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}
/* 只让菜单列表滚动，账号与主题按钮常驻底部（16 个菜单项在手机上必然超出屏高） */
.mobile-nav {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  -webkit-overflow-scrolling: touch;
  margin: 0 -4px;
  padding: 0 4px;
}
.mobile-account {
  flex: 0 0 auto;
  margin-top: 10px;
  padding-top: 10px;
  border-top: 1px solid var(--border);
}
.mobile-menu .acct-name {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.mobile-actions {
  flex: 0 0 auto;
  display: flex;
  gap: 8px;
  margin-top: 8px;
}
.mobile-actions button {
  flex: 1;
}
.mobile-menu-header {
  display: flex;
  align-items: center;
  margin-bottom: 16px;
  padding-bottom: 12px;
  border-bottom: 1px solid var(--border);
}
.mobile-menu .nav-item {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 10px 12px;
  border-radius: 8px;
  color: var(--text-dim);
  margin-bottom: 4px;
  cursor: pointer;
  font-weight: 500;
}
.mobile-menu .nav-item:hover {
  background: var(--panel);
  color: var(--text);
}
.mobile-menu .nav-item.active {
  background: rgba(88, 166, 255, 0.14);
  color: var(--accent);
}
</style>