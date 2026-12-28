<template>
  <section aria-label="定价设置" class="min-w-0 space-y-5">
    <div class="workspace-heading" data-tour="supply-pricing">
      <div>
        <h1>定价设置</h1>
        <p class="mt-1">官方美元消耗 × 结算比例，发布后仅影响新请求。</p>
      </div>
      <div v-if="catalog" class="workspace-tools">
        <button class="btn btn-secondary btn-sm" :disabled="busy" @click="load"><RefreshCw :size="15" />刷新</button>
        <input ref="file" type="file" accept=".xlsx" class="hidden" @change="readWorkbook">
        <button class="btn btn-secondary btn-sm" :disabled="busy" @click="file?.click()"><FileUp :size="15" />导入 Excel</button>
        <button class="btn btn-primary btn-sm" :disabled="busy" @click="edit()"><Plus :size="15" />新增报价</button>
      </div>
    </div>
    <div class="workspace-panel min-w-0 space-y-4">
      <p v-if="error" role="alert" class="rounded-lg bg-rose-50 px-3 py-2 text-sm text-rose-700 dark:bg-rose-900/20 dark:text-rose-300">
        {{ error }} <button v-if="!catalog" class="underline" @click="load">重新加载</button>
      </p>
      <p v-if="notice" role="status" class="workspace-description">{{ notice }}</p>
      <div v-if="busy && !catalog" class="flex justify-center py-12"><LoadingSpinner /></div>
      <template v-if="catalog">
        <div class="workspace-tools justify-between">
          <div class="segment-group" role="group" aria-label="报价版本">
            <button :aria-pressed="live" @click="live = true">当前生效 {{ displayCount(catalog.live) }}</button>
            <button :aria-pressed="!live" @click="live = false">报价草稿 {{ displayCount(catalog.draft) }}</button>
          </div>
          <div class="workspace-tools">
            <span v-if="dirty" class="text-xs text-amber-600">有未保存的修改</span>
            <button v-else-if="live && changes.length" class="pending-pill" @click="live = false">
              草稿中有 {{ changes.length }} 项待发布变更
            </button>
            <span v-else-if="live && catalog.published_at" class="workspace-caption">最近发布于 {{ new Date(catalog.published_at).toLocaleString() }}</span>
            <template v-if="!live">
              <button class="btn btn-sm" :class="dirty ? 'btn-primary' : 'btn-secondary'" :disabled="busy || !dirty" @click="save">保存草稿</button>
              <button class="btn btn-primary btn-sm" :disabled="busy || dirty || !canPublish" @click="publishing = true">发布报价</button>
            </template>
          </div>
        </div>
        <div class="workspace-tools">
          <div class="segment-group" role="group" aria-label="接入方式">
            <button :aria-pressed="!mode" @click="mode = ''">全部</button>
            <button :aria-pressed="mode === 'subscription'" @click="mode = 'subscription'">订阅账号 {{ series.length }}</button>
            <button :aria-pressed="mode === 'api'" @click="mode = 'api'">官方 API Key {{ apiCount }}</button>
          </div>
          <select v-if="mode !== 'subscription'" v-model="channel" class="input w-48" aria-label="筛选渠道">
            <option value="">全部渠道</option><option v-for="name in channels" :key="name">{{ name }}</option>
          </select>
          <select v-if="!live" v-model="state" class="input w-36" aria-label="报价状态">
            <option value="">全部状态</option><option value="checked">已勾选</option><option value="incomplete">待补充</option><option value="ready">可启用</option>
          </select>
          <input v-model.trim="search" type="search" class="input min-w-0 flex-1 basis-44" aria-label="搜索报价" :placeholder="mode === 'subscription' ? '搜索订阅类型或型号' : '搜索类型、渠道、模型或条件'">
        </div>
        <div v-if="unpricedShortcuts.length" role="status" class="unpriced-banner">
          <div class="flex min-w-0 items-start gap-2.5">
            <AlertCircle :size="17" class="mt-0.5 shrink-0 text-amber-600 dark:text-amber-400" />
            <div class="min-w-0 text-sm">
              <p class="font-medium text-amber-900 dark:text-amber-200">
                有 {{ unpricedShortcuts.length }} 个订阅类型待定价，前台「接入与报价」暂不展示
              </p>
              <p class="mt-0.5 text-xs text-amber-800/80 dark:text-amber-300/80">
                {{ unpricedShortcuts.map(g => g.name + '（' + g.models.length + ' 个型号）').join(' · ') }} — 填好比例、保存草稿并发布后即对用户可见。
              </p>
            </div>
          </div>
          <div class="flex flex-wrap gap-2">
            <button v-for="group in unpricedShortcuts" :key="group.name" class="btn btn-secondary btn-sm"
              :disabled="busy" @click="editRate(group.models)">设置 {{ group.name }} 订阅价格</button>
          </div>
        </div>
        <div v-if="unpricedApiShortcuts.length" role="status" class="unpriced-banner">
          <div class="flex min-w-0 items-start gap-2.5">
            <AlertCircle :size="17" class="mt-0.5 shrink-0 text-amber-600 dark:text-amber-400" />
            <div class="min-w-0 text-sm">
              <p class="font-medium text-amber-900 dark:text-amber-200">
                有 {{ unpricedApiShortcuts.length }} 个 API 渠道待定价，前台「供货」暂不展示
              </p>
              <p class="mt-0.5 text-xs text-amber-800/80 dark:text-amber-300/80">
                {{ unpricedApiShortcuts.map(g => g.name + '（' + g.models.length + ' 个型号）').join(' · ') }} — 统一填写比例、保存草稿并发布后即可接收供货。
              </p>
            </div>
          </div>
          <div class="flex flex-wrap gap-2">
            <button v-for="group in unpricedApiShortcuts" :key="group.name" class="btn btn-secondary btn-sm"
              :disabled="busy" @click="editApiChannelRate(group.models)">设置 {{ group.name }} 渠道价格</button>
          </div>
        </div>
        <div v-if="!live && (dirty || canPublish)" role="status" class="publish-guide" :class="dirty ? 'publish-guide-save' : 'publish-guide-ready'">
          <span v-if="dirty">步骤 1 / 2 · 修改暂存于浏览器，请先点击「保存草稿」，核对后再点击「发布报价」上线。</span>
          <span v-else>步骤 2 / 2 · 草稿已保存，共有 {{ changes.length }} 项变更尚未上线 — 点击「发布报价」确认后才会在前台生效。</span>
        </div>
        <div v-if="!live" class="workspace-tools text-xs">
          <span class="workspace-caption">已勾选 {{ enabled.length }} 条型号明细 · 待补充 {{ unresolved }} 条</span>
          <span v-if="invalidEnabled" class="text-amber-600">已勾选 {{ invalidEnabled }} 条待补充报价，请核对</span>
          <button v-if="visible.length" :disabled="busy || !availableOnPage.length" class="text-primary-600 disabled:text-gray-400 dark:text-primary-400" @click="togglePage(true)">
            勾选本页可启用 API（{{ availableOnPage.length }}）
          </button>
          <button v-if="visible.some(({ q }) => q.enabled)" class="text-gray-500 hover:underline" :disabled="busy" @click="togglePage(false)">取消本页 API 勾选</button>
        </div>
        <div v-if="visibleSeries.length" class="overflow-x-auto">
          <table class="w-full text-left text-sm" aria-label="订阅账号">
            <thead class="whitespace-nowrap text-xs font-medium text-gray-500 dark:text-dark-400">
              <tr><th>订阅类型</th><th>结算比例</th><th>每消耗 $1</th><th>适用型号</th><th class="text-right">操作</th></tr>
            </thead>
            <tbody class="divide-y divide-gray-100 dark:divide-dark-700">
              <tr v-for="group in visibleSeries" :key="group.name">
                <td class="channel font-medium">{{ group.name }}</td>
                <td class="font-semibold tabular-nums" data-label="结算比例">
                  {{ group.discount ? subscriptionPercent(group.discount) : group.unpriced ? '待定价' : '待统一' }}
                </td>
                <td class="tabular-nums" data-label="每消耗 $1">{{ group.discount ? priceUSD(group.discount) : '—' }}</td>
                <td class="model">
                  <details>
                    <summary class="cursor-pointer text-xs">
                      {{ group.models.length }} 个型号
                      <template v-if="!live"> · {{ group.models.filter(q => q.enabled).length }} 个已勾选</template>
                    </summary>
                    <div v-for="(q, i) in group.models" :key="i" class="mt-3 flex flex-wrap items-center gap-2 text-xs">
                      <input v-if="!live" type="checkbox" class="rounded" :aria-label="'启用 ' + q.channel + ' ' + q.model"
                        :checked="q.enabled" :disabled="busy || (!q.enabled && !!issue(q))" @change="toggle(q)">
                      <div class="min-w-0 flex-1">
                        <span class="break-all font-mono">{{ q.model || '待指定' }}</span>
                        <p v-if="q.condition">{{ q.condition }}</p>
                        <p v-if="issue(q)" class="text-amber-600">{{ issue(q) }}</p>
                        <p v-else class="workspace-caption">{{ flowPrice(q) }}{{ q.base?.per_request || q.base?.per_image ? '' : ' · 输入 / 输出，每百万 Token' }}</p>
                      </div>
                      <button class="text-primary-600 hover:underline" :disabled="busy" @click="live ? editLive(q) : edit(rows.indexOf(q))">编辑型号</button>
                      <button v-if="!live" class="text-gray-500 hover:underline" :disabled="busy" @click="edit(rows.indexOf(q), true)">复制</button>
                    </div>
                  </details>
                </td>
                <td class="actions live-actions whitespace-nowrap text-right">
                  <button class="text-primary-600 hover:underline dark:text-primary-400" :disabled="busy" @click="editRate(group.models)">
                    {{ live && group.models.some(q => pendingKeys.has(key(q))) ? '编辑草稿' : '编辑' }}
                  </button>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <div v-if="filtered.length" class="overflow-x-auto">
          <table class="w-full text-left text-sm" aria-label="官方 API Key">
            <thead class="whitespace-nowrap text-xs font-medium text-gray-500 dark:text-dark-400">
              <tr>
                <th v-if="!live">启用</th><th>渠道</th><th>模型 / 条件</th><th>结算比例</th>
                <th>官方美元基价 <span class="block font-normal">输入 / 输出，每百万 Token</span></th>
                <th v-if="!live">表内参考价</th><th v-if="!live">核对状态</th><th v-else class="target">调用接口</th>
                <th class="text-right">操作</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-gray-100 dark:divide-dark-700">
              <tr v-for="{ q, index } in visible" :key="index">
                <td v-if="!live" class="check">
                  <input type="checkbox" class="rounded" :aria-label="'启用 ' + q.channel + ' ' + q.model" :checked="q.enabled"
                    :disabled="busy || (!q.enabled && !!issue(q))" @change="toggle(q)">
                </td>
                <td class="channel min-w-32">
                  <div class="font-medium">{{ q.channel }}</div>
                  <small class="workspace-caption">官方 API Key</small>
                </td>
                <td class="model min-w-44 max-w-xs break-words">
                  <span :class="{ 'font-mono text-xs': q.model }">{{ q.model || q.family || '待指定' }}</span>
                  <small v-if="q.condition" class="workspace-caption block">{{ q.condition }}</small>
                </td>
                <td class="ratio whitespace-nowrap tabular-nums" data-label="结算比例">
                  <b class="font-semibold">{{ formatPercent(q.discount) }}</b>
                  <small v-if="q.discount" class="workspace-caption block">{{ priceUSD(q.discount) }} / $1</small>
                </td>
                <td class="base whitespace-nowrap tabular-nums" data-label="官方美元基价">
                  {{ flowPrice(q) || '—' }}
                  <small v-if="q.manual" class="workspace-caption block">手动基价</small>
                </td>
                <td v-if="!live" class="reference whitespace-nowrap tabular-nums" data-label="表内参考价">
                  <template v-if="q.reference_cny !== undefined">¥{{ q.reference_cny }} / {{ q.reference_unit === 'CNY' ? '¥1' : '$1' }}</template><span v-else>—</span>
                </td>
                <td v-if="!live" class="status min-w-28 text-xs" :class="issue(q) ? 'text-amber-600 dark:text-amber-400' : 'text-emerald-600 dark:text-emerald-400'">
                  {{ issue(q) || (q.enabled ? '已勾选' : '可启用') }}
                </td>
                <td v-else class="target max-w-52 break-all text-xs">
                  <span v-if="isAzureEndpointTemplate(q.base_url)" class="block font-medium text-sky-700 dark:text-sky-300">Azure 自定义资源地址</span>
                  <span>{{ q.base_url }}</span>
                </td>
                <td class="actions whitespace-nowrap text-right" :class="{ 'live-actions': live }">
                  <button v-if="live" class="text-primary-600 hover:underline dark:text-primary-400" :disabled="busy" @click="editLive(q)">
                    {{ pendingKeys.has(key(q)) ? '编辑草稿' : '编辑' }}
                  </button>
                  <template v-else>
                    <button class="text-primary-600 hover:underline dark:text-primary-400" :disabled="busy" @click="edit(index)">编辑</button>
                    <button class="ml-3 text-gray-500 hover:underline dark:text-dark-300" :disabled="busy" @click="edit(index, true)">复制</button>
                  </template>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <p v-if="!filtered.length && !visibleSeries.length && !unpricedShortcuts.length && !unpricedApiShortcuts.length" class="workspace-caption py-8 text-center">
          {{ rows.length ? '没有符合筛选条件的报价' : live ? '暂无已发布报价' : '新增订阅报价，或导入 API 模型报价' }}
        </p>
        <Pagination v-if="filtered.length > size" v-model:page="page" :page-size="size" :total="filtered.length" :show-page-size-selector="false" />
      </template>
    </div>
    <SubscriptionRateDialog v-if="rateEdit" :models="rateEdit.models" :restoring="rateEdit.restoring" :eligible-count="rateEdit.eligible.length"
      @close="rateEdit = undefined" @save="applyRate" />
    <QuoteEditor v-if="editing && catalog" :catalog="catalog" :quote="editing.quote" :creating="editing.index < 0"
      @close="editing = undefined" @save="apply" @remove="remove" />
    <BaseDialog :show="!!pending" title="导入报价草稿" width="narrow" @close="pending = undefined">
      <div v-if="pending" class="space-y-3 text-sm">
        <p>将添加 {{ pending.rows.length }} 条 API 模型报价。跳过 {{ pending.skipped }} 条已有报价。</p>
        <p class="workspace-description">只读取「模型报价」表，人民币价格只供核对。新报价均未勾选。订阅账号请按类型单独定价。</p>
      </div>
      <template #footer>
        <button class="btn btn-secondary" @click="pending = undefined">取消</button>
        <button class="btn btn-primary" :disabled="!pending?.rows.length" @click="importRows">加入草稿</button>
      </template>
    </BaseDialog>
    <BaseDialog :show="publishing" title="确认发布美元报价" @close="publishing = false">
      <div class="space-y-3 text-sm">
        <p>本次发布所有勾选的订阅和 API 报价，共 {{ enabled.length }} 条型号明细，新增 {{ added }} 条，更新 {{ modified }} 条，下架 {{ removed }} 条。</p>
        <p>未勾选的行将保留在草稿中。下架的模型停止接受新调用，已接单的请求和历史账单保留原价。</p>
        <p v-if="!enabled.length" class="font-medium text-rose-600">发布后将下架所有报价。</p>
        <div class="max-h-60 space-y-2 overflow-auto text-xs">
          <div v-for="item in changes" :key="item.key" class="flex items-center justify-between gap-3">
            <span class="break-all">{{ item.name }}</span><span class="shrink-0">{{ item.label }}</span>
          </div>
        </div>
      </div>
      <template #footer>
        <button class="btn btn-secondary" @click="publishing = false">取消</button>
        <button class="btn btn-primary" :disabled="busy || !canPublish || dirty" @click="publish">确认发布</button>
      </template>
    </BaseDialog>
  </section>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { onBeforeRouteLeave } from 'vue-router'
