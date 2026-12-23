<template>
  <div class="tabular-nums">
    <template v-if="q.base.per_request">{{ priceUSD(q.base.per_request) }} / {{ t('market.perRequest') }}</template>
    <template v-else-if="q.base.per_image">{{ priceUSD(q.base.per_image) }} / {{ t('market.perImage') }}</template>
    <template v-else>
      {{ priceUSD(q.base.input) }} / {{ priceUSD(q.base.output) }}
      <span class="workspace-caption block md:hidden">{{ t('market.unit') }}</span>
      <details v-if="q.base.cache_read || q.base.cache_write || q.base.image_output || q.base.long_context || q.base.priority_input" class="workspace-caption mt-1 space-y-1">
        <summary class="cursor-pointer">{{ t('market.extra') }}</summary>
        <p v-for="field in extra" :key="field.key"><template v-if="q.base[field.key]">{{ t('market.' + field.name) }} · {{ priceUSD(q.base[field.key] || 0) }}</template></p>
        <p v-if="q.base.priority_input">{{ t('market.priority') }} · {{ priceUSD(q.base.priority_input) }} / {{ priceUSD(q.base.priority_output || q.base.output) }}</p>
        <p v-if="q.base.long_context">{{ t('market.long', { n: q.base.long_context, input: q.base.long_input, output: q.base.long_output }) }}</p>
      </details>
    </template>
  </div>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { priceUSD, type SupplyOffer } from '@/api/supplyCatalog'

defineProps<{ q: SupplyOffer }>()
const { t } = useI18n()
const extra = [
  { key: 'cache_read', name: 'read' }, { key: 'cache_write', name: 'write' }, { key: 'cache_hour', name: 'longWrite' },
  { key: 'image_output', name: 'image' }
] as const
</script>
