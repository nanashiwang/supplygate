<template>
  <div class="quote-editor">
    <div class="quote-grid quote-head workspace-caption" aria-hidden="true">
      <span>{{ t('supplierQuote.model') }}</span>
      <span v-for="field in priceFields" :key="field">{{ t('supplierQuote.' + field) }}</span>
    </div>
    <div v-for="(row, index) in rows" :key="row.model" class="quote-grid quote-row">
      <div class="model text-sm font-medium">{{ row.model }}</div>
      <label v-for="field in priceFields" :key="field" class="min-w-0">
        <span class="workspace-caption">{{ t('supplierQuote.' + field) }}</span>
        <input
          class="input tabular-nums" type="number" step="any" min="0" inputmode="decimal"
          :aria-label="row.model + ' · ' + t('supplierQuote.' + field) + ' $/MTok'"
          :value="row[field]" @input="update(index, field, $event)"
        >
      </label>
    </div>
  </div>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { priceFields, type PriceField, type SupplierPricingRow } from '@/utils/supplierPricing'

const { t } = useI18n()
const rows = defineModel<SupplierPricingRow[]>({ required: true })

function update(index: number, field: PriceField, event: Event) {
  const input = event.target as HTMLInputElement
  const value = input.value === '' ? null : input.valueAsNumber
  rows.value = rows.value.map((row, i) => i === index ? { ...row, [field]: value } : row)
}
</script>

<style scoped>
.quote-editor { container-type: inline-size; }
.quote-grid { display: grid; grid-template-columns: minmax(0, 1.7fr) repeat(5, minmax(0, 1fr)); align-items: center; gap: 8px; }
.quote-row { padding-block: 10px; }
.quote-row + .quote-row { border-top: 1px solid var(--line); }
.model { overflow-wrap: anywhere; }
label > span { display: none; }
.input { padding-inline: 8px; }
@container (max-width: 670px) {
  .quote-head { display: none; }
  .quote-row { grid-template-columns: repeat(2, minmax(0, 1fr)); align-items: end; }
  .model { grid-column: 1 / -1; }
  label > span { display: block; margin-bottom: 4px; }
}
</style>
