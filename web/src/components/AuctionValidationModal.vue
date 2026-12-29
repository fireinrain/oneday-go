<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { api, type AuctionValidationGroup, type AuctionValidationResult } from '../api'
import { can } from '../auth'
import { useDialog } from '../composables/useDialog'

/**
 * 历史验证弹窗：AQS v2 得分与严格 T+1 成本后收益的横截面关系。
 * 只做方向性检查：历史竞价快照天数有限，小样本必须明确警告，不能当收益承诺。
 */
const emit = defineEmits<{ close: [] }>()
const { dialogRef } = useDialog(true, { onClose: () => emit('close') })

const data = ref<AuctionValidationResult | null>(null)
const loading = ref(false)
const err = ref('')
const canRefresh = computed(() => can('data:write'))
const refreshing = ref(false)
const jobStatus = ref('')
let pollTimer: ReturnType<typeof setTimeout> | null = null
let disposed = false

// GET 只读取后端持久化结果（每日收盘后定时预计算），不会在请求线程里跑回测。
async function load() {
  if (loading.value) return
  loading.value = true
  err.value = ''
  try {
    data.value = await api.auctionValidation(120)
  } catch (e: any) {
    err.value = e?.message || '加载历史验证失败'
  } finally {
    loading.value = false
  }
}

function stopPolling() {
  if (pollTimer != null) {
    clearTimeout(pollTimer)
    pollTimer = null
  }
}

function pollTask(tid: string) {
  pollTimer = setTimeout(async () => {
    pollTimer = null
    if (disposed) return
    try {
      const task = await api.auctionValidationTask(tid)
      if (task.status === 'done') {
        refreshing.value = false
        jobStatus.value = ''
        await load()
        return
      }
      if (task.status === 'error') {
        refreshing.value = false
        jobStatus.value = ''
        err.value = task.error || '后台重算历史验证失败'
        return
      }
      jobStatus.value = task.status === 'queued' ? '后台排队中…' : '后台计算中，完成后自动刷新…'
      pollTask(tid)
    } catch (e: any) {
      refreshing.value = false
      jobStatus.value = ''
      err.value = e?.message || '查询历史验证任务失败'
    }
  }, 2000)
}

// 手动重算走异步任务，避免 HTTP 请求长时间挂起甚至被网关超时。
async function refresh() {
  if (refreshing.value || loading.value || !canRefresh.value) return
  refreshing.value = true
  jobStatus.value = '后台计算中，完成后自动刷新…'
  try {
    const r = await api.auctionValidationRefresh(120)
    pollTask(r.task_id)
  } catch (e: any) {
    refreshing.value = false
    jobStatus.value = ''
    err.value = e?.message || '提交历史验证重算任务失败'
  }
}

onMounted(() => load())
onBeforeUnmount(() => {
  disposed = true
  stopPolling()
})

const fmtDate = (d: string | null) =>
  d && d.length === 8 ? `${d.slice(0, 4)}-${d.slice(4, 6)}-${d.slice(6)}` : '—'
const fmtPct = (v: number | null | undefined, digits = 2) =>
  v == null || Number.isNaN(v) ? '—' : `${v >= 0 ? '+' : ''}${v.toFixed(digits)}%`
const fmtNum = (v: number | null | undefined, digits = 2) =>
  v == null || Number.isNaN(v) ? '—' : v.toFixed(digits)
const fmtRate = (v: number | null | undefined) =>
  v == null || Number.isNaN(v) ? '—' : `${v.toFixed(1)}%`
const fmtAmount = (v: number | null | undefined) =>
  v == null || Number.isNaN(v) ? '—' : `${(v / 1e8).toFixed(2)} 亿`

const deciles = computed(() => {
  const gs = data.value?.groups ?? {}
  return Array.from({ length: 10 }, (_, i) => {
    const key = String(10 - i)
    return { label: key, ...(gs[key] ?? emptyGroup()) }
  })
})

function emptyGroup(): AuctionValidationGroup {
  return { n: 0, avg_ret: null, median_ret: null, win_rate: null, avg_mfe: null, avg_mae: null }
}

const excludedText = computed(() => {
  const e = data.value?.excluded ?? {}
  const labels: Record<string, string> = {
    snapshot_rows: '快照行', used: '入样', no_score: '无得分',
    not_rankable: '覆盖不足', not_tradable: '不可交易',
    no_next_trading_day: '无次日交易日', missing_kline_t: '缺T日K',
    missing_kline_t1: '缺T+1K', limit_up_locked_t: 'T日一字涨停买不进',
    limit_down_locked_t1: 'T+1一字跌停卖不出', bad_price: '价格异常',
  }
  return Object.entries(labels)
    .filter(([k]) => typeof e[k] === 'number' && e[k] > 0)
    .map(([k, name]) => `${name} ${e[k]}`)
    .join(' · ')
})
</script>

