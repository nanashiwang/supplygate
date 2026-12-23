<template>
  <div class="usage-board">
    <div class="board-heading">
      <div>
        <div class="flex flex-wrap items-center gap-3">
          <h1 class="text-2xl font-bold tracking-tight">{{ t('platformUsage.title') }}</h1>
          <span class="demo-label"><FlaskConical :size="14" />{{ t('platformUsage.demo') }}</span>
        </div>
        <p class="workspace-description mt-1">{{ t('platformUsage.disclosure') }}</p>
      </div>
      <span class="live-clock workspace-caption">
        <span class="live-dot" aria-hidden="true" />
        <Clock3 :size="14" />{{ t('platformUsage.liveClock', { time: demo.clock }) }}
      </span>
    </div>

    <section class="summary" :aria-label="t('platformUsage.overview')">
      <article v-for="item in cards" :key="item.id" class="measure" :title="item.exact">
        <h2>
          <span class="metric-icon" :style="{ color: item.color }"><component :is="item.icon" :size="16" /></span>
          {{ t('platformUsage.' + item.id) }}
        </h2>
        <strong>{{ item.value }}</strong>
        <p class="workspace-caption">{{ t('platformUsage.' + item.detail) }}</p>
      </article>
    </section>

    <section class="panel trend-panel" aria-labelledby="usage-trend-title">
      <div class="panel-heading">
        <h2 id="usage-trend-title">
          <span class="metric-icon text-emerald-600"><ChartColumnStacked :size="17" /></span>
          {{ t(group === 'vendor' ? 'platformUsage.vendorTrend' : 'platformUsage.modelTrend') }}
        </h2>
        <div class="selectors">
          <div class="segment-group" role="group" :aria-label="t('platformUsage.measure')">
            <button v-for="key in metrics" :key="key" :aria-pressed="metric === key" @click="metric = key">
              {{ t('platformUsage.' + key) }}
            </button>
          </div>
          <div class="segment-group" role="group" :aria-label="t('platformUsage.groupBy')">
            <button v-for="key in groups" :key="key" :aria-pressed="group === key" @click="group = key">
              {{ t('platformUsage.' + key) }}
            </button>
          </div>
        </div>
      </div>
      <div class="chart-note workspace-caption">
        <span>{{ t('platformUsage.hint') }}</span>
        <span aria-live="polite">{{ current.date }} · {{ metricLabel }} <b>{{ format(current.sum) }}</b></span>
      </div>
      <UsageBars :days="days" :selected="selected" :metric-label="metricLabel" :format="format" @select="select" />
    </section>

    <div class="breakdown">
      <section class="panel share-panel" aria-labelledby="usage-share-title">
        <div class="panel-heading">
          <h2 id="usage-share-title"><span class="metric-icon text-blue-600"><ChartPie :size="17" /></span>{{ t('platformUsage.share', { metric: metricLabel }) }}</h2>
          <span class="workspace-caption">{{ current.date }}</span>
        </div>
        <div class="ring-area">
          <div class="share-ring" :style="{ background: ring }">
            <div>
              <span class="workspace-caption">{{ t('platformUsage.total') }}</span>
              <strong :title="format(current.sum)">{{ format(current.sum, metric === 'tokens') }}</strong>
            </div>
          </div>
        </div>
      </section>

      <section class="panel ranking" aria-labelledby="usage-rank-title">
        <div class="panel-heading">
          <h2 id="usage-rank-title">
            <span class="metric-icon text-orange-500"><ListOrdered :size="17" /></span>
            {{ t(group === 'vendor' ? 'platformUsage.vendorRank' : 'platformUsage.modelRank') }}
          </h2>
          <div class="segment-group" role="group" :aria-label="t('platformUsage.date')">
            <button :aria-pressed="selected === days.length - 2" @click="select(days.length - 2)">{{ t('platformUsage.yesterday') }}</button>
            <button :aria-pressed="isToday" @click="select(days.length - 1)">{{ t('platformUsage.today') }}</button>
          </div>
        </div>
        <div class="ranking-header workspace-caption">
          <span>{{ current.date }}</span><span>{{ metricLabel }}</span>
          <span>{{ t('platformUsage.portion') }}</span>
          <span>{{ t(isToday ? 'platformUsage.sameTime' : 'platformUsage.change') }}</span>
        </div>
        <ol v-if="current.sum">
          <li v-for="(part, i) in ranked" :key="part.name" class="rank-row">
            <div class="rank-name">
              <span class="workspace-caption">{{ i + 1 }}</span>
              <i :style="{ background: part.color }" />
              <span class="model-name">{{ part.name }}</span>
              <div class="bar-track"><div :style="{ width: part.share * 100 + '%', background: part.color }" /></div>
            </div>
            <span :title="format(part.value)">{{ format(part.value, metric === 'tokens') }}</span>
            <span>{{ percentage.format(part.share) }}</span>
            <span v-if="part.change !== null" :class="part.change >= 0 ? 'gain' : 'loss'">
              {{ signedPercentage.format(part.change) }}
            </span>
            <span v-else>—</span>
          </li>
        </ol>
        <p v-else class="workspace-description py-12 text-center">{{ t('platformUsage.zero') }}</p>
      </section>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useNow } from '@vueuse/core'
