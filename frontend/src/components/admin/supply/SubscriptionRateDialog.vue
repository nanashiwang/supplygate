<template>
  <BaseDialog :show="true" :title="models[0].channel + (isApiChannel ? ' · 渠道结算比例' : ' · 订阅结算比例')" width="narrow" @close="emit('close')">
    <form id="quote-form" class="space-y-4 text-sm" @submit.prevent="apply">
      <label class="block">结算比例（%）
        <input v-model.number="percent" class="input mt-1" type="number" min="0.01" max="100" step="0.01" required>
      </label>
      <p v-if="discount" class="font-medium text-emerald-700 dark:text-emerald-400">每消耗 $1.00，结算 {{ priceUSD(discount) }}</p>
      <p v-if="isAzureChannel" class="workspace-caption">
        供货方提交时自行填写 Azure 资源地址（Endpoint）与专用 API Key，系统自动使用 api-key 鉴权并按各模型官方美元基价结算。
      </p>
      <p v-else-if="!isApiChannel && models[0].platform === 'openai'" class="workspace-caption">
        仅限获准供平台调度和结算的专用 API 凭证。个人 ChatGPT 登录仅用于身份验证。
      </p>
      <label v-if="eligibleCount" class="flex items-start gap-2">
        <input v-model="selectEligible" type="checkbox" class="mt-0.5 rounded">
        同时勾选已匹配接口和基价的 {{ eligibleCount }} 个型号
      </label>
      <p v-else-if="!initial" class="workspace-caption">当前比例不一致或尚未填写，请为此{{ isApiChannel ? '渠道' : '类型' }}统一设置。</p>
      <p v-if="models.length === 1 && models[0].reference_cny" class="workspace-caption">表内参考价 {{ models[0].reference_cny }} 元人民币</p>
      <p class="workspace-description">
        {{ restoring ? '将恢复至草稿，' : '' }}该比例适用于 {{ models.length }} 个型号，各自的官方基价保持不变。流程：应用到草稿 → 保存草稿 → 发布报价后在前台生效。
      </p>
    </form>
    <template #footer>
      <button class="btn btn-secondary" @click="emit('close')">取消</button>
      <button class="btn btn-primary" form="quote-form" type="submit">应用到草稿</button>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { priceUSD, type SupplyQuote } from '@/api/supplyCatalog'
import { uniformRate } from '@/utils/subscriptionPricing'
import { isAzureEndpointTemplate } from '@/utils/supplyAzure'

const props = defineProps<{ models: SupplyQuote[]; restoring: boolean; eligibleCount: number }>()
const emit = defineEmits<{ close: []; save: [rate: number, selectEligible: boolean] }>()
const isApiChannel = computed(() => props.models[0]?.mode === 'api')
const isAzureChannel = computed(() => isAzureEndpointTemplate(props.models[0]?.base_url))
const initial = uniformRate(props.models)
const selectEligible = ref(props.eligibleCount > 0)
const percent = ref<number | string>(initial ? Number((initial * 100).toFixed(2)) : '')
const discount = computed(() => Math.round(Number(percent.value) * 100) / 10000)
function apply() {
  if (discount.value > 0 && discount.value <= 1) emit('save', discount.value, selectEligible.value)
}
</script>