<template>
  <div class="kline-modal" @click.self="emit('close')">
    <div ref="dialogRef" class="av-box" role="dialog" aria-modal="true" aria-label="AQS 历史验证" tabindex="-1">
      <div class="flex between center mb12">
        <h3 style="margin: 0">
          AQS 历史验证
          <span class="muted">T 收盘 → T+1 收盘 · 严格 T+1 · 扣交易成本</span>
        </h3>
        <div class="av-actions">
          <button
            v-if="canRefresh"
            class="ghost"
            :disabled="loading || refreshing"
            title="提交后台任务，用当前库数据重新计算历史验证"
            @click="refresh"
          >
            {{ refreshing ? '后台计算中…' : '重新计算' }}
          </button>
          <button class="ghost" @click="emit('close')">关闭</button>
        </div>
      </div>

      <div class="av-intro">
        <div class="av-intro-title">功能说明</div>
        <ul>
          <li><b>用途：</b>用历史集合竞价快照检验 AQS v2 分数是否有效——高分股票在 T+1 收盘卖出时，表现是否整体优于低分股票。</li>
          <li><b>样本范围：</b>只处理最近 30 个自然日内有过涨停记录的股票（以最新快照日向前回看），其余股票不参与验证。</li>
          <li><b>结果怎么看：</b>IC 均值越高，说明分数与次日收益的正相关性越强，IC 为正的交易日占比越高越稳定；十分位 10 最强、1 最弱；AQS 候选为可排名、可交易且未一致过热的样本。</li>
          <li><b>交易口径：</b>T 收盘买入、T+1 收盘卖出，并扣除往返交易成本；小样本仅作方向性参考，不构成收益承诺。</li>
        </ul>
      </div>

      <p v-if="jobStatus" class="av-warn">{{ jobStatus }}</p>
      <div v-if="loading" class="empty"><span class="spin" />加载历史验证…</div>
      <div v-else-if="err" class="empty">{{ err }}</div>
      <template v-else-if="data">
        <p v-if="data.small_sample" class="av-warn">
          ⚠ 样本偏少（{{ data.days }} 个交易日 / {{ data.samples }} 条样本），仅作方向性检查；
          分数是「机会质量分」，不是上涨概率，也不构成收益承诺。
        </p>
        <p class="muted av-method">
          口径：{{ data.method.entry }} 入场 → {{ data.method.exit }} 出场，往返成本
          {{ data.method.cost_roundtrip_pct }}%。
          {{ data.method.assumptions.join('；') }}。
        </p>
        <p class="muted av-method">
          区间：{{ fmtDate(data.from) }} ~ {{ fmtDate(data.to) }}（{{ data.days }} 天 /
          {{ data.samples }} 条，快照 {{ data.snapshots_total }} 行）；
          {{ excludedText || '无剔除记录' }}。
        </p>
        <p v-if="data.generated_at" class="muted av-method">
          结果生成时间：{{ data.generated_at }}（由收盘后后台任务预计算）
        </p>

        <div class="av-kpis">
          <div class="av-kpi">
            <span class="muted">每日 IC 均值（Spearman）</span>
            <b>{{ fmtNum(data.ic_mean, 3) }}</b>
          </div>
          <div class="av-kpi">
            <span class="muted">IC 为正的交易日</span>
            <b>{{ fmtRate(data.ic_positive_rate) }}</b>
          </div>
          <div class="av-kpi">
            <span class="muted">全体样本</span>
            <b>{{ fmtPct(data.all.avg_ret) }} / 胜率 {{ fmtRate(data.all.win_rate) }}</b>
            <small>n={{ data.all.n }} · MFE {{ fmtPct(data.all.avg_mfe) }} · MAE {{ fmtPct(data.all.avg_mae) }}</small>
          </div>
          <div class="av-kpi">
            <span class="muted">AQS 候选（可排名 + 可交易 + 未一致过热）</span>
            <b>{{ fmtPct(data.candidates.avg_ret) }} / 胜率 {{ fmtRate(data.candidates.win_rate) }}</b>
            <small>n={{ data.candidates.n }} · MFE {{ fmtPct(data.candidates.avg_mfe) }} · MAE {{ fmtPct(data.candidates.avg_mae) }}</small>
          </div>
        </div>

        <h4 class="av-h4">按同日 AQS 十分位（10 最强）</h4>
        <div class="av-table-wrap">
          <table class="av-table">
            <thead>
              <tr>
                <th>十分位</th><th>样本 n</th><th>平均净收益</th><th>中位净收益</th>
                <th>胜率</th><th>平均 MFE</th><th>平均 MAE</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="g in deciles" :key="g.label" :class="{ 'av-top': g.label === '10' }">
                <td>{{ g.label === '10' ? '10 最强' : g.label === '1' ? '1 最弱' : g.label }}</td>
                <td>{{ g.n || '—' }}</td>
                <td>{{ fmtPct(g.avg_ret) }}</td>
                <td>{{ fmtPct(g.median_ret) }}</td>
                <td>{{ fmtRate(g.win_rate) }}</td>
                <td>{{ fmtPct(g.avg_mfe) }}</td>
                <td>{{ fmtPct(g.avg_mae) }}</td>
              </tr>
            </tbody>
          </table>
        </div>

        <h4 class="av-h4">逐日横截面 IC</h4>
        <div class="av-table-wrap av-ic-wrap">
          <table class="av-table">
            <thead><tr><th>日期</th><th>样本 n</th><th>IC（分数越高收益越高为正）</th></tr></thead>
            <tbody>
              <tr v-for="r in data.daily_ic" :key="r.date">
                <td>{{ fmtDate(r.date) }}</td>
                <td>{{ r.n }}</td>
                <td :class="{ up: r.ic > 0, down: r.ic < 0 }">{{ fmtNum(r.ic, 3) }}</td>
              </tr>
              <tr v-if="!data.daily_ic.length"><td colspan="3" class="muted">样本不足，无法计算逐日 IC</td></tr>
            </tbody>
          </table>
        </div>

        <ul class="av-notes">
          <li v-for="n in data.notes" :key="n">{{ n }}</li>
        </ul>
      </template>
    </div>
  </div>