import {
  ChartColumnStacked, ChartPie, CircleDollarSign, Clock3, FlaskConical, Gauge,
  Hash, Layers, ListOrdered, Radio, Zap
} from '@lucide/vue'
import { distribution, usageDemo, type Grouping, type Metric } from './usageDemo'
import UsageBars from './UsageBars.vue'

const { t, locale } = useI18n()
const metrics: Metric[] = ['cost', 'requests', 'tokens']
const groups: Grouping[] = ['vendor', 'model']
const metric = ref<Metric>('cost')
const group = ref<Grouping>('model')
const metricLabel = computed(() => t('platformUsage.' + metric.value))
const now = useNow({ interval: 3000 })
const demo = computed(() => usageDemo(now.value))
const days = computed(() => distribution(demo.value, metric.value, group.value))
const selectedDate = ref('')
const selected = computed(() => {
  const index = days.value.findIndex(day => day.date === selectedDate.value)
  return index < 0 ? demo.value.defaultIndex : index
})
function select(index: number) {
  selectedDate.value = days.value[index].date
}
const current = computed(() => days.value[selected.value])
const isToday = computed(() => selected.value === days.value.length - 1)
const ranked = computed(() => [...current.value.segments].sort((a, b) => b.value - a.value))
const ring = computed(() => {
  if (!current.value.sum) return 'var(--soft)'
  let end = 0
  const stops = ranked.value.map(part => {
    const start = end
    end += part.share * 100
    return part.color + ' ' + start + '% ' + end + '%'
  })
  return 'conic-gradient(' + stops.join(', ') + ')'
})

const number = new Intl.NumberFormat('en-US', { maximumFractionDigits: 2 })
const integer = new Intl.NumberFormat('en-US', { maximumFractionDigits: 0 })
const rate = new Intl.NumberFormat('en-US', { minimumFractionDigits: 1, maximumFractionDigits: 1 })
const dollars = new Intl.NumberFormat('en-US', { style: 'currency', currency: 'USD' })
const percentage = new Intl.NumberFormat('en-US', { style: 'percent', maximumFractionDigits: 1 })
const signedPercentage = new Intl.NumberFormat('en-US', { style: 'percent', maximumFractionDigits: 1, signDisplay: 'exceptZero' })
const compact = computed(() => new Intl.NumberFormat(locale.value, { notation: 'compact', maximumFractionDigits: 2 }))
function format(value: number, short = false) {
  if (metric.value === 'cost') return short ? '$' + number.format(value / 100) : dollars.format(value / 100)
  return short ? compact.value.format(value) : number.format(value)
}
const cards = computed(() => {
  const { requests, cost, tokens, rpm, tpm, accounts } = demo.value.summary
  return [
    { id: 'requests', icon: Hash, color: '#3269ed', value: integer.format(requests), detail: 'todayTotal' },
    { id: 'cost', icon: CircleDollarSign, color: '#0aa273', value: dollars.format(cost / 100), detail: 'todayTotal' },
    { id: 'tokens', icon: Layers, color: '#9160d6', value: integer.format(tokens), exact: integer.format(tokens), detail: 'todayTotal' },
    { id: 'rpm', icon: Gauge, color: '#e6891c', value: rate.format(rpm), detail: 'perMinute' },
    { id: 'tpm', icon: Zap, color: '#159abb', value: integer.format(Math.round(tpm)), exact: integer.format(Math.round(tpm)), detail: 'tokensPerMinute' },
    { id: 'accounts', icon: Radio, color: '#df537e', value: integer.format(accounts), detail: 'liveAccounts' }
  ]
})
</script>

