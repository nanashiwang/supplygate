<template>
  <div class="usage-chart">
    <div class="axis" aria-hidden="true">
      <span v-for="i in 5" :key="i">{{ format((5 - i) * step, true) }}</span>
    </div>
    <div ref="plot" class="plot" role="group" :aria-label="metricLabel" @pointerleave="hover = null" @keydown.esc="hover = null">
      <div class="grid-lines" aria-hidden="true"><i v-for="i in 5" :key="i" /></div>
      <button v-for="(day, index) in days" :key="day.date" type="button" class="day"
        :aria-label="day.date + ' · ' + metricLabel + ' ' + format(day.sum)"
        :aria-pressed="selected === index" :tabindex="selected === index ? 0 : -1"
        @click="emit('select', index)"
        @pointermove="event => { if (event.pointerType === 'mouse') hover = index }"
        @blur="hover = null"
        @keydown.left.prevent="move(index - 1)" @keydown.right.prevent="move(index + 1)"
        @keydown.home.prevent="move(0)" @keydown.end.prevent="move(days.length - 1)">
        <span class="stack" aria-hidden="true">
          <span v-for="part in day.segments" :key="part.name"
            :style="{ backgroundColor: part.color, height: (part.value / (4 * step)) * 100 + '%' }" />
        </span>
        <span class="date" aria-hidden="true">
          <span>{{ day.date.slice(5).replace('-', '/') }}</span>
          <span>{{ dayLabel(index) }}</span>
        </span>
      </button>
      <div v-if="preview" aria-hidden="true" class="chart-tip" :style="tipPosition">
        <div class="flex justify-between gap-2 font-semibold">
          <span>{{ preview.date }}</span><span>{{ format(preview.sum) }}</span>
        </div>
        <div v-for="part in preview.segments" :key="part.name" class="flex items-center gap-2">
          <i class="key-dot" :style="{ background: part.color }" />
          <span>{{ part.name }}</span><span class="ml-auto font-medium">{{ format(part.value) }}</span>
        </div>
      </div>
    </div>
    <ul class="legend">
      <li v-for="part in days[selected].segments" :key="part.name">
        <i class="key-dot" :style="{ background: part.color }" />{{ part.name }}
      </li>
    </ul>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { UsageDay } from './usageDemo'

const props = defineProps<{
  days: UsageDay[]
  selected: number
  metricLabel: string
  format: (value: number, compact?: boolean) => string
}>()
const emit = defineEmits<{ select: [index: number] }>()
const { t, locale } = useI18n()
const hover = ref<number | null>(null)
const plot = ref<HTMLElement>()
const step = computed(() => {
  const quarter = Math.max(1, ...props.days.map(day => day.sum / 4))
  const unit = 10 ** Math.floor(Math.log10(quarter))
  return Math.ceil(quarter / unit) * unit
})
const preview = computed(() => hover.value === null ? null : props.days[hover.value])
const tipPosition = computed(() => {
  const fraction = ((hover.value ?? 0) + 0.5) / props.days.length
  const side = fraction < 0.5 ? 'left' : 'right'
  const distance = Math.min(fraction, 1 - fraction) * 100
  return { [side]: 'min(calc(' + distance + '% + 14px), 100% - var(--tip-width))' }
})
const weekday = computed(() => new Intl.DateTimeFormat(locale.value, { weekday: 'short', timeZone: 'UTC' }))
function dayLabel(index: number) {
  const offset = props.days.length - 1 - index
  if (offset < 2) return t(offset ? 'platformUsage.yesterday' : 'platformUsage.today')
  return weekday.value.format(new Date(props.days[index].date))
}
function move(index: number) {
  if (index < 0 || index >= props.days.length) return
  hover.value = null
  emit('select', index)
  plot.value?.querySelectorAll('button')[index]?.focus({ preventScroll: true })
}
</script>

<style scoped>
.usage-chart {
  display: grid;
  grid-template-columns: auto minmax(0, 1fr);
  column-gap: 12px;
  margin-top: 25px;
  font-size: 12px;
  font-variant-numeric: tabular-nums;
  color: var(--muted);
  container-type: inline-size;
}
.axis, .grid-lines { display: flex; flex-direction: column; justify-content: space-between; }
.axis { margin: -8px 0; text-align: right; line-height: 16px; }
.plot { position: relative; display: flex; height: clamp(184px, 24cqw, 264px); }
.grid-lines { position: absolute; inset: 0; pointer-events: none; }
.grid-lines i { border-top: 1px dashed var(--line); }
.grid-lines i:last-child { border-top-style: solid; }
.day { position: relative; display: flex; justify-content: center; flex: 1; min-width: 0; border-radius: 5px 5px 0 0; }
.day:hover { background: color-mix(in srgb, var(--muted) 6%, transparent); }
.day[aria-pressed=true] { background: #3674fc14; box-shadow: inset 0 -2px 0 #3674fc; }
.day:focus-visible { z-index: 1; }
.stack {
  display: flex;
  width: clamp(9px, 41%, 40px);
  height: 100%;
  flex-direction: column-reverse;
  pointer-events: none;
}
.stack span { transition: height .45s ease; }
.stack span:last-child { border-radius: 3px 3px 0 0; }
@media (prefers-reduced-motion: reduce) {
  .stack span { transition: none; }
}
.date { position: absolute; top: calc(100% + 9px); display: grid; gap: 1px; line-height: 16px; white-space: nowrap; }
.day[aria-pressed=true] .date { color: #285ed6; font-weight: 600; }
.dark .day[aria-pressed=true] .date { color: #93b6ff; }
.legend { grid-column: 1 / -1; margin-top: 60px; display: flex; flex-wrap: wrap; justify-content: center; gap: 6px 18px; }
.legend li { display: flex; align-items: center; gap: 6px; }
.key-dot { display: inline-block; width: 9px; height: 9px; flex: none; border-radius: 3px; }
.chart-tip {
  --tip-width: min(264px, 100%);
  width: var(--tip-width);
  position: absolute;
  z-index: 2;
  top: 4px;
  padding: 12px;
  color: var(--ink);
  background: var(--panel);
  border: 1px solid var(--line);
  box-shadow: 0 6px 22px #0002;
  border-radius: 10px;
  pointer-events: none;
  display: grid;
  gap: 5px;
}
@container (max-width: 760px) {
  .date { font-size: 11px; }
  .legend { gap: 6px 12px; }
}
@container (max-width: 600px) {
  .day:nth-of-type(odd) .date { display: none; }
  .date span + span { display: none; }
  .legend { margin-top: 39px; font-size: 11px; }
  .day:last-of-type .date { right: -4px; }
  .axis { font-size: 10px; }
}
@container (max-width: 390px) {
  .day:nth-of-type(n) .date { display: none; }
  .day:nth-of-type(3n-1) .date { display: grid; }
  .stack { width: 60%; }
  .chart-tip { font-size: 11px; padding: 8px; }
}
</style>
