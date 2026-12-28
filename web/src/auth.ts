import { computed, ref } from 'vue'
import { api } from './api'

// 登录态由后端 HttpOnly Cookie 保存；启动时清理旧版本写入 localStorage 的令牌与身份缓存。
for (const key of ['ffs-token', 'ffs-email', 'ffs-permissions', 'ffs-role', 'ffs-display-name']) {
  localStorage.removeItem(key)
}

export type Role = 'guest' | 'super_admin' | 'admin' | 'viewer'

export const email = ref<string>('')
export const displayName = ref<string>('')
export const role = ref<Role>('guest')
export const permissions = ref<string[]>([])

/** 已登录（任意角色）——保留旧名以兼容既有调用点 */
export const isAdmin = computed(() => role.value !== 'guest')
export const isSuperAdmin = computed(() => role.value === 'super_admin')

/** 是否具备某权限点 */
export function can(perm: string): boolean {
  return permissions.value.includes(perm)
}

export const ROLE_LABEL: Record<Role, string> = {
  guest: '游客',
  super_admin: '超级管理员',
  admin: '管理员',
  viewer: '只读观察员',
}

/** 需登录的页面 → 所需权限点。公开页面不在此列。 */
export const PAGE_PERMISSIONS: Record<string, string> = {
  '/review': 'data:read',
  '/hot-rank': 'data:read',
  '/ff': 'data:read',
  '/cloud': 'data:read',
  '/live': 'data:read',
  '/xuanxue': 'data:read',
  '/nt': 'data:read',
  '/quotes': 'data:read',
  '/data': 'data:read',
  '/track': 'data:read',
  // 自选观察页内按页签再分权限：只读页签（竞价/美股/加密）允许 data:read，
  // 自选/曾涨停/可转债页签及其写操作仍要求 watchlist:write。
  '/watchlist': 'data:read',
  '/pick': 'pick:run',
  '/backtest': 'pick:run',
  '/game': 'game:play',
  '/portfolio': 'portfolio:write',
  '/diary': 'diary:write',
  '/reports': 'reports:read',
}

/** 需登录的页面列表（兼容旧调用） */
export const ADMIN_PAGES = Object.keys(PAGE_PERMISSIONS)

function applyPrincipal(r: {
  role: string
  email: string | null
  display_name: string | null
  permissions: string[]
}) {
  email.value = r.email || ''
  displayName.value = r.display_name || ''
  role.value = (r.role as Role) || 'guest'
  permissions.value = r.permissions || []
}

export async function login(mail: string, password: string) {
  const r = await api.login(mail, password)
  applyPrincipal(r)
}

/** 清除前端身份状态并通知后端吊销会话/清 Cookie；UI 立即登出，不等待网络。 */
export function logout(): Promise<unknown> {
  clearLocal()
  return api.logout().catch(() => {})
}

/** 启动时通过 HttpOnly Cookie 向服务端校验当前身份，并以服务端下发的角色/权限为准。
 *  并发调用共享同一次请求：App.vue 的 onMounted 与路由守卫会在同一瞬间触发。 */
let _verifyInflight: Promise<void> | null = null
export function verify(): Promise<void> {
  if (_verifyInflight) return _verifyInflight
  _verifyInflight = _doVerify().finally(() => { _verifyInflight = null })
  return _verifyInflight
}

async function _doVerify() {
  try {
    const r = await api.authMe()
    if (r.role && r.role !== 'guest') {
      applyPrincipal(r)
    } else {
      clearLocal()
    }
  } catch {
    clearLocal()
  }
}

function clearLocal() {
  email.value = ''
  displayName.value = ''
  role.value = 'guest'
  permissions.value = []
}

/** 供全局 401 处理清空当前身份状态（不等待网络）。 */
export function clearAuthState() {
  clearLocal()
}
