import { createApp } from 'vue'
import router from './router'
import App from './App.vue'
import { setUnauthorizedHandler } from './api'
import { clearAuthState } from './auth'
import './styles.css'

// 全局 401：会话失效时清空前端身份并跳转登录页，保留来源地址；并发 401 只处理一次。
let authRedirecting = false
setUnauthorizedHandler(() => {
  clearAuthState()
  const current = router.currentRoute.value
  if (current.path === '/login' || authRedirecting) return
  authRedirecting = true
  const redirect = current.fullPath && current.fullPath !== '/' ? current.fullPath : undefined
  void router
    .replace({ path: '/login', query: { ...(redirect ? { redirect } : {}), expired: '1' } })
    .catch(() => {})
    .finally(() => {
      authRedirecting = false
    })
})

createApp(App).use(router).mount('#app')
