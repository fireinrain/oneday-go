// 统一把 Axios/业务错误转换为可安全展示给最终用户的中文提示。
//
// 后端 P1-2 已对 5xx 做脱敏，但前端不能假设所有上游/代理/未来接口都可靠：
// - 5xx 一律不展示后端 message，只给稳定文案（可附 request_id 便于排查）；
// - 4xx 仅接受短中文业务提示，出现 URL、文件路径、SQL、堆栈、凭证等内部痕迹时
//   丢弃后端原文，按状态码给兜底文案；
// - 网络错误/超时/取消不把底层异常文本直接展示；
// - 不把原始 response 挂到 Error 上，避免页面绕过统一处理读取 response.data.message。

export interface ApiErrorLike {
  message?: string
  code?: string
  name?: string
  response?: {
    status?: number
    data?: unknown
    headers?: Record<string, unknown>
  } | null
}

export interface UserFacingError {
  message: string
  status?: number
  requestId?: string
  canceled?: boolean
}

const STATUS_FALLBACK: Record<number, string> = {
  400: '请求参数有误，请检查后重试',
  401: '登录已失效，请重新登录',
  403: '当前账号没有执行该操作的权限',
  404: '请求的资源不存在',
  405: '当前请求方式不被支持',
  408: '请求超时，请稍后重试',
  409: '操作冲突，请刷新后重试',
  413: '提交内容过大，请精简后重试',
  415: '提交的数据格式不受支持',
  422: '提交内容校验未通过，请检查后重试',
  429: '操作过于频繁，请稍后再试',
}

// 这些模式命中时说明后端/代理把内部细节带到了 message 中，不能展示给用户。
const UNSAFE_MESSAGE_PATTERNS: RegExp[] = [
  /https?:\/\//i,
  /file:\/\//i,
  /\b(?:postgres(?:ql)?|mysql|sqlite):\/\//i,
  /\b(?:select|insert|update|delete)\b[\s\S]{0,80}\b(?:from|into|set)\b/i,
  /\bpanic:/i,
  /\bgoroutine\s+\d+/i,
  /\bruntime error:/i,
  /\.go:\d+/i,
  /(?:^|[\s(])\/(?:home|users|var|tmp|etc|srv|app|opt|root)\//i,
  /[A-Za-z]:\\[^\s]+/,
  /\bstacks?\s*trace\b/i,
  /\bpassword\b|\bpasswd\b|\bsecret\b|\btoken\b|授权码|密钥/i,
  // 前端/浏览器底层错误（ES 模块加载、Axios code 等）不应直接给用户
  /\baxioserror\b|\btypeerror\b|\breferenceerror\b/i,
  // 网络/代理内部错误原文
  /\bdial tcp\b|\bconnection refused\b|\bECONNREFUSED\b|\bETIMEDOUT\b/i,
  // HTML 错误页（Nginx/网关/框架默认页）
  /<[a-z][^>]*>/i,
]

function normalize(raw: string): string {
  return raw.replace(/\s+/g, ' ').trim()
}

/** 判断并清洗后端 4xx message；不安全或为空返回 null。 */
export function safeServerMessage(raw: unknown): string | null {
  if (typeof raw !== 'string') return null
  const msg = normalize(raw)
  if (!msg || msg.length > 160) return null
  if (UNSAFE_MESSAGE_PATTERNS.some((re) => re.test(msg))) return null
  return msg
}

function extractRequestId(body: unknown, headers: Record<string, unknown> | undefined): string | undefined {
  let id: unknown
  if (body && typeof body === 'object' && 'request_id' in body) id = (body as Record<string, unknown>).request_id
  if (!id && headers) {
    id = headers['x-request-id'] ?? headers['X-Request-Id'] ?? headers['X-Request-ID']
  }
  if (typeof id !== 'string') return undefined
  const clean = id.trim()
  return /^[A-Za-z0-9._-]{1,80}$/.test(clean) ? clean : undefined
}

function bodyMessage(body: unknown): unknown {
  if (typeof body === 'string') {
    // 代理返回的 HTML/纯文本错误页（含 <html>、堆栈、URL 等）不走业务提示。
    const text = body.trim()
    if (!text || text.startsWith('<')) return undefined
    return text
  }
  if (body && typeof body === 'object') {
    const b = body as Record<string, unknown>
    return b.message ?? b.detail
  }
  return undefined
}

export function describeApiError(err: ApiErrorLike | null | undefined): UserFacingError {
  const response = err?.response
  const status = response?.status
  const body = response?.data
  const requestId = extractRequestId(body, response?.headers)

  if (status && status >= 500) {
    const base = status === 502 || status === 503 || status === 504
      ? '服务暂时不可用，请稍后重试'
      : '服务器处理失败，请稍后重试'
    return {
      message: requestId ? `${base}（请求 ID：${requestId}）` : base,
      status,
      requestId,
    }
  }

  if (status && status >= 400) {
    const msg = safeServerMessage(bodyMessage(body))
    return {
      message: msg ?? STATUS_FALLBACK[status] ?? '请求失败，请稍后重试',
      status,
      requestId,
    }
  }

  const name = err?.name || ''
  const code = err?.code || ''
  const rawMsg = err?.message || ''
  if (name === 'CanceledError' || name === 'AbortError' || code === 'ERR_CANCELED' || /canceled|aborted/i.test(rawMsg)) {
    return { message: '请求已取消', canceled: true }
  }
  if (code === 'ECONNABORTED' || code === 'ETIMEDOUT' || /timeout/i.test(rawMsg)) {
    return { message: '请求超时，请稍后重试' }
  }
  return { message: '网络连接失败，请检查网络后重试' }
}