<style scoped>
.usage-board { container: board / inline-size; font-variant-numeric: tabular-nums; max-width: 1500px; margin-inline: auto; display: grid; grid-template-columns: minmax(0, 1fr); gap: 18px; }
.board-heading, .panel-heading, .chart-note { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 10px; }
.board-heading { align-items: end; }
.demo-label { display: inline-flex; align-items: center; gap: 5px; padding: 3px 9px; border-radius: 6px; background: #fff3da; color: #97560c; font-size: 12px; font-weight: 600; }
.dark .demo-label { color: #fbd287; background: #493415; }
.live-clock { display: inline-flex; align-items: center; gap: 6px; }
.live-dot { width: 7px; height: 7px; border-radius: 999px; background: #10b981; box-shadow: 0 0 0 3px #10b98126; animation: live-pulse 2.4s ease-in-out infinite; }
@keyframes live-pulse { 0%, 100% { opacity: 1; transform: scale(1); } 50% { opacity: .45; transform: scale(.88); } }
.summary { display: grid; grid-template-columns: repeat(6, minmax(0, 1fr)); gap: 12px; }
.measure, .panel { background: var(--panel); border: 1px solid var(--line); border-radius: 14px; box-shadow: 0 2px 6px #00000007; min-width: 0; }
.measure { container-type: inline-size; padding: 15px; }
h2 { display: flex; align-items: center; gap: 9px; font-size: 16px; font-weight: 600; line-height: 22px; }
.measure h2 { font-size: 13px; font-weight: 500; color: var(--muted); }
.metric-icon { display: inline-grid; place-items: center; width: 27px; height: 27px; border-radius: 8px; background: color-mix(in srgb, currentColor 11%, transparent); flex: none; }
.measure strong { display: block; margin: 10px 0 4px; font-size: clamp(13px, 11.8cqw, 23px); line-height: 1.18; letter-spacing: -.025em; font-weight: 650; white-space: nowrap; }
.panel { padding: 18px 20px; }
.selectors { display: flex; gap: 12px; flex-wrap: wrap; }
.segment-group > button { font-size: 13px; line-height: 18px; padding: 5px 11px; color: var(--muted); }
.segment-group > button[aria-pressed=true] { background: #3269ed12; color: #245cdb; font-weight: 600; }
.dark .segment-group > button[aria-pressed=true] { background: #3269ed30; color: #a6c2ff; }
.chart-note { margin-top: 12px; }
.chart-note b { color: var(--ink); font-size: 13px; }
.breakdown { display: grid; grid-template-columns: minmax(0, 4fr) minmax(0, 6fr); gap: 18px; }
.share-panel { display: flex; flex-direction: column; }
.ring-area { flex: 1; display: grid; place-items: center; margin-block: 20px 6px; }
.share-ring { display: grid; place-items: center; width: min(100%, 228px); aspect-ratio: 1; border-radius: 100%; }
.share-ring > div { display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 4px; width: 71%; height: 71%; border-radius: 100%; background: var(--panel); }
.share-ring strong { font-size: 21px; letter-spacing: -.02em; font-weight: 600; }
.ranking { container-type: inline-size; }
.ranking-header, .rank-row { display: grid; grid-template-columns: minmax(0, 1fr) 22% 13% 19%; align-items: center; gap: 8px; text-align: right; }
.ranking-header { margin-block: 17px 4px; padding-bottom: 8px; border-bottom: 1px solid var(--line); }
.ranking-header > :first-child, .rank-name { text-align: left; }
.rank-row { padding: 8px 0; font-size: 13px; }
.rank-name { display: grid; align-items: center; grid-template-columns: 14px 9px minmax(0, 1fr); gap: 3px 7px; font-weight: 500; }
.model-name { overflow-wrap: anywhere; }
.rank-name i { width: 9px; height: 9px; border-radius: 3px; }
.bar-track { grid-column: 3; height: 3px; background: var(--soft); border-radius: 99px; }
.bar-track > div { height: 100%; border-radius: inherit; transition: width .45s ease; }
.gain { color: #098357; }
.loss { color: #cf4056; }
.dark .gain { color: #50d8a0; }
.dark .loss { color: #ff94a6; }
@media (prefers-reduced-motion: reduce) {
  .live-dot { animation: none; }
  .bar-track > div { transition: none; }
}
@container board (max-width: 940px) {
  .summary { grid-template-columns: repeat(3, minmax(0, 1fr)); }
  .measure { padding: 12px 15px; }
  .measure strong { font-size: clamp(15px, 11.8cqw, 22px); margin-top: 6px; }
  .breakdown { grid-template-columns: minmax(0, 1fr) minmax(0, 1.75fr); }
  .share-ring strong { font-size: 18px; }
}
@container board (max-width: 735px) {
  .breakdown { grid-template-columns: minmax(0, 1fr); }
  .panel { padding: 14px; }
  .share-ring { width: min(100%, 188px); }
  .ring-area { margin-block: 10px 4px; }
  .selectors { gap: 6px; }
  .segment-group > button { padding: 5px 8px; font-size: 12px; }
  .measure strong { font-size: clamp(13px, 11.5cqw, 20px); }
  .chart-note { gap: 5px; }
  .board-heading h1 { font-size: 21px; }
}
@container board (max-width: 540px) {
  .summary { grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 8px; }
  .measure { padding: 10px 12px; }
  .measure h2 { font-size: 12px; }
  .measure .metric-icon { width: 22px; height: 22px; border-radius: 6px; }
  .measure strong { font-size: clamp(12.5px, 11cqw, 19px); margin: 5px 0 2px; }
  .measure p { font-size: 11px; }
}
@container (max-width: 430px) {
  .ranking-header, .rank-row { grid-template-columns: minmax(0, 1fr) 26% 15% 18%; gap: 4px; font-size: 11px; }
  .rank-name { grid-template-columns: 10px 6px minmax(0, 1fr); column-gap: 4px; }
  .rank-name i { width: 6px; height: 6px; }
  .ranking-header { font-size: 10px; }
  .rank-name .workspace-caption { font-size: inherit; }
}
@container (max-width: 345px) {
  .ranking-header, .rank-row { grid-template-columns: minmax(0, 1fr) 62px 36px 44px; }
  .rank-name { grid-template-columns: 6px minmax(0, 1fr); }
  .rank-name .workspace-caption { display: none; }
  .bar-track { grid-column: 2; }
}
</style>
