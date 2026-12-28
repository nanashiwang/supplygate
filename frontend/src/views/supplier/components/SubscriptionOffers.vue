<template>
  <div>
    <div class="series-grid workspace-caption hidden pb-3 text-xs md:grid">
      <span>{{ t('market.series') }}</span>
      <span>{{ t('market.discount') }}</span>
      <span>{{ t('market.perDollar') }}</span>
    </div>
    <article v-for="series in groups" :key="series.name" class="border-t border-gray-100 py-4 text-sm last:pb-0 dark:border-dark-700">
      <div class="series-grid grid items-center">
        <div class="min-w-0">
          <div class="flex items-center gap-2 font-semibold">
            <PlatformIcon :platform="series.models[0].platform" size="sm" />
            <span class="break-words">{{ series.name }}</span>
          </div>
          <button class="workspace-caption mt-1 inline-flex items-center gap-1 hover:underline"
            :aria-label="series.name + ' · ' + t('market.seeModels')"
            :aria-expanded="expanded === series.name" @click="expanded = expanded === series.name ? '' : series.name">
            {{ t('market.modelCount', { n: series.models.length }) }}
            <ChevronDown :size="14" :class="{ 'rotate-180': expanded === series.name }" />
          </button>
          <p v-if="series.models[0].auth === 'project'" class="workspace-caption">{{ t('market.project') }}</p>
          <p v-else-if="series.models[0].auth === 'gemini_oauth'" class="workspace-caption">Google One / Code Assist</p>
          <p v-else-if="series.models[0].auth === 'refresh_token'" class="workspace-caption">Google OAuth / Refresh Token</p>
        </div>
        <span class="font-semibold tabular-nums max-md:text-right">
          {{ series.discount ? subscriptionPercent(series.discount) : t('market.seeModels') }}
        </span>
        <div class="font-semibold tabular-nums text-emerald-700 dark:text-emerald-400">
          <template v-if="series.discount">
            <span class="workspace-caption mr-1 md:hidden">{{ t('market.perDollar') }}</span>{{ priceUSD(series.discount) }}
          </template>
        </div>
        <button class="btn btn-secondary btn-sm" :disabled="paused" @click="emit('select', series.models[0])">{{ t('market.connect') }}</button>
      </div>
      <div v-if="expanded === series.name" class="mt-3 rounded-lg bg-gray-50 px-4 py-2 dark:bg-dark-800">
        <div class="workspace-caption hidden py-2 text-xs md:grid md:grid-cols-2">
          <span>{{ t('market.model') }}</span><span>{{ t('market.base') }} · {{ t('market.unit') }}</span>
        </div>
        <div v-for="q in series.models" :key="q.model" class="grid gap-y-1 py-2 text-xs md:grid-cols-2">
          <div>
            <span class="break-all font-mono">{{ q.model }}</span>
            <span v-if="!series.discount" class="ml-2">{{ subscriptionPercent(q.discount) }}</span>
            <p v-if="q.condition" class="workspace-caption">{{ q.condition }}</p>
          </div>
          <OfficialModelPrice :q="q" />
        </div>
      </div>
    </article>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { ChevronDown } from '@lucide/vue'
import PlatformIcon from '@/components/common/PlatformIcon.vue'
import { priceUSD, type SupplyOffer } from '@/api/supplyCatalog'
import { subscriptionPercent, subscriptionSeries } from '@/utils/subscriptionPricing'
import OfficialModelPrice from './OfficialModelPrice.vue'

const props = defineProps<{ offers: SupplyOffer[]; paused: boolean }>()
const emit = defineEmits<{ select: [offer: SupplyOffer] }>()
const { t } = useI18n()
const groups = computed(() => subscriptionSeries(props.offers))
const expanded = ref('')
</script>

<style scoped>
.series-grid { grid-template-columns: minmax(0, 1fr) auto; gap: .5rem 1rem; }
@media (min-width: 768px) {
  .series-grid { grid-template-columns: minmax(0, 2fr) 1fr 1fr 5rem; }
}
</style>
