<template>
  <article class="metric-card" :class="{ compact }">
    <div class="metric-title">
      <span>{{ label }}</span>
      <slot name="indicator" />
    </div>
    <div class="metric-value" :title="title" :style="{ '--digits': String(value).length }">
      {{ value }}<span v-if="unit">{{ unit }}</span>
    </div>
    <div v-if="detail || hint || $slots.default" class="metric-foot">
      <div v-if="detail" class="font-medium">{{ detail }}</div>
      <slot />
      <div v-if="hint" class="workspace-caption">{{ hint }}</div>
    </div>
  </article>
</template>

<script setup lang="ts">
defineProps<{
  label: string
  value: string | number
  unit?: string
  detail?: string
  hint?: string
  title?: string
  compact?: boolean
}>()
</script>

<style scoped>
.metric-card {
  display: flex;
  flex-direction: column;
  min-width: 0;
  min-height: 162px;
  padding: 20px 24px;
  border: 1px solid var(--line);
  border-radius: 14px;
  background: linear-gradient(to bottom, var(--panel), color-mix(in srgb, var(--ink) 5.5%, var(--panel)));
  box-shadow: 0 1px 3px rgb(0 0 0 / .06);
  font-size: 14px;
  font-variant-numeric: tabular-nums;
  container-type: inline-size;
  overflow-wrap: anywhere;
}
.metric-title { display: flex; align-items: center; justify-content: space-between; gap: 4px; color: var(--muted); line-height: 20px; }
.metric-value { font-size: 30px; line-height: 36px; font-weight: 600; letter-spacing: -.035em; margin: 8px 0 auto; }
.metric-value span { font-size: 14px; color: var(--muted); font-weight: 400; letter-spacing: 0; margin-left: 6px; }
.metric-foot { margin-top: 15px; display: grid; gap: 6px; line-height: 20px; }
.compact { min-height: 134px; }
.compact .metric-value { font-size: 24px; line-height: 32px; }
@media (max-width: 1180px) {
  .metric-card { padding: 16px; }
  .metric-value { font-size: 25px; }
}
@media (max-width: 767px) {
  .metric-card { min-height: 120px; padding: 13px; }
  .metric-title, .metric-foot { font-size: 12px; }
  .metric-value, .compact .metric-value { margin-top: 4px; font-size: 22px; line-height: 28px; }
  .metric-foot { margin-top: 10px; gap: 4px; text-wrap: balance; }
}
@supports (font-size: 1cqi) {
  .metric-value, .compact .metric-value {
    font-size: clamp(13px, calc(150cqi / var(--digits)), var(--value-size, 30px));
  }
  .compact { --value-size: 24px; }
  @media (max-width: 1180px) { .metric-card { --value-size: 24px; } }
  @media (max-width: 767px) { .metric-card { --value-size: 22px; } }
}
</style>
