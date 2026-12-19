<template>
  <AppLayout>
    <section class="workspace-panel">
      <div class="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h1 class="flex items-center gap-2 font-semibold"><MessageSquareText :size="20" />{{ t(admin ? 'tickets.manage' : 'tickets.mine') }}</h1>
          <p class="workspace-description mt-2">{{ t(admin ? 'tickets.adminHint' : 'tickets.hint') }}</p>
        </div>
        <button v-if="!admin" class="btn btn-primary" @click="compose"><Plus />{{ t('tickets.new') }}</button>
        <button v-else class="btn btn-secondary" @click="list"><RefreshCw />{{ t('common.refresh') }}</button>
      </div>
      <div class="mt-6 flex flex-wrap gap-1.5">
        <button class="btn btn-sm filter" :aria-pressed="!filter" @click="filter = ''">{{ t('common.all') }}</button>
        <button
          v-for="status in ticketStates" :key="status"
          class="btn btn-sm filter" :aria-pressed="status === filter" @click="filter = status"
        >
          <span class="workspace-dot" :class="colors[status]" />{{ t('tickets.' + status) }}
        </button>
      </div>

      <div v-if="loading" class="grid min-h-[192px] place-items-center"><LoadingSpinner /></div>
      <div v-else-if="error" role="alert" class="empty-state mt-4">
        {{ t('workspace.loadFailed') }} <button class="btn btn-secondary mt-2" @click="list">{{ t('workspace.retry') }}</button>
      </div>
      <div v-else-if="!items.length" class="empty-state mt-4 min-h-[192px]">
        <MessageSquareText :size="24" class="mb-2 text-gray-300 dark:text-dark-600" />
        <p class="workspace-description">{{ t('tickets.empty') }}</p>
        <button v-if="!admin" class="btn btn-secondary mt-2" @click="compose"><Plus />{{ t('tickets.new') }}</button>
      </div>
      <div v-else class="mt-4 divide-y overflow-hidden rounded-xl border">
        <button
          v-for="item in items" :key="item.id" class="ticket-row"
          @click="read(item)"
        >
          <span class="min-w-0 flex-1">
            <span class="block truncate font-medium">{{ item.subject }}</span>
            <span class="workspace-caption mt-1 block truncate">#{{ item.id }} · {{ item.email ? item.email + ' · ' : '' }}{{ formatDateTime(item.updated_at) }}</span>
          </span>
          <span class="workspace-chip"><span class="workspace-dot" :class="colors[item.status]" />{{ t('tickets.' + item.status) }}</span>
          <ChevronRight :size="16" />
        </button>
      </div>
      <Pagination v-if="total > 20" v-model:page="page" :page-size="20" :total="total" :show-page-size-selector="false" />
    </section>

    <BaseDialog :show="open" :title="active ? '#' + active.id + ' · ' + t('workspace.tickets') : t('tickets.new')" @close="close">
      <form class="space-y-4" @submit.prevent="submit">
        <template v-if="active">
          <div class="flex flex-wrap items-center justify-between gap-3">
            <h2 class="min-w-0 break-words font-semibold">{{ active.subject }}</h2>
            <select v-if="admin" class="input w-auto" :value="active.status" :aria-label="t('common.status')" :disabled="saving" @change="changeStatus">
              <option v-for="status in ticketStates" :key="status" :value="status">{{ t('tickets.' + status) }}</option>
            </select>
            <span v-else class="workspace-chip"><span class="workspace-dot" :class="colors[active.status]" />{{ t('tickets.' + active.status) }}</span>
          </div>
          <div ref="thread" class="max-h-[36dvh] space-y-3 overflow-auto text-sm" aria-live="polite">
            <button v-if="more" type="button" class="btn btn-secondary btn-sm mx-auto flex" :disabled="reading" @click="loadMessages(true)">{{ t('tickets.older') }}</button>
            <div v-if="reading" class="p-2 text-center"><LoadingSpinner /></div>
            <button v-if="readError" type="button" class="btn btn-secondary" @click="loadMessages(messages.length > 0)">{{ t('workspace.retry') }}</button>
            <div v-for="message in messages" :key="message.id" class="workspace-box" :class="{ 'is-selected': message.from_admin === admin }">
              <div class="workspace-caption flex flex-wrap items-center justify-between gap-1">
                <b>{{ message.from_admin ? t('profile.administrator') : active.email || t('tickets.me') }}</b>
                <span>{{ formatDateTime(message.created_at) }}</span>
              </div>
              <p class="mt-1.5 whitespace-pre-wrap break-words">{{ message.body }}</p>
            </div>
          </div>
        </template>
        <label v-else class="block"><span class="input-label">{{ t('tickets.subject') }}</span>
          <input v-model.trim="subject" class="input" required maxlength="120" />
        </label>
        <label class="block">
          <span class="input-label">{{ t(active ? 'tickets.reply' : 'tickets.details') }}</span>
          <textarea v-model="body" class="input min-h-28" required maxlength="4000" :placeholder="t('tickets.placeholder')" />
        </label>
        <div class="flex items-center justify-end gap-2">
          <button type="button" class="btn btn-secondary" :disabled="saving" @click="close">{{ t('common.cancel') }}</button>
          <button class="btn btn-primary" :disabled="saving || reading || !body.trim() || (!active && !subject.trim())">
            <Send :size="16" />{{ t(active ? 'tickets.send' : 'tickets.new') }}
          </button>
        </div>
      </form>
    </BaseDialog>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, nextTick, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ChevronRight, MessageSquareText, Plus, RefreshCw, Send } from '@lucide/vue'