import { AlertCircle, FileUp, Plus, RefreshCw } from '@lucide/vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Pagination from '@/components/common/Pagination.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import { flowPrice, formatPercent, priceUSD, supplyCatalogAPI, type SupplyCatalog, type SupplyMode, type SupplyQuote } from '@/api/supplyCatalog'
import { additions, parseSupplyWorkbook } from '@/utils/supplyWorkbook'
import { subscriptionPercent, subscriptionSeries } from '@/utils/subscriptionPricing'
import { isAzureEndpointTemplate } from '@/utils/supplyAzure'
import SubscriptionRateDialog from './SubscriptionRateDialog.vue'
import QuoteEditor from './QuoteEditor.vue'

const catalog = ref<SupplyCatalog>()
const dirty = ref(false)
const live = ref(false)
const busy = ref(false)
const error = ref('')
const notice = ref('')
const file = ref<HTMLInputElement>()
const pending = ref<{ rows: SupplyQuote[]; skipped: number }>()
const editing = ref<{ index: number; quote: SupplyQuote }>()
const rateEdit = ref<{ models: SupplyQuote[]; restoring: boolean; eligible: SupplyQuote[] }>()
const publishing = ref(false)
const mode = ref<SupplyMode | ''>('')
const channel = ref('')
const state = ref('')
const search = ref('')
const page = ref(1)
const size = 20
const rows = computed(() => (live.value ? catalog.value?.live : catalog.value?.draft) || [])
function displayCount(quotes: SupplyQuote[]) {
  return subscriptionSeries(quotes).length + quotes.filter(q => q.mode === 'api').length
}
const series = computed(() => subscriptionSeries(rows.value))
const apiCount = computed(() => rows.value.filter(q => q.mode === 'api').length)
const channels = computed(() => mode.value === 'subscription' ? [] : Array.from(new Set(rows.value.filter(q => q.mode === 'api').map(q => q.channel))))
const enabled = computed(() => catalog.value?.draft.filter(q => q.enabled) || [])
const unresolved = computed(() => catalog.value?.draft.filter(q => issue(q)).length || 0)
const invalidEnabled = computed(() => enabled.value.filter(q => issue(q)).length)
function matches(q: SupplyQuote) {
  if (mode.value && mode.value !== q.mode || channel.value && (q.mode !== 'api' || channel.value !== q.channel)) return false
  if (state.value === 'checked' && !q.enabled || state.value === 'incomplete' && !issue(q) || state.value === 'ready' && (q.enabled || issue(q))) return false
  return [q.channel, q.model, q.family, q.condition].join(' ').toLowerCase().includes(search.value.toLowerCase())
}
// A search hit selects the entire series. Filters must never narrow a rate edit.
const visibleSeries = computed(() => series.value.filter(group => group.models.some(matches)))
// Keep drafts separate from live prices and offer a shortcut only for new types.
const unpricedSeries = computed(() => {
  const published = new Set(subscriptionSeries(catalog.value?.live || []).map(group => group.name.toLowerCase()))
  return subscriptionSeries(catalog.value?.draft || []).filter(group => group.unpriced && !published.has(group.name.toLowerCase()))
})
const unpricedShortcuts = computed(() => live.value ? unpricedSeries.value.filter(group => group.models.some(matches)) : [])
const unpricedApiChannels = computed(() => {
  const published = new Set((catalog.value?.live || []).filter(q => q.mode === 'api').map(q => q.channel.trim().toLowerCase()))
  const groups = new Map<string, SupplyQuote[]>()
  for (const q of catalog.value?.draft || []) {
    if (q.mode !== 'api' || !q.channel.trim()) continue
    const list = groups.get(q.channel) || []
    list.push(q)
    groups.set(q.channel, list)
  }
  return Array.from(groups.entries())
    .filter(([name, list]) => !published.has(name.trim().toLowerCase()) && list.every(q => !q.discount && !q.enabled))
    .map(([name, models]) => ({ name, models }))
})
const unpricedApiShortcuts = computed(() => unpricedApiChannels.value.filter(group => group.models.some(matches)))
const filtered = computed(() => rows.value.map((q, index) => ({ q, index })).filter(({ q }) => q.mode === 'api' && matches(q)))
const visible = computed(() => filtered.value.slice((page.value - 1) * size, page.value * size))
const availableOnPage = computed(() => visible.value.filter(({ q }) => !q.enabled && !issue(q)))
function togglePage(enable: boolean) {
  const rows = enable ? availableOnPage.value : visible.value
  for (const { q } of rows) q.enabled = enable
  markDirty()
}
const key = (q: SupplyQuote) => JSON.stringify([q.mode, q.channel.trim().toLowerCase(), q.model.trim().toLowerCase()])
const changes = computed(() => {
  const oldRows = new Map((catalog.value?.live || []).map(q => [key(q), q]))
  const newRows = new Map(enabled.value.map(q => [key(q), q]))
  const compare = (q: SupplyQuote) => JSON.stringify([q.channel, q.model, q.discount, q.condition, q.platform, q.auth, q.base_url, q.base])
  return Array.from(new Set([...oldRows.keys(), ...newRows.keys()])).flatMap(k => {
    const old = oldRows.get(k)
    const next = newRows.get(k)
    const q = next || old
    if (!q || (old && next && compare(old) === compare(next))) return []
    const type = !old ? 'add' : !next ? 'remove' : 'change'
    return [{
      type, key: k, name: [q.mode === 'subscription' ? '订阅' : 'API', q.channel, q.model].join(' · '),
      label: !old ? '新增 ' + formatPercent(q.discount) : !next ? '下架' :
        old.discount !== next.discount ? formatPercent(old.discount) + ' → ' + formatPercent(next.discount) : '更新基价或条件'
    }]
  })
})
const pendingKeys = computed(() => new Set(changes.value.map(c => c.key)))
const added = computed(() => changes.value.filter(c => c.type === 'add').length)
const modified = computed(() => changes.value.filter(c => c.type === 'change').length)
const removed = computed(() => changes.value.filter(c => c.type === 'remove').length)
const canPublish = computed(() => !invalidEnabled.value && changes.value.length > 0)
watch([mode, channel, search, state, live], () => { page.value = 1 }, { flush: 'sync' })
watch([live, mode], () => {
  state.value = ''
  if (!channels.value.includes(channel.value)) channel.value = ''
}, { flush: 'sync' })
watch(filtered, list => { page.value = Math.max(1, Math.min(page.value, Math.ceil(list.length / size))) })

