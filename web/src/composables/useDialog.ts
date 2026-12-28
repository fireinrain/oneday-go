// 统一的自定义弹窗/抽屉键盘与焦点管理：
// - Esc 关闭（仅最上层弹窗响应，避免嵌套时一次关闭多个）
// - Tab / Shift+Tab 在弹窗内循环，焦点不跑到背景页面
// - 打开时记住触发元素并把焦点移入弹窗，关闭或卸载时归还焦点
// - 卸载时自动解绑监听，页面不需要再手写 window.addEventListener 清理
//
// 用法：
//   const { dialogRef } = useDialog(dialogOpen, () => { dialogOpen.value = false })
//   <div ref="dialogRef" role="dialog" aria-modal="true" aria-labelledby="..." tabindex="-1">
import { nextTick, onBeforeUnmount, ref, toValue, watch, type MaybeRefOrGetter, type Ref } from 'vue'

export interface UseDialogOptions {
  /** 关闭回调：Esc 或焦点管理触发的关闭都走这里。 */
  onClose: () => void
  /** 初始聚焦选择器（可选）；默认聚焦弹窗内第一个可聚焦元素。 */
  initialFocus?: string
}

const FOCUSABLE_SELECTOR = [
  'a[href]',
  'area[href]',
  'button:not([disabled])',
  'input:not([disabled]):not([type="hidden"])',
  'select:not([disabled])',
  'textarea:not([disabled])',
  'iframe',
  '[contenteditable="true"]',
  '[tabindex]:not([tabindex="-1"])',
].join(',')

// 全局弹窗栈：后打开的在上层，只有栈顶响应 Esc/Tab。
const dialogStack: Array<{ id: symbol; root: Ref<HTMLElement | null> }> = []

export function getFocusable(root: HTMLElement): HTMLElement[] {
  const nodes = Array.from(root.querySelectorAll<HTMLElement>(FOCUSABLE_SELECTOR))
  return nodes.filter((el) => {
    if (el.hidden || el.getAttribute('aria-hidden') === 'true') return false
    if (el.closest('[hidden], [aria-hidden="true"]')) return false
    const style = window.getComputedStyle(el)
    return style.display !== 'none' && style.visibility !== 'hidden'
  })
}

function focusElement(el: HTMLElement | null): void {
  if (!el || !el.isConnected) return
  el.focus({ preventScroll: true })
}

export function useDialog(open: MaybeRefOrGetter<boolean>, options: UseDialogOptions) {
  const dialogRef = ref<HTMLElement | null>(null)
  const id = Symbol('dialog')
  let active = false
  let previousFocus: HTMLElement | null = null
  let keydownBound = false

  function isTop(): boolean {
    return dialogStack[dialogStack.length - 1]?.id === id
  }

  function onKeydown(e: KeyboardEvent): void {
    if (!active || !isTop()) return
    const root = dialogRef.value
    if (!root) return
    if (e.key === 'Escape') {
      if (e.defaultPrevented) return
      const target = e.target as HTMLElement | null
      // 输入框等局部组件显式声明自己处理 Esc（如抽屉内改名取消），不要顺带关掉弹窗。
      if (target?.closest?.('[data-esc-local]')) return
      e.preventDefault()
      e.stopPropagation()
      options.onClose()
      return
    }
    if (e.key !== 'Tab') return
    const focusables = getFocusable(root)
    if (!focusables.length) {
      e.preventDefault()
      focusElement(root)
      return
    }
    const first = focusables[0]
    const last = focusables[focusables.length - 1]
    const current = document.activeElement as HTMLElement | null
    if (!current || !root.contains(current)) {
      e.preventDefault()
      focusElement(e.shiftKey ? last : first)
      return
    }
    if (e.shiftKey && current === first) {
      e.preventDefault()
      focusElement(last)
    } else if (!e.shiftKey && current === last) {
      e.preventDefault()
      focusElement(first)
    }
  }

  function bindKeydown(): void {
    if (keydownBound) return
    document.addEventListener('keydown', onKeydown, true)
    keydownBound = true
  }

  function unbindKeydown(): void {
    if (!keydownBound) return
    document.removeEventListener('keydown', onKeydown, true)
    keydownBound = false
  }

  function activate(): void {
    if (active) return
    active = true
    const focused = document.activeElement as HTMLElement | null
    previousFocus = focused && focused !== document.body ? focused : null
    dialogStack.push({ id, root: dialogRef })
    bindKeydown()
    void nextTick(() => {
      if (!active) return
      const root = dialogRef.value
      if (!root) return
      if (!dialogStack.some((entry) => entry.id === id)) dialogStack.push({ id, root: dialogRef })
      const preferred = options.initialFocus
        ? root.querySelector<HTMLElement>(options.initialFocus)
        : null
      focusElement(preferred ?? getFocusable(root)[0] ?? root)
    })
  }

  function deactivate(): void {
    if (!active) return
    active = false
    const idx = dialogStack.findIndex((entry) => entry.id === id)
    if (idx >= 0) dialogStack.splice(idx, 1)
    unbindKeydown()
    const restore = previousFocus
    previousFocus = null
    // 回到触发按钮；若弹窗是通过路由进入/触发元素已被移除，则回到上一个弹窗的焦点
    void nextTick(() => {
      const top = dialogStack[dialogStack.length - 1]
      if (top?.root.value) {
        focusElement(getFocusable(top.root.value)[0] ?? top.root.value)
        return
      }
      focusElement(restore)
    })
  }

  watch(
    () => toValue(open),
    (isOpen) => {
      if (isOpen) activate()
      else deactivate()
    },
    { immediate: true, flush: 'post' },
  )
  onBeforeUnmount(deactivate)

  return { dialogRef }
}