</template>

<style scoped>
.av-box {
  width: min(1080px, 94vw);
  max-height: 92vh;
  overflow-y: auto;
  overscroll-behavior: contain;
  background: var(--panel);
  border: 1px solid var(--border);
  border-radius: 14px;
  padding: 18px 20px;
}
.mb12 { margin-bottom: 12px; }
.av-intro {
  margin-bottom: 10px; padding: 10px 12px; border: 1px solid var(--border);
  border-radius: 8px; background: color-mix(in srgb, var(--panel) 80%, var(--border));
  font-size: 12px; line-height: 1.6; color: var(--text-dim);
}
.av-intro-title { margin-bottom: 4px; font-weight: 600; color: var(--text, inherit); }
.av-intro ul { margin: 0; padding-left: 18px; display: grid; gap: 2px; }
.av-intro b { color: var(--text, inherit); }
.av-actions { display: flex; align-items: center; gap: 8px; flex-shrink: 0; }
.av-warn {
  margin: 0 0 8px; padding: 8px 10px; font-size: 12px; line-height: 1.5;
  border: 1px solid #d29922; border-radius: 8px; color: #d29922;
}
.av-method { font-size: 12px; line-height: 1.6; margin: 0 0 6px; }
.av-kpis {
  display: grid; grid-template-columns: repeat(auto-fit, minmax(210px, 1fr));
  gap: 10px; margin: 12px 0;
}
.av-kpi {
  display: flex; flex-direction: column; gap: 3px;
  padding: 10px 12px; border: 1px solid var(--border); border-radius: 8px; font-size: 12px;
}
.av-kpi b { font-size: 16px; font-variant-numeric: tabular-nums; }
.av-kpi small { color: var(--muted, #8b949e); }
.av-h4 { margin: 14px 0 6px; font-size: 13px; }
.av-table-wrap { overflow: auto; max-height: 36vh; border: 1px solid var(--border); border-radius: 8px; }
.av-ic-wrap { max-height: 24vh; }
.av-table { width: 100%; border-collapse: collapse; font-size: 12px; font-variant-numeric: tabular-nums; }
.av-table th, .av-table td { padding: 5px 8px; text-align: right; white-space: nowrap; }
.av-table th:first-child, .av-table td:first-child { text-align: left; }
.av-table thead th {
  position: sticky; top: 0; background: var(--panel); color: var(--text-dim);
  border-bottom: 1px solid var(--border); font-weight: 600;
}
.av-table tbody tr { border-bottom: 1px solid color-mix(in srgb, var(--border) 55%, transparent); }
.av-table tbody tr.av-top { background: color-mix(in srgb, #d29922 10%, transparent); }
.av-notes { margin: 12px 0 0; padding-left: 18px; font-size: 12px; line-height: 1.7; color: var(--text-dim); }
.up { color: var(--up, #f85149); }
.down { color: var(--down, #3fb950); }
</style>