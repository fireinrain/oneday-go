/**
 * 前端统一的北交所/北证/新三板排除规则。
 *
 * 系统硬性规定不处理任何北交所股票及内容：所有面向用户的股票输入、问句输入都在提交前直接提示，
 * 后端仍保留同等拦截作为最终防线。
 */
export const BEIJING_EXCLUDED_MSG = '系统已按规则排除北交所/北证/新三板股票及内容，请使用沪深股票或移除相关条件。'

const BEIJING_TEXT_RE = /(北交所|北证|新三板|北京证券交易所|BSE|Beijing\s+Stock\s+Exchange)/i

/** 判断文本是否涉及北交所/北证/新三板内容。 */
export function isBeijingText(text: string): boolean {
  return BEIJING_TEXT_RE.test(text || '')
}

/** 规范化股票代码：去除空白、SH/SZ/BJ/BSE 前后缀，仅保留 6 位数字。 */
export function normalizeStockCode(raw: string): string {
  let s = (raw || '').trim().toUpperCase()
  s = s.replace(/\.(SH|SZ|BJ|BSE)$/i, '')
  s = s.replace(/^(SH|SZ|BJ|BSE)/i, '')
  return /^\d{6}$/.test(s) ? s : ''
}

/** 是否为北交所/北证/新三板代码（4/8/92 开头，或显式 BJ/BSE 标识）。 */
export function isExcludedBeijingCode(raw: string): boolean {
  const s = (raw || '').trim().toUpperCase()
  if (!s) return false
  if (/\.(BJ|BSE)$/i.test(s) || /^(BJ|BSE)/i.test(s)) return true
  const code = normalizeStockCode(s)
  return /^(4|8|92)\d*/.test(code) && code.length === 6
}