function issue(q: SupplyQuote) {
  if (q.issue) return q.issue
  if (!q.model) return '待指定模型'
  if (!q.discount) return '待核对比例'
  if (!q.base_url) return '待选择接口'
  if (!q.manual && !q.base) return '待匹配基价'
  return ''
}
function markDirty() {
  error.value = notice.value = ''
  dirty.value = true
}
function toggle(q: SupplyQuote) {
  q.enabled = !q.enabled
  markDirty()
}
function edit(index = -1, copy = false) {
  const q = catalog.value?.draft[index]
  const quote: SupplyQuote = q || { mode: mode.value || 'api', channel: channel.value, platform: '', auth: 'key', model: '', base_url: '', discount: null, enabled: false }
  editing.value = copy ? { index: -1, quote: { ...quote, model: '', enabled: false, base: undefined, manual: undefined } } : { index, quote }
}
// Published rows omit spreadsheet references and may be in a different order.
function editLive(q: SupplyQuote) {
  if (!catalog.value) return
  const id = key(q)
  const matches = catalog.value.draft.filter(row => key(row) === id)
  const enabledMatches = matches.filter(row => row.enabled)
  const candidates = enabledMatches.length ? enabledMatches : matches
  if (candidates.length > 1) {
    showDraft(candidates[0])
    error.value = '有多条相同型号的草稿，请选择要编辑的行。'
    return
  }
  if (candidates.length) edit(catalog.value.draft.indexOf(candidates[0]))
  else editing.value = { index: -1, quote: { ...q } }
}

