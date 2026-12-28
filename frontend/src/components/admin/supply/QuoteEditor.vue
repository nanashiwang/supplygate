<template>
  <BaseDialog :show="true" :title="creating ? '新增模型报价' : '编辑报价草稿'" width="wide" @close="emit('close')">
    <form id="quote-form" class="space-y-4 text-sm" @submit.prevent="submit">
      <div class="grid gap-4 sm:grid-cols-2">
        <label>接入模式
          <select v-model="row.mode" class="input mt-1" @change="resetEndpoint">
            <option value="api">官方 API Key</option>
            <option value="subscription">订阅账号</option>
          </select>
        </label>
        <label v-if="row.mode === 'subscription'">订阅类型
          <input v-model.trim="row.channel" list="subscription-types" maxlength="64" class="input mt-1"
            :placeholder="series.length ? '选择已有类型或输入新类型' : '输入订阅类型'" required>
          <datalist id="subscription-types"><option v-for="s in series" :key="s.name" :value="s.name" /></datalist>
        </label>
        <label v-else>API 渠道
          <input v-model.trim="row.channel" maxlength="64" class="input mt-1" placeholder="用户选择的渠道名称" required>
        </label>
        <label>模型 ID
          <input v-model.trim="row.model" class="input mt-1 font-mono" maxlength="100" placeholder="填写调用时的完整型号" :required="row.enabled">
        </label>
        <p v-if="inherited" class="workspace-caption self-center">
          沿用 {{ row.channel }} 统一比例 {{ subscriptionPercent(inherited) }}，可在订阅类型旁编辑。
        </p>
        <label v-else>结算比例（%）
          <input v-model.number="percent" type="number" min="0.01" max="100" step="0.01" class="input mt-1" placeholder="例如 30" :required="row.enabled">
        </label>
      </div>
      <div v-if="row.family || row.reference_cny !== undefined || discount" class="space-y-1 rounded-lg bg-gray-50 p-3 text-xs leading-5 dark:bg-dark-800">
        <p v-if="row.reference_cny !== undefined" class="workspace-caption">
          表内参考价 · {{ row.family }} 每消耗 1 {{ row.reference_unit === 'CNY' ? '元人民币' : '美元' }}，报价 {{ row.reference_cny }} 元人民币
        </p>
        <p v-if="discount" class="font-medium text-primary-700 dark:text-primary-300">每消耗 $1.00，结算 {{ priceUSD(discount) }}</p>
        <p v-else>请核对美元结算比例，人民币参考价不会自动折算。</p>
      </div>
      <label class="block">适用条件
        <input v-model.trim="row.condition" maxlength="160" class="input mt-1" placeholder="选填，有条件的账号会进入候选池，等待人工核对">
      </label>
      <label class="block">调用接口
        <select v-model="endpoint" class="input mt-1" :required="row.enabled" @change="selectEndpoint">
          <option value="">待确认</option>
          <option v-if="row.mode === 'subscription'" value="gemini_oauth" :disabled="!catalog.gemini_ready">
            Gemini · Google One / Code Assist 授权{{ catalog.gemini_ready ? '' : '（未配置）' }}
          </option>
          <option v-if="row.mode === 'subscription'" value="project" :disabled="!catalog.project_ready">
            Google Cloud 项目授权{{ catalog.project_ready ? '' : '（未配置）' }}
          </option>
          <option v-if="row.mode === 'subscription'" value="refresh_token" :disabled="!catalog.antigravity_ready">
            Antigravity · Google OAuth / Refresh Token{{ catalog.antigravity_ready ? '' : '（未配置）' }}
          </option>
          <option v-for="(ep, i) in catalog.endpoints" :key="i" :value="String(i)"
            :disabled="row.mode === 'subscription' && ep.platform === 'gemini'" :hidden="row.mode === 'subscription' && ep.platform === 'gemini'">
            {{ row.mode === 'api' ? 'API Key' : '订阅专用凭证' }} · {{ ep.platform }} · {{ formatSupplyEndpointLabel(ep) }}
          </option>
        </select>
      </label>
      <p v-if="!endpoint" class="workspace-caption">请核实服务方与接口地址。自定义渠道需先在服务器配置允许使用的地址。</p>
      <label v-if="endpoint && peers > 0" class="flex items-center gap-2">
        <input v-model="applyEndpoint" type="checkbox" class="rounded">
        将接口同步至同一{{ row.mode === 'api' ? '渠道' : '订阅类型' }}下另外 {{ peers }} 个未指定接口的草稿
      </label>
      <div class="rounded-lg border border-gray-200 p-3 dark:border-dark-700">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <div>
            <h4 class="font-medium">官方美元基价</h4>
            <p v-if="!manual" class="workspace-caption mt-1">
              {{ row.model === quote.model && quote.base && !quote.manual ? flowPrice(quote) + baseUnit : '保存草稿后按模型 ID 精确匹配' }}
            </p>
          </div>
          <label class="flex items-center gap-2"><input v-model="manual" type="checkbox" class="rounded">手动填写</label>
        </div>
        <template v-if="manual">
          <select v-model="unit" class="input my-3" aria-label="官方价格单位">
            <option value="tokens">美元 / 百万 Token</option>
            <option value="per_request">美元 / 次</option>
            <option value="per_image">美元 / 张</option>
          </select>
          <div v-if="unit === 'tokens'" class="grid grid-cols-2 gap-3 sm:grid-cols-3">
            <label v-for="field in fields" :key="field.key" class="text-xs">{{ field.name }}
              <input v-model.number="base[field.key]" type="number" min="0" max="10000000" step="any" class="input mt-1" placeholder="0">
            </label>
          </div>
          <input v-else v-model.number="base[unit]" type="number" min="0.0000000001" step="any" class="input" placeholder="官方美元单价" required>
          <p v-if="unit === 'tokens'" class="workspace-caption mt-2">请核对缓存等费用，未填写项按 0 计。图片输出留空时按普通输出价计算。</p>
        </template>
      </div>
      <label class="flex items-center gap-2"><input v-model="row.enabled" type="checkbox" class="rounded">下次发布时启用</label>
      <p v-if="error" role="alert" class="text-rose-600">{{ error }}</p>
    </form>
    <template #footer>
      <div class="flex w-full flex-wrap items-center justify-between gap-2">
        <button v-if="!creating" type="button" class="text-sm text-rose-600" @click="remove">删除草稿行</button>
        <div class="ml-auto flex gap-2">
          <button class="btn btn-secondary" @click="emit('close')">取消</button>
          <button class="btn btn-primary" form="quote-form" type="submit">应用到草稿</button>
        </div>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { subscriptionPercent, subscriptionSeries } from '@/utils/subscriptionPricing'
