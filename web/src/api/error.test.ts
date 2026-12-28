import { describe, expect, it } from 'vitest'
import { describeApiError, safeServerMessage } from './error'

describe('safeServerMessage', () => {
  it('保留短业务提示', () => {
    expect(safeServerMessage('用户名或密码错误')).toBe('用户名或密码错误')
  })

  it.each([
    'sql: select * from users where id = 1',
    'dial tcp 10.0.0.1:5432: connect: connection refused',
    'postgres://user:pass@db:5432/app',
    'panic: runtime error: invalid memory address',
    'goroutine 12 [running]: main.handler(...) /home/app/main.go:42',
    'open /var/lib/app/data.db: permission denied',
    'C:\\Users\\admin\\secret.txt',
    'password mismatch for token abc',
    'AxiosError: Request failed with status code 500',
    '<html><body>502 Bad Gateway</body></html>',
    '授权码验证失败',
  ])('丢弃带内部痕迹的 message: %s', (raw) => {
    expect(safeServerMessage(raw)).toBeNull()
  })

  it('拒绝超长文本和非字符串', () => {
    expect(safeServerMessage('x'.repeat(161))).toBeNull()
    expect(safeServerMessage({ message: 'ok' })).toBeNull()
    expect(safeServerMessage('   ')).toBeNull()
  })
})

describe('describeApiError', () => {
  it('5xx 不展示后端 message，只给稳定文案并保留合法 request_id', () => {
    const err = describeApiError({
      response: { status: 500, data: { message: 'pq: relation "users" does not exist', request_id: 'req-123' } },
    })
    expect(err.message).toBe('服务器处理失败，请稍后重试（请求 ID：req-123）')
    expect(err.status).toBe(500)
    expect(err.requestId).toBe('req-123')
  })

  it('5xx 拒绝不合法的 request_id，避免注入内容进入提示', () => {
    const err = describeApiError({
      response: { status: 503, data: { message: 'upstream down', request_id: '<script>alert(1)</script>' } },
    })
    expect(err.message).toBe('服务暂时不可用，请稍后重试')
    expect(err.requestId).toBeUndefined()
  })

  it('4xx 保留安全业务 message', () => {
    const err = describeApiError({ response: { status: 400, data: { message: '问句不能为空' } } })
    expect(err.message).toBe('问句不能为空')
  })

  it('4xx 遇到内部痕迹时按状态码兜底', () => {
    const err = describeApiError({
      response: { status: 400, data: { message: 'sql: select * from users where id = 1' } },
    })
    expect(err.message).toBe('请求参数有误，请检查后重试')
  })

  it('4xx 未知状态码使用通用兜底', () => {
    const err = describeApiError({ response: { status: 418, data: { message: 'open /var/lib/app.db failed' } } })
    expect(err.message).toBe('请求失败，请稍后重试')
  })

  it('取消、超时、无响应分别给出固定提示', () => {
    expect(describeApiError({ name: 'CanceledError', message: 'canceled' })).toEqual({ message: '请求已取消', canceled: true })
    expect(describeApiError({ code: 'ETIMEDOUT', message: 'timeout of 15000ms exceeded' }).message).toBe('请求超时，请稍后重试')
    expect(describeApiError({ message: 'Network Error' }).message).toBe('网络连接失败，请检查网络后重试')
  })

  it('空错误不抛异常', () => {
    expect(describeApiError(null).message).toBe('网络连接失败，请检查网络后重试')
  })
})