function showDraft(q: SupplyQuote) {
  live.value = false
  if (mode.value && mode.value !== q.mode) mode.value = q.mode
  if (q.mode === 'subscription' || channel.value !== q.channel) channel.value = ''
  if (!matches(q)) state.value = search.value = ''
  const position = filtered.value.findIndex(row => row.q === q)
  page.value = Math.floor(Math.max(0, position) / size) + 1
}

function editRate(models: SupplyQuote[]) {
  const book = catalog.value
  if (!book) return
  const draft = book.draft.filter(q => q.mode === 'subscription' && q.channel === models[0].channel)
  const duplicate = new Set(draft.map(key)).size !== draft.length
  if (live.value && duplicate) {
    showDraft(draft[0])
    error.value = '同一订阅类型的同一型号有多条草稿，请先核对。'
    return
  }
  const firstRate = !duplicate && draft.every(q => !q.enabled) && unpricedSeries.value.some(group => group.name === models[0].channel)
  const eligible = firstRate ? draft.filter(q => q.model && (q.manual || q.base) && q.base_url &&
    (q.auth === 'gemini_oauth' ? !!book.gemini_ready : q.auth === 'project' ? book.project_ready : q.auth === 'refresh_token' ? !!book.antigravity_ready : book.endpoints.some(ep => ep.platform === q.platform && ep.base_url === q.base_url))) : []
  rateEdit.value = { models: draft.length ? draft : models, restoring: !draft.length, eligible }
}

