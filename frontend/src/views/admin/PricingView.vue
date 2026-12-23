<template>
  <AppLayout>
    <div class="min-w-0 space-y-5">
      <SupplyCatalogEditor />
      <details class="workspace-panel space-y-4" @toggle="openLegacy">
        <summary class="cursor-pointer text-sm text-gray-500">旧版账号定价 · 只用于未绑定渠道的存量账号</summary>
        <div class="flex flex-col gap-3 md:flex-row md:items-center md:justify-between">
          <div>
            <h2 class="text-lg font-medium text-gray-900 dark:text-white">旧版账号单价</h2>
            <p class="mt-1 text-sm text-gray-500 dark:text-dark-400">
              单位为美元 / 百万 Token（USD / 1M Tokens）。支持通用规则和平台规则。精确模型优先，其次匹配最长前缀，同等条件下优先使用指定平台单价。零价和留空项按零计算。未匹配的模型使用标准参考价。
            </p>
          </div>
          <div class="flex flex-wrap gap-2">
            <button type="button" class="btn btn-secondary btn-sm" @click="applyStarterPricing">填入常用模型模板</button>
            <button type="button" class="btn btn-secondary btn-sm" @click="addPricingRow"><Plus :size="14" />添加规则</button>
            <button type="button" class="btn btn-primary btn-sm" :disabled="pricingLoading || pricingSaving || !pricingLoaded" @click="saveUnifiedPricing">
              {{ pricingSaving ? '保存中...' : '保存统一单价' }}
            </button>
          </div>
        </div>

        <div v-if="pricingError" role="alert" class="rounded-lg bg-rose-50 px-3 py-2 text-sm text-rose-700 dark:bg-rose-900/20 dark:text-rose-300">
          {{ pricingError }}
          <button v-if="!pricingLoaded" class="underline" @click="loadUnifiedPricing">重新加载</button>
        </div>

        <div class="overflow-x-auto rounded-lg border border-gray-200 dark:border-dark-700">
          <table class="w-full min-w-[820px] divide-y divide-gray-200 text-left text-sm dark:divide-dark-700">
            <thead class="bg-gray-50 text-xs font-medium uppercase text-gray-500 dark:bg-dark-700/50">
              <tr>
                <th class="px-3 py-3 w-32">平台</th>
                <th class="px-3 py-3">模型匹配（逗号分隔，支持 * 通配）</th>
                <th class="px-3 py-3 w-28">输入 $/1M</th>
                <th class="px-3 py-3 w-28">输出 $/1M</th>
                <th class="px-3 py-3 w-28">缓存写 $/1M</th>
                <th class="px-3 py-3 w-28">缓存读 $/1M</th>
                <th class="px-3 py-3 w-16 text-right">删除</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-gray-100 dark:divide-dark-700">
              <tr v-for="(row, idx) in pricingRows" :key="idx">
                <td class="px-3 py-2.5">
                  <select v-model="row.platform" class="input h-9 text-xs">
                    <option value="">通用</option>
                    <option value="openai">OpenAI</option>
                    <option value="anthropic">Claude</option>
                    <option value="gemini">Gemini</option>
                    <option v-if="row.platform === 'antigravity'" value="antigravity" disabled>Antigravity</option>
                  </select>
                </td>
                <td class="px-3 py-2.5">
                  <input
                    v-model="row.modelsText"
                    type="text"
                    class="input h-9 font-mono text-xs"
                    placeholder="例如 gpt-5*, gpt-4.1-mini 或 *"
                  />
                </td>
                <td class="px-3 py-2.5">
                  <input v-model.number="row.input_mtok" type="number" step="any" min="0" class="input h-9 text-xs" placeholder="0" />
                </td>
                <td class="px-3 py-2.5">
                  <input v-model.number="row.output_mtok" type="number" step="any" min="0" class="input h-9 text-xs" placeholder="0" />
                </td>
                <td class="px-3 py-2.5">
                  <input v-model.number="row.cache_write_mtok" type="number" step="any" min="0" class="input h-9 text-xs" placeholder="可选" />
                </td>
                <td class="px-3 py-2.5">
                  <input v-model.number="row.cache_read_mtok" type="number" step="any" min="0" class="input h-9 text-xs" placeholder="可选" />
                </td>
                <td class="px-3 py-2.5 text-right">
                  <button type="button" class="text-xs text-rose-600 hover:underline dark:text-rose-400" @click="pricingRows.splice(idx, 1)">
                    移除
                  </button>
                </td>
              </tr>
              <tr v-if="!pricingLoading && pricingRows.length === 0">
                <td colspan="7" class="px-4 py-8 text-center text-sm text-gray-500">
                  尚未配置自定义统一单价（当前自动使用标准参考价）。可点击上方「填入常用模型模板」或「添加规则」进行统一配置。
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </details>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { Plus } from '@lucide/vue'
import { adminAPI } from '@/api'
import AppLayout from '@/components/layout/AppLayout.vue'
import SupplyCatalogEditor from '@/components/admin/supply/SupplyCatalogEditor.vue'
import { useAppStore } from '@/stores'
import type { ChannelModelPricing } from '@/types'
import { extractApiErrorMessage } from '@/utils/apiError'
import { perTokenToMTok } from '@/utils/supplierPricing'

interface UnifiedPricingRow {
  platform: string
  original?: ChannelModelPricing
  modelsText: string
  input_mtok: number | null
  output_mtok: number | null
  cache_write_mtok: number | null
  cache_read_mtok: number | null
}

