<template>
  <div class="space-y-1 text-xs">
    <p v-if="!rules" class="text-amber-700 dark:text-amber-400">{{ t('supply.priceUnavailable') }}</p>
    <template v-else>
      <div v-for="group in groups" :key="group.models.join(',')" class="break-words">
        <span class="workspace-caption">{{ group.models.join(', ') }} · </span>
        <span v-if="!group.rule">{{ t('supply.standardPrice') }}</span>
        <span v-else-if="group.rule.billing_mode === 'token'">
          {{ t('supply.tokenRates', {
            input: perTokenToMTok(group.rule.input_price) ?? 0,
            output: perTokenToMTok(group.rule.output_price) ?? 0,
            write: perTokenToMTok(group.rule.cache_write_price) ?? 0,
            read: perTokenToMTok(group.rule.cache_read_price) ?? 0
          }) }}
          <span v-if="group.rule.image_output_price != null">
            · {{ t('supply.imageRate', { price: perTokenToMTok(group.rule.image_output_price) }) }}
          </span>
        </span>
        <span v-else>{{ t(group.rule.billing_mode === 'image' ? 'supply.perImage' : 'supply.perRequest', { price: group.rule.per_request_price }) }}</span>
      </div>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { ChannelModelPricing } from '@/types'
import { matchSupplierPrice, perTokenToMTok } from '@/utils/supplierPricing'

const props = defineProps<{ rules: ChannelModelPricing[] | null; models: string[]; platform: string }>()
const { t } = useI18n()
const groups = computed(() => {
  const entries = new Map<ChannelModelPricing | undefined, string[]>()
  for (const model of props.models) {
    const rule = matchSupplierPrice(props.rules ?? [], props.platform, model)
    const list = entries.get(rule) ?? []
    list.push(model)
    entries.set(rule, list)
  }
  return Array.from(entries, ([rule, models]) => ({ rule, models }))
})
</script>
