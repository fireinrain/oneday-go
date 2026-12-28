import DOMPurify from 'dompurify'
import { Marked } from 'marked'

/**
 * 报告 Markdown 渲染：不信任内容来源（本地 stock-report/ 与 GitHub API 仓库内容
 * 都可能被外部写入），因此采用两层防护：
 *   1. marked renderer 禁用原始 HTML（原始 HTML 按文本转义显示）；
 *   2. DOMPurify 对生成结果做标签 / 属性 / URL 协议白名单消毒。
 * 外链统一加 `target="_blank"` 与 `rel="noopener noreferrer"`，防止 window.opener 劫持。
 */
function escapeHTML(text: string): string {
  return text
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
}

const reportMarked = new Marked({
  gfm: true,
  breaks: false,
  renderer: {
    html({ text }) {
      return escapeHTML(text)
    },
  },
})

let sanitizeHookInstalled = false

function ensureSanitizeHook(): void {
  if (sanitizeHookInstalled) return
  sanitizeHookInstalled = true
  DOMPurify.addHook('afterSanitizeAttributes', (node) => {
    if (!node || node.nodeType !== 1) return
    const el = node as Element
    if (el.tagName !== 'A') return
    const href = (el.getAttribute('href') || '').trim()
    if (!href || href.startsWith('#')) {
      // 页内锚点保持当前页跳转，不强制新窗口。
      el.removeAttribute('target')
      el.removeAttribute('rel')
      return
    }
    el.setAttribute('target', '_blank')
    el.setAttribute('rel', 'noopener noreferrer')
  })
}

const PURIFY_CONFIG = {
  USE_PROFILES: { html: true },
  // 报告只需要文章类标签；表单、样式、嵌入资源、SVG/MathML 一律禁止，避免钓鱼界面与命名空间绕过。
  FORBID_TAGS: [
    'style',
    'form',
    'input',
    'button',
    'textarea',
    'select',
    'option',
    'iframe',
    'object',
    'embed',
    'link',
    'meta',
    'base',
    'svg',
    'math',
  ],
  FORBID_ATTR: ['style', 'srcset'],
  ALLOW_DATA_ATTR: false,
}

/** 将 Markdown 渲染为可直接用于 v-html 的安全 HTML。 */
export function renderReportMarkdown(markdown: string): string {
  if (!markdown) return ''
  ensureSanitizeHook()
  const rawHTML = reportMarked.parse(markdown, { async: false }) as string
  return DOMPurify.sanitize(rawHTML, PURIFY_CONFIG)
}
