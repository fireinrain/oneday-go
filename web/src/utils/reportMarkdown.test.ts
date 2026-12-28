// @vitest-environment jsdom
import { describe, expect, it } from 'vitest'
import { renderReportMarkdown } from './reportMarkdown'

function renderDom(markdown: string): HTMLElement {
  const host = document.createElement('div')
  host.innerHTML = renderReportMarkdown(markdown)
  return host
}

describe('renderReportMarkdown', () => {
  it('保留常规 Markdown 结构（标题/表格/代码）', () => {
    const host = renderDom('# 标题\n\n| a | b |\n| - | - |\n| 1 | 2 |\n\n```ts\nconst x = 1\n```')
    expect(host.querySelector('h1')?.textContent).toBe('标题')
    expect(host.querySelectorAll('table td')).toHaveLength(2)
    expect(host.querySelector('pre code')?.textContent).toContain('const x = 1')
  })

  it('剥离脚本、事件处理器、危险协议与嵌入标签', () => {
    const html = renderReportMarkdown([
      '<script>window.__xss = 1</script>',
      '<img src="x" onerror="window.__xss = 2">',
      '<div onclick="window.__xss = 3">click</div>',
      '[bad](javascript:alert(1))',
      '[data](data:text/html,<script>alert(1)</script>)',
      '<iframe src="https://evil.example"></iframe>',
      '<style>body{display:none}</style>',
    ].join('\n\n'))
    const host = document.createElement('div')
    host.innerHTML = html

    expect(host.querySelector('script')).toBeNull()
    expect(host.querySelector('iframe')).toBeNull()
    expect(host.querySelector('style')).toBeNull()
    expect(host.querySelector('[onerror]')).toBeNull()
    expect(host.querySelector('[onclick]')).toBeNull()
    expect(html).not.toMatch(/javascript:/i)
    expect(html).not.toMatch(/data:text\/html/i)
    // 原始 HTML 被 marked renderer 转义为文本，而不是进入 DOM 结构。
    expect(html).toContain('&lt;script&gt;')
  })

  it('所有外链都带 target=_blank 与 noopener noreferrer', () => {
    const host = renderDom(
      '[外部](https://example.com/a?x=1&y=2) [邮件](mailto:test@example.com) [相对](./other.md) [页内](#section)',
    )
    const links = Array.from(host.querySelectorAll('a'))
    expect(links).toHaveLength(4)

    const external = links[0]
    expect(external.getAttribute('href')).toBe('https://example.com/a?x=1&y=2')
    expect(external.getAttribute('target')).toBe('_blank')
    expect(external.getAttribute('rel')).toBe('noopener noreferrer')

    expect(links[1].getAttribute('target')).toBe('_blank')
    expect(links[1].getAttribute('rel')).toBe('noopener noreferrer')
    expect(links[2].getAttribute('target')).toBe('_blank')
    expect(links[2].getAttribute('rel')).toBe('noopener noreferrer')

    // 页内锚点不强制新窗口。
    expect(links[3].getAttribute('href')).toBe('#section')
    expect(links[3].getAttribute('target')).toBeNull()
    expect(links[3].getAttribute('rel')).toBeNull()
  })

  it('原始 <a> 被转义，不能注入 rel/target 或事件处理器', () => {
    const host = renderDom('<a href="https://example.com" rel="opener" target="_self" onclick="alert(1)">x</a>')
    expect(host.querySelector('a')).toBeNull()
    expect(host.querySelector('[onclick]')).toBeNull()
    expect(host.textContent).toContain('rel="opener"')
  })

  it('DOM 中不存在 style 属性与 svg/math 命名空间节点', () => {
    const html = renderReportMarkdown('<p style="position:fixed">x</p>\n\n<svg><script>alert(1)</script></svg>\n\n<math><mtext>x</mtext></math>')
    const host = document.createElement('div')
    host.innerHTML = html
    expect(host.querySelector('[style]')).toBeNull()
    expect(host.querySelector('svg')).toBeNull()
    expect(host.querySelector('math')).toBeNull()
    expect(host.querySelector('script')).toBeNull()
    expect(html).not.toMatch(/<svg|<math|<script/i)
  })
})