import { formatSupplyEndpointLabel } from '@/utils/supplyAzure'
import { flowPrice, priceUSD, type SupplyBase, type SupplyCatalog, type SupplyProtocol, type SupplyQuote } from '@/api/supplyCatalog'

const props = defineProps<{ quote: SupplyQuote; catalog: SupplyCatalog; creating: boolean }>()
const emit = defineEmits<{ close: []; save: [quote: SupplyQuote, applyEndpoint: boolean]; remove: [] }>()
const row = ref({ ...props.quote })
const error = ref('')
const percent = ref<number | string>(props.quote.discount ? Number((props.quote.discount * 100).toFixed(2)) : '')
const series = computed(() => subscriptionSeries(props.catalog.draft))
const inherited = computed(() => row.value.mode === 'subscription'
  ? series.value.find(s => s.name === row.value.channel)?.discount : null)
const discount = computed(() => inherited.value || Math.round(Number(percent.value) * 100) / 10000)
const applyEndpoint = ref(false)
const peers = computed(() => props.catalog.draft.filter(q => q !== props.quote && q.mode === row.value.mode && q.channel === row.value.channel && !q.base_url).length)
const endpoint = ref(selectedEndpoint())
const manual = ref(!!row.value.manual)
const base = ref<SupplyBase>({ input: 0, output: 0, cache_read: 0, cache_write: 0, ...row.value.manual })
const unit = ref<'tokens' | 'per_image' | 'per_request'>(base.value.per_request ? 'per_request' : base.value.per_image ? 'per_image' : 'tokens')
const baseUnit = computed(() => props.quote.base?.per_request || props.quote.base?.per_image ? '' : ' · 输入 / 输出，每百万 Token')
const fields = [
  { key: 'input', name: '输入' }, { key: 'output', name: '输出' }, { key: 'cache_read', name: '缓存读取' },
  { key: 'cache_write', name: '缓存写入' }, { key: 'cache_hour', name: '1 小时缓存写入' }, { key: 'image_output', name: '图片输出' }
] as const

function selectedEndpoint() {
  if (row.value.auth === 'gemini_oauth') return 'gemini_oauth'
  if (row.value.auth === 'project') return 'project'
  if (row.value.auth === 'refresh_token') return 'refresh_token'
  const i = props.catalog.endpoints.findIndex(ep => ep.platform === row.value.platform && ep.base_url === row.value.base_url)
  return i < 0 ? '' : String(i)
}
function resetEndpoint() {
  row.value.channel = ''
  delete row.value.family
  delete row.value.condition
  delete row.value.reference_cny
  delete row.value.reference_unit
  percent.value = ''
  endpoint.value = ''
  selectEndpoint()
}
function selectEndpoint() {
  if (endpoint.value === 'gemini_oauth') {
    Object.assign(row.value, { auth: 'gemini_oauth', platform: 'gemini', base_url: 'https://cloudcode-pa.googleapis.com' })
    applyEndpoint.value = false
    return
  }
  const project = endpoint.value === 'project'
  const antigravity = endpoint.value === 'refresh_token'
  const ep = endpoint.value === '' || project || antigravity ? undefined : props.catalog.endpoints[Number(endpoint.value)]
  row.value.auth = project ? 'project' : antigravity ? 'refresh_token' : 'key'
  row.value.platform = project ? 'gemini' : antigravity ? 'antigravity' : (ep?.platform as SupplyProtocol) || ''
  row.value.base_url = project ? 'https://generativelanguage.googleapis.com' : antigravity ? 'https://cloudcode-pa.googleapis.com' : ep?.base_url || ''
  applyEndpoint.value = false
}
function remove() {
  if (window.confirm('从草稿删除本行？当前生效价会保留至下次发布。')) emit('remove')
}
function submit() {
  error.value = ''
  const q = { ...row.value, discount: discount.value || null }
  if (!q.channel || (q.model && !/^[a-zA-Z0-9][a-zA-Z0-9._:-]{0,99}$/.test(q.model))) {
    error.value = '请填写订阅类型或 API 渠道及具体型号，不支持通配符。'
    return
  }
  if (manual.value) {
    const p: SupplyBase = { input: 0, output: 0, cache_read: 0, cache_write: 0 }
    if (unit.value === 'tokens') {
      for (const f of fields) p[f.key] = Number(base.value[f.key]) || 0
      if (!p.input && !p.output && !p.image_output) {
        error.value = '请至少填写一项大于零的输入或输出单价。'
        return
      }
    } else p[unit.value] = Number(base.value[unit.value])
    q.manual = p
  } else delete q.manual
  if (q.model !== props.quote.model || q.manual || props.quote.manual) q.base = q.manual
  delete q.issue
  emit('save', q, applyEndpoint.value)
}
</script>
