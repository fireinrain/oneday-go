/**
 * 问财问句格式的轻量前端校验。
 *
 * 上游解析器对「市值大于100亿小于300」这类区间比较中省略第二个单位的写法会解析失败并返回空结果，
 * 官网入口会自动兼容。这里在前端直接识别并提示用户补全单位，而不是静默改写用户的问句。
 */

export interface WencaiRangeIssue {
  /** 命中的原始区间片段 */
  original: string
  /** 补全单位后的建议写法 */
  suggestion: string
  /** 应补全的单位 */
  missingUnit: string
}

const CMP = String.raw`(?:大于等于|小于等于|不小于|不大于|不低于|不高于|不超过|不少于|不多于|大于|小于|超过|低于|高于|不足|多于|少于|>=|<=|>|<|≥|≤)`
const UNIT = String.raw`(?:亿元?|万元?|千元?|元|%|％|倍)`

// 双比较区间，例如「大于100亿小于300」；第二段可选单位在第 4 分组。
const CMP_RANGE_SOURCE = String.raw`((?:${CMP})\s*\d+(?:\.\d+)?\s*${UNIT})(\s*[，,、；;]?\s*(?:且|并且|而且)?\s*(?:${CMP})\s*)(\d+(?:\.\d+)?)(${UNIT})?`
// 到/至区间，例如「在100亿到300之间」；单位在第 2 分组，第二段可选单位在第 5 分组。
const BETWEEN_RANGE_SOURCE = String.raw`((?:在)?\s*\d+(?:\.\d+)?\s*)(${UNIT})(\s*(?:到|至)\s*)(\d+(?:\.\d+)?)(${UNIT})?`

const UNIT_SUFFIX_RE = new RegExp(`${UNIT}$`)

/** 找出问句中区间比较省略第二个单位的位置；没有问题时返回空数组。 */
export function findWencaiRangeIssues(text: string): WencaiRangeIssue[] {
  const out: WencaiRangeIssue[] = []
  if (!text) return out

  for (const m of text.matchAll(new RegExp(CMP_RANGE_SOURCE, 'g'))) {
    const [original, first = '', connector = '', num = '', unit = ''] = m
    if (unit) continue
    const u = first.match(UNIT_SUFFIX_RE)?.[0]
    if (!u) continue
    out.push({
      original,
      suggestion: first + connector + num + u,
      missingUnit: u,
    })
  }

  for (const m of text.matchAll(new RegExp(BETWEEN_RANGE_SOURCE, 'g'))) {
    const [original, prefix = '', firstUnit = '', connector = '', num = '', unit = ''] = m
    if (unit) continue
    out.push({
      original,
      suggestion: prefix + firstUnit + connector + num + firstUnit,
      missingUnit: firstUnit,
    })
  }

  return out
}

/** 生成给用户看的提示文案。 */
export function wencaiRangeIssueMessage(issue: WencaiRangeIssue): string {
  return `区间「${issue.original}」中的第二个数值缺少单位「${issue.missingUnit}」，建议改为「${issue.suggestion}」`
}

/** 按建议一次性补全问句中所有缺失的单位；无问题时原样返回。 */
export function fixWencaiRangeIssues(text: string): string {
  let out = text
  for (let i = 0; i < 20; i++) {
    const issue = findWencaiRangeIssues(out)[0]
    if (!issue) break
    const idx = out.indexOf(issue.original)
    if (idx < 0) break
    out = out.slice(0, idx) + issue.suggestion + out.slice(idx + issue.original.length)
  }
  return out
}