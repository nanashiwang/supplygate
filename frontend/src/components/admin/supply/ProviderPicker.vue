<template>
  <BaseDialog :show="true" title="选择供给用户" @close="emit('close')">
    <form class="flex gap-2" @submit.prevent="load(1)">
      <input v-model.trim="search" class="input min-w-0 flex-1" placeholder="用户名、邮箱或用户 ID" aria-label="搜索供给用户" maxlength="100" />
      <button class="btn btn-secondary" :disabled="loading"><Search /> 查询</button>
    </form>
    <div v-if="loading" class="flex justify-center py-8"><LoadingSpinner /></div>
    <div v-else-if="failed" class="workspace-description py-6" role="alert">无法加载供给用户，请重新查询。</div>
    <div v-else-if="data?.items.length" class="mt-4">
      <button v-for="row in data.items" :key="row.supplier_id" class="match" @click="emit('pick', row)">
        <span class="min-w-0 text-left">
          <strong class="block truncate">{{ providerName(row) }}</strong>
          <span class="workspace-caption block truncate">#{{ row.user_id }}<template v-if="row.email"> · {{ row.email }}</template></span>
        </span>
        <span class="workspace-caption whitespace-nowrap">{{ row.accounts }} 项资源</span><ChevronRight :size="14" />
      </button>
      <div v-if="data.summary.providers > size" class="workspace-tools mt-3 justify-between">
        <button class="btn btn-secondary btn-sm" :disabled="data.page <= 1" @click="load(data.page - 1)">上一页</button>
        <span class="workspace-caption">{{ data.page }} / {{ Math.ceil(data.summary.providers / size) }}</span>
        <button class="btn btn-secondary btn-sm" :disabled="data.page * size >= data.summary.providers" @click="load(data.page + 1)">下一页</button>
      </div>
    </div>
    <p v-else class="workspace-description py-6">没有匹配的供给用户。用户首次进入供给工作台后可在这里选择。</p>
  </BaseDialog>
</template>

<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue'
import { ChevronRight, Search } from '@lucide/vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import { suppliersAPI, type SupplyProvider, type SupplyReport } from '@/api/admin/suppliers'
import { providerName } from '@/utils/supplyOperations'

const emit = defineEmits<{ pick: [row: SupplyProvider]; close: [] }>()
const data = ref<SupplyReport>()
const loading = ref(false)
const search = ref('')
const failed = ref(false)
const size = 7
const controller = new AbortController()
async function load(page: number) {
  if (loading.value) return
  loading.value = true
  failed.value = false
  try {
    data.value = await suppliersAPI.report({ page, page_size: size, search: search.value || undefined }, controller.signal)
  } catch {
    failed.value = true
  } finally {
    loading.value = false
  }
}
onMounted(() => load(1))
onUnmounted(() => controller.abort())
</script>

<style scoped>
.match { width: 100%; padding: 10px 6px; font-size: 14px; display: grid; grid-template-columns: 1fr auto 14px; gap: 10px; align-items: center; }
.match:hover { background: var(--soft); }
.match + .match { border-top: 1px solid var(--line); }
</style>
