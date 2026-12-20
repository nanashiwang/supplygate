<template>
  <section class="space-y-5">
    <div class="grid grid-cols-1 gap-3 lg:grid-cols-3">
      <article v-for="provider in platforms" :key="provider.id" class="workspace-box min-w-0">
        <div class="flex flex-wrap items-center gap-2">
          <PlatformIcon :platform="provider.id" size="md" />
          <h3 class="text-sm font-semibold">{{ platformName(provider.id) }}</h3>
          <span class="flag ml-auto" :class="{ enabled: current(provider.id) }">
            {{ !data ? '待确认' : current(provider.id) ? '已配置' : '未启用' }}
          </span>
        </div>
        <p class="mt-3 text-sm">{{ current(provider.id)?.mode ? modeLabel(current(provider.id)?.mode) : provider.title }}</p>
        <p class="workspace-caption mt-1 leading-5">{{ provider.note }}</p>
        <div class="mt-3 flex items-center justify-between gap-2">
          <span class="workspace-caption">授权回调地址</span>
          <button v-if="data?.callback_base" type="button" class="flex items-center gap-1 text-xs" :aria-label="'复制 ' + platformName(provider.id) + ' 回调地址'" @click="copy(provider.id)">
            <Copy :size="12" />复制
          </button>
        </div>
        <code class="mt-1 block select-all break-all text-xs leading-5">{{ redirect(provider.id) || (data ? '请在站点设置中填写 HTTPS 前端地址' : '—') }}</code>
        <a class="mt-3 inline-flex items-center gap-1 text-xs underline underline-offset-4" :href="provider.doc" target="_blank" rel="noreferrer noopener">
          官方接入说明 <ArrowUpRight :size="12" />
        </a>
      </article>
    </div>
    <div class="workspace-panel">
      <div class="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 class="font-semibold">个人连接</h2>
          <p class="workspace-caption mt-1">审核通过后仅授权用户本人可以发起请求。身份验证不授予模型权限。Gemini 项目仍在「账号与 API」审核。</p>
        </div>
        <div class="flex items-center gap-2">
          <button class="workspace-icon" type="button" aria-label="刷新连接" :disabled="loading" @click="reload"><RefreshCw /></button>
          <select v-model="status" class="input w-36" aria-label="连接状态">
            <option value="">全部连接</option>
            <option v-for="(name, id) in statuses" :key="id" :value="id">{{ name }}</option>
          </select>
        </div>
      </div>
      <p v-if="failed" class="py-6 text-center text-sm text-rose-600" role="alert">暂时无法读取连接，请刷新重试。</p>
      <div v-else class="mt-4 overflow-x-auto">
        <table class="w-full min-w-[760px] text-left text-sm" :aria-busy="loading">
          <thead><tr><th>用户 / 平台</th><th>授权范围</th><th>状态</th><th>调用次数</th><th>输入 / 输出 Token</th><th>连接时间</th><th class="text-right">审核</th></tr></thead>
          <tbody>
            <tr v-for="item in data?.items" :key="item.id">
              <td>
                <div class="flex items-center gap-2"><PlatformIcon :platform="item.platform" size="sm" />{{ platformName(item.platform) }}</div>
                <span class="workspace-caption">用户 #{{ item.user_id }}</span>
              </td>
              <td>{{ modeLabel(item.mode) }}</td>
              <td><span class="flag" :class="{ enabled: item.status === 'approved' }">{{ statuses[item.status] }}</span></td>
              <td>{{ item.requests.toLocaleString() }}</td>
              <td>{{ item.input_tokens.toLocaleString() }} / {{ item.output_tokens.toLocaleString() }}</td>
              <td class="text-xs">{{ new Date(item.created_at).toLocaleString() }}</td>
              <td class="text-right">
                <div v-if="item.status === 'pending'" class="flex justify-end gap-3">
                  <button type="button" class="text-emerald-700 dark:text-emerald-400" :disabled="loading" @click="review = { link: item, decision: 'approve' }">通过</button>
                  <button type="button" class="text-rose-600" :disabled="loading" @click="review = { link: item, decision: 'reject' }">驳回</button>
                </div>
                <span v-else>—</span>
              </td>
            </tr>
            <tr v-if="!data?.items.length">
              <td colspan="7" class="py-10 text-center text-gray-500">{{ loading ? '正在加载…' : '当前筛选条件下暂无个人连接' }}</td>
            </tr>
          </tbody>
        </table>
      </div>
      <Pagination v-if="data && data.total > data.page_size" v-model:page="page" :total="data.total" :page-size="data.page_size" :show-page-size-selector="false" />
    </div>
    <BaseDialog v-if="review" :show="true" :title="review.decision === 'approve' ? '通过个人连接' : '驳回个人连接'" width="narrow" @close="!saving && (review = null)">
      <p>用户 #{{ review.link.user_id }} · {{ platformName(review.link.platform) }} · {{ modeLabel(review.link.mode) }}</p>
      <p class="workspace-caption mt-2">{{ review.decision === 'approve' ? '仅该用户本人可调用。此操作不会生成公共调用密钥或计入供给结算。' : '星池将清除凭据并向服务商请求撤销授权。用户可重新发起授权。' }}</p>
      <template #footer>
        <div class="flex justify-end gap-3">
          <button type="button" class="btn btn-secondary" :disabled="saving" @click="review = null">取消</button>
          <button type="button" class="btn" :class="review.decision === 'approve' ? 'btn-primary' : 'btn-danger'" :disabled="saving" @click="confirmReview">
            {{ review.decision === 'approve' ? '确认通过' : '确认驳回' }}
          </button>
        </div>
      </template>
    </BaseDialog>
  </section>
