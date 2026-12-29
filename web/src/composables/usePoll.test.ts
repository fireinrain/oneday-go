// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createApp, defineComponent, h, nextTick, ref, type App } from 'vue'
import { usePoll, type PollOptions } from './usePoll'

const apps: App[] = []
function mountPoll(fn: () => unknown, opts: PollOptions) {
  let api!: ReturnType<typeof usePoll>
  const app = createApp(
    defineComponent({
      setup() {
        api = usePoll(fn, opts)
        return () => h('div')
      },
    }),
  )
  app.mount(document.createElement('div'))
  apps.push(app)
  return api
}

beforeEach(() => {
  vi.useFakeTimers()
  Object.defineProperty(document, 'hidden', { configurable: true, get: () => false })
})

afterEach(() => {
  for (const app of apps.splice(0)) app.unmount()
  vi.useRealTimers()
  vi.restoreAllMocks()
})

describe('usePoll 门控 when', () => {
  it('条件为 false 时不发请求，仅按 wakeInterval 检查；恢复 true 后立即拉取并按周期轮询', async () => {
    let gate = false
    const fn = vi.fn()
    mountPoll(fn, { interval: 1000, mode: 'timeout', wakeInterval: 500, when: () => gate })
    await nextTick()
    expect(fn).toHaveBeenCalledTimes(0)

    await vi.advanceTimersByTimeAsync(5000)
    expect(fn).toHaveBeenCalledTimes(0)

    gate = true
    await vi.advanceTimersByTimeAsync(500)
    expect(fn).toHaveBeenCalledTimes(1)

    await vi.advanceTimersByTimeAsync(1000)
    expect(fn).toHaveBeenCalledTimes(2)

    gate = false
    await vi.advanceTimersByTimeAsync(1000)
    expect(fn).toHaveBeenCalledTimes(2)
    await vi.advanceTimersByTimeAsync(5000)
    expect(fn).toHaveBeenCalledTimes(2)
  })


  it('响应式 when 变化时立即启停，不等 wakeInterval', async () => {
    const gate = ref(false)
    const fn = vi.fn()
    mountPoll(fn, { interval: 1000, mode: 'timeout', wakeInterval: 30_000, when: () => gate.value })
    await nextTick()
    expect(fn).toHaveBeenCalledTimes(0)

    gate.value = true
    await nextTick()
    await vi.advanceTimersByTimeAsync(0)
    expect(fn).toHaveBeenCalledTimes(1)

    gate.value = false
    await nextTick()
    await vi.advanceTimersByTimeAsync(5000)
    expect(fn).toHaveBeenCalledTimes(1)
  })

  it('初始条件为 true 且 immediate:false 时只排期，不立刻拉取', async () => {
    const fn = vi.fn()
    mountPoll(fn, { interval: 1000, mode: 'timeout', immediate: false, when: () => true })
    await nextTick()
    expect(fn).toHaveBeenCalledTimes(0)
    await vi.advanceTimersByTimeAsync(1000)
    expect(fn).toHaveBeenCalledTimes(1)
  })

  it('页面隐藏时停止轮询，恢复可见立即补一次', async () => {
    let hidden = false
    Object.defineProperty(document, 'hidden', { configurable: true, get: () => hidden })
    const fn = vi.fn()
    mountPoll(fn, { interval: 1000, mode: 'timeout' })
    await nextTick()
    await vi.advanceTimersByTimeAsync(0)
    expect(fn).toHaveBeenCalledTimes(1)

    hidden = true
    document.dispatchEvent(new Event('visibilitychange'))
    await vi.advanceTimersByTimeAsync(5000)
    expect(fn).toHaveBeenCalledTimes(1)

    hidden = false
    document.dispatchEvent(new Event('visibilitychange'))
    await vi.advanceTimersByTimeAsync(0)
    expect(fn).toHaveBeenCalledTimes(2)
  })

  it('卸载后不再触发轮询', async () => {
    const fn = vi.fn()
    const app = createApp(
      defineComponent({
        setup() {
          usePoll(fn, { interval: 1000, mode: 'timeout' })
          return () => h('div')
        },
      }),
    )
    app.mount(document.createElement('div'))
    await nextTick()
    await vi.advanceTimersByTimeAsync(0)
    expect(fn).toHaveBeenCalledTimes(1)
    app.unmount()
    await vi.advanceTimersByTimeAsync(5000)
    expect(fn).toHaveBeenCalledTimes(1)
  })
})