function editApiChannelRate(models: SupplyQuote[]) {
  const book = catalog.value
  if (!book) return
  const draft = book.draft.filter(q => q.mode === 'api' && q.channel === models[0].channel)
  const eligible = draft.filter(q => q.model && (q.manual || q.base) && q.base_url &&
    book.endpoints.some(ep => ep.platform === q.platform && ep.base_url === q.base_url))
  rateEdit.value = { models: draft.length ? draft : models, restoring: !draft.length, eligible }
}

function applyRate(discount: number, selectEligible: boolean) {
  if (!catalog.value || !rateEdit.value) return
  const { models, restoring, eligible } = rateEdit.value
  // Never mutate live rows, including when restoring a removed series.
  if (restoring) {
    catalog.value.draft.unshift(...models.map(q => ({ ...q, discount })))
  } else {
    for (const q of models) {
      if (!q.discount) delete q.issue
      q.discount = discount
    }
    if (selectEligible) {
      for (const q of eligible) q.enabled = true
    }
  }
  rateEdit.value = undefined
  markDirty()
  showDraft(restoring ? catalog.value.draft[0] : models[0])
  notice.value = '已更新 ' + models[0].channel + ' 的 ' + models.length + ' 个型号，请保存并核对后发布。'
}

function apply(q: SupplyQuote, sync: boolean) {
  if (!catalog.value || !editing.value) return
  const { index } = editing.value
  if (index === -1) catalog.value.draft.unshift(q)
  else catalog.value.draft[index] = q
  if (sync && q.base_url) {
    for (const peer of catalog.value.draft) {
      if (peer.mode === q.mode && peer.channel === q.channel && !peer.base_url) {
        Object.assign(peer, { auth: q.auth, platform: q.platform, base_url: q.base_url, issue: undefined })
      }
    }
  }
  editing.value = undefined
  markDirty()
  showDraft(catalog.value.draft[index < 0 ? 0 : index])
  notice.value = '已应用到草稿，请保存并核对后发布。'
}
function remove() {
  if (!catalog.value || !editing.value || editing.value.index < 0) return
  catalog.value.draft.splice(editing.value.index, 1)
  live.value = false
  editing.value = undefined
  markDirty()
}
async function readWorkbook() {
  const picked = file.value?.files?.[0]
  if (file.value) file.value.value = ''
  if (!picked || !catalog.value) return
  busy.value = true
  error.value = notice.value = ''
  try {
    if (!/\.xlsx$/i.test(picked.name) || picked.size > 4 * 1024 * 1024) throw new Error('请选择 4 MB 以内的 .xlsx 文件')
    const incoming = await parseSupplyWorkbook(await picked.arrayBuffer())
    const rows = additions(catalog.value.draft, incoming)
    if (rows.length + catalog.value.draft.length > 2000) throw new Error('导入后超过 2000 条，请先清理旧草稿')
    pending.value = { rows, skipped: incoming.length - rows.length }
  } catch (e) {
    error.value = e instanceof Error ? e.message : '无法读取工作簿，请检查文件格式'
  } finally { busy.value = false }
}
function importRows() {
  if (!pending.value || !catalog.value) return
  catalog.value.draft.unshift(...pending.value.rows)
  pending.value = undefined
  live.value = false
  markDirty()
  mode.value = 'api'
  channel.value = state.value = search.value = ''
  page.value = 1
  notice.value = '已加入本页草稿。请保存草稿以匹配美元基价。'
}
async function run(work: () => Promise<SupplyCatalog>, message: string, showPublished = false) {
  if (busy.value) return
  busy.value = true
  notice.value = error.value = ''
  try {
    const firstLoad = !catalog.value
    catalog.value = await work()
    if (firstLoad || showPublished) live.value = catalog.value.live.length > 0
    if (!channels.value.includes(channel.value)) channel.value = ''
    dirty.value = false
    notice.value = message
  } catch (e) {
    error.value = (e as {message?: string})?.message || '报价操作失败，请刷新后再试'
  } finally { busy.value = false }
}
function confirmLeave() {
  return !dirty.value || window.confirm('报价草稿还未保存，确认放弃本次修改？')
}
function load() {
  if (confirmLeave()) void run(supplyCatalogAPI.read, '')
}
function save() {
  const data = catalog.value
  if (data && dirty.value) void run(() => supplyCatalogAPI.save(data.revision, data.draft), '草稿已保存，请核对启用项和美元基价后发布。')
}
function publish() {
  const data = catalog.value
  if (!data || dirty.value || !canPublish.value) return
  publishing.value = false
  void run(() => supplyCatalogAPI.publish(data.revision), '已发布。新请求将按当前生效的报价结算。', true)
}
function warn(event: BeforeUnloadEvent) {
  if (dirty.value) { event.preventDefault(); event.returnValue = '' }
}
onBeforeRouteLeave(confirmLeave)
onMounted(() => { load(); window.addEventListener('beforeunload', warn) })
onBeforeUnmount(() => window.removeEventListener('beforeunload', warn))
</script>