</template>

<script setup lang="ts">
import { ref, watch } from 'vue'
import { ArrowUpRight, Copy, RefreshCw } from '@lucide/vue'
import { suppliersAPI } from '@/api/admin/suppliers'
import type { LinkMode, PersonalLink, SupplyOAuthPlatform } from '@/api/supplier'
import { useAppStore } from '@/stores'
import { platformName } from '@/stores/workload'
import PlatformIcon from '@/components/common/PlatformIcon.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Pagination from '@/components/common/Pagination.vue'

const platforms = [
  { id: 'openai', title: 'ChatGPT 账号', note: '使用获准的网站客户端。套餐用量需另获平台和用户授权。', doc: 'https://developers.openai.com/siwc/quickstart/' },
  { id: 'anthropic', title: 'Claude 账号', note: '普通账号可验证身份。组织计费另需运营服务账号和客户组织批准。', doc: 'https://platform.claude.com/docs/en/manage-claude/oauth-apps/overview' },
  { id: 'gemini', title: 'Gemini API 项目', note: '复用 Sub2API 的 Google Web 客户端。使用已启用 Gemini API 的项目。', doc: 'https://ai.google.dev/gemini-api/docs/oauth' }
] as const
const statuses = { pending: '待审核', approved: '已通过', identity: '身份已验证', rejected: '已驳回', disconnected: '已断开' }
const app = useAppStore()
const status = ref('')
const page = ref(1)
const loading = ref(false)
const failed = ref(false)
const saving = ref(false)
const review = ref<{ link: PersonalLink; decision: 'approve' | 'reject' } | null>(null)
const data = ref<Awaited<ReturnType<typeof suppliersAPI.oauthLinks>>>()
let revision = 0

function current(id: SupplyOAuthPlatform) {
  return data.value?.providers.find(p => p.platform === id)
}
function modeLabel(mode?: LinkMode) {
  return mode ? { identity: '仅验证身份', plan: 'ChatGPT 套餐', organization: 'Claude 组织计费' }[mode] : ''
}
function redirect(id: SupplyOAuthPlatform) {
  const base = data.value?.callback_base
  return base ? base + (id === 'gemini' ? '' : '/' + id) : ''
}
async function copy(id: SupplyOAuthPlatform) {
  try {
    await navigator.clipboard.writeText(redirect(id))
    app.showSuccess('已复制回调地址')
  } catch {
    app.showError('无法自动复制，请选中回调地址复制')
  }
}
async function reload() {
  const next = ++revision
  loading.value = true
  try {
    const result = await suppliersAPI.oauthLinks(status.value, page.value)
    if (revision !== next) return
    data.value = result
    failed.value = false
    if (!result.items.length && page.value > 1) page.value--
  } catch {
    if (revision === next) failed.value = true
  } finally {
    if (revision === next) loading.value = false
  }
}
async function confirmReview() {
  if (saving.value || !review.value) return
  const { link, decision } = review.value
  saving.value = true
  try {
    const res = await suppliersAPI.reviewOAuthLink(link.id, decision)
    if (decision === 'reject' && !res.remote_revoked) app.showWarning('已驳回并清除本地授权，服务商端撤销状态尚未确认。')
    else app.showSuccess(decision === 'approve' ? '已通过本人调用' : '已驳回并撤销授权')
    review.value = null
  } catch {
    app.showError('审核失败，请确认当前连接状态')
    review.value = null
  } finally {
    saving.value = false
    await reload()
  }
}
watch(status, () => { page.value = 1 }, { flush: 'sync' })
watch([status, page], reload, { immediate: true })
</script>

<style scoped>
.flag { padding: 3px 8px; font-size: 12px; border-radius: 7px; color: var(--muted); background: var(--soft); }
.enabled { color: #166534; background: #dcfce7; }
th,td { padding: 12px 10px; border-bottom: 1px solid var(--line); }
th { font-weight: 500; font-size: 12px; color: var(--muted); }
</style>
