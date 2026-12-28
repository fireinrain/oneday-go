// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest'
import { createApp, defineComponent, h, nextTick, ref, type App, type Ref } from 'vue'
import { getFocusable, useDialog } from './useDialog'

const apps: App[] = []

function mountDialog(
  open: Ref<boolean>,
  onClose: () => void,
  opts: { initialFocus?: string } = {},
): App {
  const Comp = defineComponent({
    setup() {
      const { dialogRef } = useDialog(open, { onClose, ...opts })
      return () => {
        if (!open.value) return null
        return h('div', { ref: dialogRef, class: 'dlg', role: 'dialog', tabindex: -1 }, [
          h('button', { id: 'first' }, 'first'),
          h('button', { id: 'disabled', disabled: true }, 'disabled'),
          h('button', { id: 'hidden', style: 'display:none' }, 'hidden'),
          h('input', { id: 'input', 'data-esc-local': '' }),
          h('button', { id: 'last' }, 'last'),
        ])
      }
    },
  })
  const app = createApp(Comp)
  app.mount(document.body.appendChild(document.createElement('div')))
  apps.push(app)
  return app
}

async function flush(): Promise<void> {
  await nextTick()
  await nextTick()
}

function esc(target: EventTarget = document): KeyboardEvent {
  const e = new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true })
  target.dispatchEvent(e)
  return e
}

function tab(target: EventTarget, shiftKey = false): KeyboardEvent {
  const e = new KeyboardEvent('keydown', { key: 'Tab', shiftKey, bubbles: true, cancelable: true })
  target.dispatchEvent(e)
  return e
}

afterEach(() => {
  while (apps.length) apps.pop()?.unmount()
  document.body.innerHTML = ''
})

describe('useDialog', () => {
  it('打开后把焦点移到弹窗首个可聚焦元素，关闭后归还给触发元素', async () => {
    const trigger = document.body.appendChild(document.createElement('button'))
    trigger.id = 'trigger'
    trigger.focus()
    const open = ref(false)
    const close = vi.fn(() => { open.value = false })
    mountDialog(open, close)
    open.value = true
    await flush()
    expect(document.activeElement?.id).toBe('first')

    open.value = false
    await flush()
    expect(document.activeElement?.id).toBe('trigger')
  })

  it('Esc 只关闭最上层弹窗', async () => {
    const outerOpen = ref(true)
    const innerOpen = ref(false)
    const closeOuter = vi.fn(() => { outerOpen.value = false })
    const closeInner = vi.fn(() => { innerOpen.value = false })
    mountDialog(outerOpen, closeOuter)
    mountDialog(innerOpen, closeInner)
    await flush()
    innerOpen.value = true
    await flush()

    esc()
    expect(closeInner).toHaveBeenCalledTimes(1)
    expect(closeOuter).not.toHaveBeenCalled()
    await flush()

    esc()
    expect(closeOuter).toHaveBeenCalledTimes(1)
  })

  it('Tab / Shift+Tab 在弹窗内循环，不跑到背景页面', async () => {
    const open = ref(true)
    mountDialog(open, () => { open.value = false })
    await flush()
    const first = document.getElementById('first')!
    const last = document.getElementById('last')!

    last.focus()
    const e1 = tab(last)
    expect(e1.defaultPrevented).toBe(true)
    expect(document.activeElement).toBe(first)

    first.focus()
    const e2 = tab(first, true)
    expect(e2.defaultPrevented).toBe(true)
    expect(document.activeElement).toBe(last)
  })

  it('局部声明 data-esc-local 的控件自行处理 Esc，不关闭弹窗', async () => {
    const open = ref(true)
    const close = vi.fn()
    mountDialog(open, close)
    await flush()
    const input = document.getElementById('input')!
    input.focus()
    esc(input)
    expect(close).not.toHaveBeenCalled()
  })

  it('卸载时解绑监听，不再响应 Esc', async () => {
    const open = ref(true)
    const close = vi.fn()
    const app = mountDialog(open, close)
    await flush()
    app.unmount()
    apps.pop()
    esc()
    expect(close).not.toHaveBeenCalled()
  })

  it('getFocusable 过滤 disabled 与 display:none', () => {
    const root = document.createElement('div')
    root.innerHTML = '<button id="a">a</button><button disabled>b</button><button style="display:none">c</button><input /><a href="#">d</a>'
    document.body.appendChild(root)
    const ids = getFocusable(root).map((el) => el.id || el.tagName)
    expect(ids).toEqual(['a', 'INPUT', 'A'])
  })
})