import AppLayout from '@/components/layout/AppLayout.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Pagination from '@/components/common/Pagination.vue'
import { useAppStore } from '@/stores/app'
import { formatDateTime } from '@/utils/format'
import { ticketAPI, ticketStates, type Ticket, type TicketMessage, type TicketStatus } from '@/api/tickets'

const props = withDefaults(defineProps<{ admin?: boolean }>(), { admin: false })
const { t } = useI18n()
const app = useAppStore()
const api = computed(() => ticketAPI(props.admin))
const colors: Record<TicketStatus, string> = {
  pending: 'bg-amber-500', accepted: 'bg-sky-500', developing: 'bg-indigo-500', scheduled: 'bg-teal-500',
  released: 'bg-emerald-500', declined: 'bg-gray-400', duplicate: 'bg-gray-400'
}

const page = ref(1)
const filter = ref<TicketStatus | ''>('')
const total = ref(0)
const items = ref<Ticket[]>([])
const loading = ref(true)
const error = ref(false)
const active = ref<Ticket>()
const messages = ref<TicketMessage[]>([])
const more = ref(false)
const reading = ref(false)
const readError = ref(false)
const thread = ref<HTMLElement>()
const subject = ref('')
const body = ref('')
const saving = ref(false)
const open = ref(false)
let request: AbortController | undefined

async function list() {
  request?.abort()
  const current = request = new AbortController()
  loading.value = true
  error.value = false
  try {
    const result = await api.value.list(page.value, filter.value, current.signal)
    if (current.signal.aborted) return
    items.value = result.items
    total.value = result.total
    if (page.value > 1 && !items.value.length) page.value--
  } catch {
    if (!current.signal.aborted) error.value = true
  } finally {
    if (!current.signal.aborted) loading.value = false
  }
}

function close() {
  if (saving.value) return
  open.value = false
  active.value = undefined
  subject.value = body.value = ''
  messages.value = []
  more.value = readError.value = reading.value = false
}
function compose() {
  close()
  open.value = true
}
function read(item: Ticket) {
  close()
  active.value = item
  open.value = true
  void loadMessages()
}
async function loadMessages(older = false) {
  const ticket = active.value
  if (!ticket) return
  reading.value = true
  readError.value = false
  try {
    const rows = await api.value.messages(ticket.id, older ? messages.value[0]?.id : undefined)
    if (ticket !== active.value) return
    more.value = rows.length === 50
    messages.value = [...rows.reverse(), ...(older ? messages.value : [])]
    await nextTick()
    if (!older && thread.value) thread.value.scrollTop = thread.value.scrollHeight
  } catch {
    if (ticket === active.value) readError.value = true
  } finally {
    if (ticket === active.value) reading.value = false
  }
}
async function submit() {
  if (!body.value.trim() || saving.value) return
  saving.value = true
  try {
    if (active.value) {
      await api.value.reply(active.value.id, body.value.trim())
      body.value = ''
      await loadMessages()
      await list()
    } else {
      await api.value.create(subject.value.trim(), body.value.trim())
      app.showSuccess(t('tickets.sent'))
      open.value = false
      if (filter.value || page.value !== 1) {
        filter.value = ''
        page.value = 1
      } else await list()
    }
  } catch {
    app.showError(t('tickets.failed'))
  } finally {
    saving.value = false
  }
}
async function changeStatus(event: Event) {
  const input = event.target as HTMLSelectElement
  const ticket = active.value
  if (!ticket || saving.value) return
  const status = input.value as TicketStatus
  saving.value = true
  try {
    await api.value.setStatus(ticket.id, status)
    ticket.status = status
    await list()
  } catch {
    input.value = ticket.status
    app.showError(t('tickets.failed'))
  } finally {
    saving.value = false
  }
}

watch(filter, () => { page.value = 1 })
watch([filter, page, api], list, { immediate: true })
watch(api, close)
onUnmounted(() => request?.abort())
</script>

<style scoped>
.filter {
  border: 1px solid var(--line);
  background: var(--panel);
  box-shadow: 0 1px 2px #0001;
  padding: 7px 10px;
  gap: 6px;
}
.filter:hover, .ticket-row:hover { background: var(--soft); }
.filter[aria-pressed=true] { background: var(--solid); border-color: var(--solid); color: var(--panel); }
.ticket-row { display: flex; width: 100%; gap: 12px; align-items: center; padding: 14px; font-size: 14px; text-align: left; }
</style>
