<template>
  <div class="trend">
    <div class="axis-y" aria-hidden="true">
      <span v-for="i in 5" :key="i">{{ format((5 - i) * step) }}</span>
    </div>
    <div
      class="plot"
      role="slider"
      tabindex="0"
      :aria-label="label"
      :aria-valuemin="1"
      :aria-valuemax="values.length"
      :aria-valuenow="index + 1"
      :aria-valuetext="description"
      @pointermove="inspect"
      @pointerdown="inspect"
      @pointerleave="active = undefined"
      @focus="active = index"
      @blur="active = undefined"
      @keydown.left.prevent="active = Math.max(0, index - 1)"
      @keydown.right.prevent="active = Math.min(values.length - 1, index + 1)"
      @keydown.home.prevent="active = 0"
      @keydown.end.prevent="active = values.length - 1"
      @keydown.esc="active = undefined"
    >
      <svg viewBox="0 0 100 100" preserveAspectRatio="none" aria-hidden="true">
        <defs>
          <linearGradient :id="gradient" x1="0" x2="0" y1="0" y2="1">
            <stop offset="0%" stop-color="currentColor" stop-opacity=".48" />
            <stop offset="100%" stop-color="currentColor" stop-opacity=".02" />
          </linearGradient>
        </defs>
        <line v-for="i in 5" :key="i" x1="0" x2="100" :y1="(i-1)*25" :y2="(i-1)*25" stroke="var(--line)" opacity=".55" vector-effect="non-scaling-stroke" />
        <polygon :points="'0,100 ' + path + ' 100,100'" :fill="'url(#' + gradient + ')'" />
        <polyline :points="path" fill="none" stroke="currentColor" stroke-linejoin="round" stroke-width="2" vector-effect="non-scaling-stroke" />
      </svg>
      <div v-if="active !== undefined || values.length === 1" class="marker" :style="{ left: x(index) + '%' }">
        <span :style="{ top: y(values[index]) + '%' }"></span>
        <div v-if="active !== undefined" class="tooltip" :class="{ right: x(index) > 50 }">
          {{ labels[index] }}<br><strong>{{ label }} &nbsp; {{ format(values[index]) }}</strong>
        </div>
      </div>
      <div class="axis-x" aria-hidden="true">
        <span v-for="i in ticks" :key="i">{{ labels[i] }}</span>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, useId } from 'vue'
import { useWindowSize } from '@vueuse/core'
import { formatCount } from '@/utils/supplierReport'

const props = withDefaults(defineProps<{
  label: string
  labels: string[]
  values: number[]
  format?: (value: number) => string
}>(), { format: formatCount })
const gradient = 'area-' + useId()
const { width } = useWindowSize()
const active = ref<number>()
const index = computed(() => Math.max(0, Math.min(active.value ?? Infinity, props.values.length - 1)))
const description = computed(() => props.labels[index.value] + ' ' + props.format(props.values[index.value]))
const step = computed(() => {
  const peak = Math.max(...props.values, 0)
  if (!peak) return 1
  const multiple = Math.pow(10, Math.floor(Math.log10(peak / 4)))
  const tick = Math.ceil(peak / 4 / multiple) * multiple
  return props.values.every(Number.isInteger) ? Math.ceil(tick) : tick
})
const x = (i: number) => props.values.length === 1 ? 50 : 100 * i / (props.values.length - 1)
const y = (value: number) => 100 - 25 * value / step.value
const path = computed(() => props.values.map((value, i) => x(i) + ',' + y(value)).join(' '))
const ticks = computed(() => {
  const last = props.labels.length - 1
  const count = Math.min(last + 1, width.value < 640 ? 4 : width.value < 1280 ? 8 : 12)
  return Array.from({ length: count }, (_, i) => Math.round(i * last / (count - 1 || 1)))
})
function inspect(event: PointerEvent) {
  const box = (event.currentTarget as HTMLElement).getBoundingClientRect()
  active.value = Math.round((event.clientX - box.left) * (props.values.length - 1) / box.width)
}
</script>

<style scoped>
.trend { display: flex; gap: 14px; padding: 10px 2px 30px; font-variant-numeric: tabular-nums; }
.plot { height: 210px; min-width: 0; flex: 1; position: relative; cursor: crosshair; }
.plot svg { width: 100%; height: 100%; overflow: visible; }
.axis-y, .axis-x { display: flex; justify-content: space-between; color: var(--muted); font-size: 12px; line-height: 16px; }
.axis-y { flex-direction: column; align-items: flex-end; margin: -8px 0; }
.axis-x { margin-top: 12px; }
.marker { position: absolute; inset-block: 0; border-left: 1px dashed var(--muted); pointer-events: none; }
.marker span { position: absolute; width: 9px; height: 9px; border-radius: 50%; background: var(--ink); border: 2px solid var(--panel); transform: translate(-55%, -50%); }
.tooltip { position: absolute; top: 10px; left: 8px; font-size: 12px; background: var(--ink); color: var(--panel); padding: 8px 12px; white-space: nowrap; border-radius: 8px; }
.tooltip.right { left: auto; right: 8px; }
@media (max-width: 640px) { .plot { height: 160px; } .trend { gap: 8px; } .axis-y, .axis-x { font-size: 10px; } }
</style>