const appStore = useAppStore()
const pricingRows = ref<UnifiedPricingRow[]>([])
const pricingLoading = ref(false)
const pricingLoaded = ref(false)
const pricingSaving = ref(false)
const pricingError = ref('')

function openLegacy(event: Event) {
  if ((event.target as HTMLDetailsElement).open && !pricingLoaded.value) void loadUnifiedPricing()
}

async function loadUnifiedPricing() {
  if (pricingLoading.value) return
  pricingLoading.value = true
  pricingLoaded.value = false
  pricingError.value = ''
  try {
    const res = await adminAPI.suppliers.getDefaultPricing()
    pricingRows.value = res.map(item => ({
      original: item,
      platform: item.platform || '',
      modelsText: (item.models || []).join(', '),
      input_mtok: perTokenToMTok(item.input_price),
      output_mtok: perTokenToMTok(item.output_price),
      cache_write_mtok: perTokenToMTok(item.cache_write_price),
      cache_read_mtok: perTokenToMTok(item.cache_read_price)
    }))
    pricingLoaded.value = true
  } catch (err) {
    pricingError.value = extractApiErrorMessage(err, '加载统一结算单价失败，请刷新重试')
  } finally {
    pricingLoading.value = false
  }
}

function addPricingRow() {
  pricingRows.value.push({
    platform: 'openai',
    modelsText: '',
    input_mtok: null,
    output_mtok: null,
    cache_write_mtok: null,
    cache_read_mtok: null
  })
}

function applyStarterPricing() {
  const presets: UnifiedPricingRow[] = [
    { platform: 'openai', modelsText: 'gpt-5*, codex*', input_mtok: 1.25, output_mtok: 10, cache_write_mtok: null, cache_read_mtok: 0.125 },
    { platform: 'openai', modelsText: 'gpt-4.1*, o3*, o4*', input_mtok: 2, output_mtok: 8, cache_write_mtok: null, cache_read_mtok: 0.5 },
    { platform: 'anthropic', modelsText: 'claude-sonnet-*', input_mtok: 3, output_mtok: 15, cache_write_mtok: 3.75, cache_read_mtok: 0.3 },
    { platform: 'anthropic', modelsText: 'claude-opus-*', input_mtok: 15, output_mtok: 75, cache_write_mtok: 18.75, cache_read_mtok: 1.5 },
    { platform: 'anthropic', modelsText: 'claude-haiku-*', input_mtok: 0.8, output_mtok: 4, cache_write_mtok: 1, cache_read_mtok: 0.08 },
    { platform: 'gemini', modelsText: 'gemini-2.5-pro*, gemini-3*', input_mtok: 1.25, output_mtok: 10, cache_write_mtok: null, cache_read_mtok: 0.31 },
    { platform: 'gemini', modelsText: 'gemini-2.5-flash*', input_mtok: 0.3, output_mtok: 2.5, cache_write_mtok: null, cache_read_mtok: 0.075 }
  ]
  const existingKeys = new Set(pricingRows.value.map(r => `${r.platform}:${r.modelsText.trim()}`))
  for (const preset of presets) {
    if (!existingKeys.has(`${preset.platform}:${preset.modelsText}`)) {
      pricingRows.value.push({ ...preset })
    }
  }
}

function toPerToken(val: number | null): number | null {
  if (val == null || !Number.isFinite(val) || val < 0) return null
  return val / 1_000_000
}

async function saveUnifiedPricing() {
  if (pricingLoading.value || pricingSaving.value || !pricingLoaded.value) return
  pricingError.value = ''
  const payload: ChannelModelPricing[] = []
  for (let i = 0; i < pricingRows.value.length; i++) {
    const row = pricingRows.value[i]
    const models = row.modelsText
      .split(/[,，\s]+/)
      .map(s => s.trim())
      .filter(Boolean)
    if (!models.length) {
      pricingError.value = `第 ${i + 1} 行请填写至少一个模型名称或通配符（如 *）`
      return
    }
    const vals = [row.input_mtok, row.output_mtok, row.cache_write_mtok, row.cache_read_mtok].map(v => v == null || String(v) === '' ? null : v)
    if (vals.some(v => v != null && (!Number.isFinite(v) || v < 0))) {
      pricingError.value = `第 ${i + 1} 行单价不能为负数`
      return
    }
    if (!vals.some(v => v != null) && row.original?.image_output_price == null && row.original?.per_request_price == null) {
      pricingError.value = `第 ${i + 1} 行至少需要填写一项单价，允许填 0`
      return
    }
    payload.push({
      platform: row.platform,
      models,
      billing_mode: row.original?.billing_mode ?? 'token',
      input_price: toPerToken(row.input_mtok),
      output_price: toPerToken(row.output_mtok),
      cache_write_price: toPerToken(row.cache_write_mtok),
      cache_read_price: toPerToken(row.cache_read_mtok),
      image_output_price: row.original?.image_output_price ?? null,
      per_request_price: row.original?.per_request_price ?? null,
      intervals: []
    })
  }
  pricingSaving.value = true
  try {
    await adminAPI.suppliers.setDefaultPricing(payload)
    appStore.showSuccess('平台统一结算单价已保存并立即生效')
    await loadUnifiedPricing()
  } catch (err) {
    const msg = extractApiErrorMessage(err, '保存统一单价失败')
    pricingError.value = msg
    appStore.showError(msg)
  } finally {
    pricingSaving.value = false
  }
}
</script>