<style scoped>
.segment-group button[aria-pressed=true] { color: var(--ink); font-weight: 600; }
.segment-group button[aria-pressed=false] { color: var(--muted); }
.pending-pill { display: inline-flex; align-items: center; padding: .28rem .7rem; border-radius: 999px; font-size: .78rem; font-weight: 600; background: #fef3c7; color: #92400e; }
.dark .pending-pill { background: #451a03; color: #fcd34d; }
.unpriced-banner { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: .75rem 1rem; padding: .85rem 1rem; border-radius: 12px; border: 1px solid #f59e0b55; background: #fffbeb; }
.dark .unpriced-banner { border-color: #f59e0b44; background: #451a0345; }
.publish-guide { padding: .65rem .9rem; border-radius: 10px; font-size: .8125rem; font-weight: 500; }
.publish-guide-save { background: #fffbeb; border: 1px solid #f59e0b45; color: #92400e; }
.dark .publish-guide-save { background: #451a0340; border-color: #f59e0b40; color: #fcd34d; }
.publish-guide-ready { background: #ecfdf5; border: 1px solid #10b98145; color: #065f46; }
.dark .publish-guide-ready { background: #064e3b40; border-color: #10b98140; color: #6ee7b7; }
td, th { padding: .8rem .7rem; vertical-align: middle; }
th { font-weight: 500; }
tbody tr:hover { background: rgb(127 127 127 / .05); }
@media (max-width: 1199px) {
  .target { display: none; }
  td, th { padding-inline: .45rem; }
}
@media (max-width: 767px) {
  .segment-group > button { padding-inline: .5rem; font-size: .8125rem; }
  table, tbody { display: block; }
  thead { position: absolute; clip-path: inset(50%); width: 1px; height: 1px; overflow: hidden; }
  tbody tr { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: .55rem .75rem; padding: 1rem 0; }
  td { padding: 0; min-width: 0; max-width: none; white-space: normal; overflow-wrap: anywhere; }
  .channel { grid-column: 1 / -1; grid-row: 1; padding-right: 5rem; }
  .check { grid-column: 2; grid-row: 1; justify-self: end; align-self: center; }
  .check input { width: 1.15rem; height: 1.15rem; }
  .model { grid-column: 1 / -1; }
  [data-label]::before { content: attr(data-label); display: block; color: var(--muted); font-size: .75rem; }
  .ratio { text-align: right; grid-column: 2; grid-row: 3; }
  .base { grid-column: 1; grid-row: 3; }
  .reference { font-size: .8rem; }
  .status { text-align: right; align-self: end; }
  .actions { grid-column: 1 / -1; }
  .actions button { padding: .35rem .2rem; }
  .live-actions { grid-column: 2; grid-row: 1; align-self: start; justify-self: end; }
}
</style>
