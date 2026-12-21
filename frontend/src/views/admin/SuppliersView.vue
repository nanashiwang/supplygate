<template>
  <AppLayout>
    <div class="space-y-6">
      <div class="workspace-heading">
        <div>
          <h1>供号池管理</h1>
          <p>专用 API 通过检测后按入池策略分配，管理员一键拿号加入调度池、随时移回候选池，并统一配置平台结算单价。</p>
        </div>
        <div class="workspace-tools">
          <RouterLink v-if="selectedSupplier" to="/admin/suppliers" class="workspace-chip">供号用户 #{{ selectedSupplier }} · 清除筛选 ×</RouterLink>
          <RouterLink to="/admin/accounts" class="btn btn-secondary">账号池调度</RouterLink>
          <RouterLink to="/admin/provider-usage" class="btn btn-secondary">用户跑量</RouterLink>
          <RouterLink to="/keys?pool=all" class="btn btn-secondary"><KeyRound />调用密钥</RouterLink>
        </div>
      </div>

      <div class="flex flex-wrap items-center justify-between gap-3">
        <div class="tabs">
          <button class="tab" :class="{ 'tab-active': tab === 'candidate' }" @click="switchTab('candidate')">候选池 · 待拿号</button>
          <button class="tab" :class="{ 'tab-active': tab === 'dispatch' }" @click="switchTab('dispatch')">调度池 · 运行中</button>
          <button class="tab" :class="{ 'tab-active': tab === 'pricing' }" @click="switchTab('pricing')">统一结算单价</button>
          <button class="tab" :class="{ 'tab-active': tab === 'oauth' }" @click="switchTab('oauth')">OAuth 连接</button>
          <button class="tab" :class="{ 'tab-active': tab === 'profiles' }" @click="switchTab('profiles')">供号用户</button>
        </div>
        <div v-if="tab === 'profiles'" class="max-w-48">
          <select v-model="profileStatus" class="input w-40">
            <option value="approved">已启用</option>
            <option value="pending">待审核</option>
            <option value="rejected">已暂停</option>
            <option value="">全部状态</option>
          </select>
        </div>
      </div>

      <!-- Auto-dispatch policy banner on pool tabs -->
      <div
        v-if="tab === 'candidate' || tab === 'dispatch'"
        class="workspace-box flex flex-wrap items-center justify-between gap-3"
      >
        <div class="min-w-0">
          <div class="flex items-center gap-2 text-sm font-medium text-gray-900 dark:text-white">
            <span>入池策略：</span>
            <span
              class="rounded-full px-2.5 py-0.5 text-xs font-medium"
              :class="autoDispatch ? 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300' : 'bg-blue-100 text-blue-700 dark:bg-blue-900/30 dark:text-blue-300'"
            >
              {{ autoDispatch ? '新号直通调度池' : '新号先入候选池（推荐）' }}
            </span>
          </div>
          <p class="workspace-caption mt-1">
            {{
              autoDispatch
                ? '用户提交的新账号通过检测后将自动绑定平台统一分组并立即进入调度池参与调度。'
                : '用户提交的新账号通过检测后免审核直接进入候选池，等待管理员在此按需一键拿号入调度池。'
            }}
          </p>
        </div>
        <button
          type="button"
          class="btn btn-secondary btn-sm shrink-0"
          :disabled="policySaving"
          @click="toggleAutoDispatch"
        >
          {{ policySaving ? '切换中...' : autoDispatch ? '改为先入候选池' : '开启新号直通调度池' }}
        </button>
      </div>

      <div
        v-if="(tab === 'candidate' || tab === 'dispatch') && lastBatch"
        :role="lastBatch.ok ? 'status' : 'alert'"
        class="workspace-box flex flex-wrap items-center justify-between gap-3 text-sm"
        :class="lastBatch.ok ? 'text-emerald-800 dark:text-emerald-200' : 'text-amber-800 dark:text-amber-200'"
      >
        <div class="min-w-0">
          <div class="flex items-center gap-2 font-medium">
            <CheckCircle2 v-if="lastBatch.ok" :size="16" class="shrink-0 text-emerald-600" />
            <span>{{ lastBatch.message }}</span>
          </div>
          <details v-if="lastBatch.ids.length" class="mt-1">
            <summary class="cursor-pointer text-xs">查看本批 {{ lastBatch.ids.length }} 个账号的结果</summary>
            <ul class="mt-2 flex max-h-36 flex-wrap gap-2 overflow-auto">
              <li v-for="id in lastBatch.ids" :key="id" class="rounded border px-2 py-1 text-xs">#{{ id }} · {{ lastBatch.state }}</li>
            </ul>
          </details>
        </div>
        <div v-if="lastBatch.ok" class="flex flex-wrap gap-2">
          <RouterLink to="/keys?pool=all" class="btn btn-primary btn-sm"><KeyRound :size="14" />全号池统一 Key</RouterLink>
          <RouterLink to="/admin/accounts" class="btn btn-secondary btn-sm">管理账号池</RouterLink>
        </div>
      </div>

      <!-- Candidate Pool & Dispatch Pool Tabs -->
      <div v-if="tab === 'candidate' || tab === 'dispatch'" class="workspace-panel space-y-4">
        <div class="flex flex-col gap-3 lg:flex-row lg:items-center lg:justify-between">
          <div>
            <h2 class="text-lg font-medium text-gray-900 dark:text-white">
              {{ tab === 'candidate' ? '候选池 · 待拿号' : '调度池 · 运行中' }}
              <span class="ml-1.5 text-sm font-normal text-gray-500">({{ accountTotal }})</span>
            </h2>
            <p class="mt-1 text-sm text-gray-500 dark:text-dark-400">
              {{
                tab === 'candidate'
                  ? '以下账号均已通过用户授权与连通性验证，暂不参与调度。选中后可一键拿号加入平台统一调度池。'
                  : '以下供号账号正在统一调度池中运行，管理员的全号池 Key 或对应分组 Key 可直接调度。'
              }}
            </p>
          </div>
          <div class="flex flex-wrap items-center gap-2">
            <input
              v-model.trim="accountSearch"
              type="search"
              class="input w-48"
              placeholder="搜索账号名 / 邮箱"
              @keyup.enter="loadAccounts"
            />
            <select v-model="accountPlatform" class="input w-36">
              <option value="">全部平台</option>
              <option value="openai">OpenAI</option>
              <option value="anthropic">Claude</option>
              <option value="gemini">Gemini</option>
            </select>
            <button type="button" class="btn btn-secondary btn-sm" :disabled="accountsLoading" @click="loadAccounts">
              <RefreshCw :size="14" :class="{ 'animate-spin': accountsLoading }" />刷新
            </button>
          </div>
        </div>

        <!-- Batch Action Bar -->
        <div
          v-if="selectedAccountIds.length"
          class="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-primary-200 bg-primary-50/60 px-4 py-2.5 text-sm dark:border-primary-800/40 dark:bg-primary-900/20"
        >
          <div class="flex items-center gap-3">
            <span class="font-medium text-gray-900 dark:text-white">已选择 {{ selectedAccountIds.length }} 个账号</span>
            <button type="button" class="text-xs text-gray-500 underline hover:text-gray-700" @click="selectedAccountIds = []">
              取消选择
            </button>
          </div>
          <div class="flex flex-wrap items-center gap-2">
            <template v-if="tab === 'candidate'">
              <select
                v-if="batchGroupOptions.length"
                v-model="batchTargetGroupId"
                class="input h-8 w-52 text-xs"
              >
                <option :value="0">自动绑定各平台统一调度池</option>
                <option v-for="group in batchGroupOptions" :key="group.id" :value="group.id">
                  指定分组：{{ group.name }}
                </option>
              </select>
              <button
                type="button"
                class="btn btn-primary btn-sm"
                :disabled="batchActing"
                @click="dispatchSelected(selectedAccountIds)"
              >
                {{ batchActing ? '拿号中...' : `一键拿号入调度池 (${selectedAccountIds.length})` }}
              </button>
            </template>
            <template v-else>
              <button
                type="button"
                class="btn btn-secondary btn-sm text-amber-700 dark:text-amber-300"
                :disabled="batchActing"
                @click="parkSelected(selectedAccountIds)"
              >
                {{ batchActing ? '移回中...' : `批量移回候选池 (${selectedAccountIds.length})` }}
              </button>
            </template>
          </div>
        </div>

        <!-- Accounts Table -->
        <div class="overflow-x-auto rounded-lg border border-gray-200 dark:border-dark-700">
          <table class="w-full min-w-[780px] divide-y divide-gray-200 text-left text-sm dark:divide-dark-700">
            <thead class="bg-gray-50 text-xs font-medium uppercase text-gray-500 dark:bg-dark-700/50">
              <tr>
                <th class="w-10 px-4 py-3">
                  <input
                    type="checkbox"
                    class="rounded border-gray-300"
                    :checked="allPageSelected"
                    :indeterminate.prop="somePageSelected && !allPageSelected"
                    :disabled="!accounts.length"
                    @change="toggleSelectAllPage"
                  />
                </th>
                <th class="px-4 py-3">账号 / 模型</th>
                <th class="px-4 py-3">供号用户</th>
                <th class="px-4 py-3">{{ tab === 'dispatch' ? '分组 / 运行状态' : '来源 / 状态' }}</th>
                <th class="px-4 py-3 text-right">操作</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-gray-100 dark:divide-dark-700">
              <tr v-for="account in accounts" :key="account.id" class="hover:bg-gray-50/70 dark:hover:bg-dark-700/30">
                <td class="px-4 py-3 align-top">
                  <input
                    v-model="selectedAccountIds"
                    type="checkbox"
                    :value="account.id"
                    class="mt-0.5 rounded border-gray-300"
                  />
                </td>
                <td class="px-4 py-3 align-top">
                  <div class="flex flex-wrap items-center gap-2">
                    <button
                      type="button"
                      class="font-medium text-gray-900 hover:text-primary-600 dark:text-white dark:hover:text-primary-400"
                      @click="openAccountDetail(account)"
                    >
                      #{{ account.id }} {{ account.name }}
                    </button>
                    <span class="rounded bg-gray-100 px-1.5 py-0.5 text-[11px] text-gray-600 dark:bg-dark-700 dark:text-dark-300">
                      {{ platformLabel(account.platform) }}
                    </span>
                    <span class="text-xs text-gray-500 dark:text-dark-400">{{ sourceLabel(account) }}</span>
                  </div>
                  <div class="mt-1 text-xs text-gray-500 dark:text-dark-400">
                    {{ modelSummary(account) }} · 并发 {{ account.concurrency }}
                    <span v-if="account.supplier_tested_at"> · 检测通过 {{ formatDateTime(account.supplier_tested_at) }}</span>
                  </div>
                </td>
                <td class="px-4 py-3 align-top">
                  <div class="font-medium text-gray-800 dark:text-dark-200">
                    {{ account.supplier?.user?.username || account.supplier?.company_name || `用户 #${account.supplier_id || '-'}` }}
                  </div>
                  <div class="text-xs text-gray-500 dark:text-dark-400">
                    {{ account.supplier?.user?.email || '-' }}
                  </div>
                  <RouterLink
                    v-if="account.supplier?.user_id"
                    class="mt-1 inline-block text-xs text-primary-600 hover:underline dark:text-primary-400"
                    :to="{ path: '/admin/provider-usage', query: { user_id: account.supplier.user_id } }"
                  >
                    查看跑量 ↗
                  </RouterLink>
                </td>
                <td class="px-4 py-3 align-top">
                  <div class="flex flex-wrap items-center gap-1.5">
                    <span
                      class="rounded-full px-2 py-0.5 text-xs font-medium"
                      :class="account.schedulable ? 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300' : 'bg-blue-100 text-blue-700 dark:bg-blue-900/30 dark:text-blue-300'"
                    >
                      {{ account.schedulable ? '调度中' : '候选待拿号' }}
                    </span>
                    <span
                      class="rounded-full px-2 py-0.5 text-xs font-medium"
                      :class="runtimeStatusClass(account.status)"
                    >
                      {{ runtimeStatusLabel(account.status) }}
                    </span>
                  </div>
                  <div v-if="accountGroupNames(account).length" class="mt-1.5 flex flex-wrap gap-1">
                    <span
                      v-for="name in accountGroupNames(account)"
                      :key="name"
                      class="rounded bg-gray-100 px-1.5 py-0.5 text-[11px] text-gray-600 dark:bg-dark-700 dark:text-dark-300"
                    >
                      {{ name }}
                    </span>
                  </div>
                  <div v-if="account.error_message" class="mt-1 max-w-xs truncate text-xs text-rose-600 dark:text-rose-400" :title="account.error_message">
                    {{ account.error_message }}
                  </div>
                </td>
                <td class="px-4 py-3 align-top text-right">
                  <div class="inline-flex items-center justify-end gap-2">
                    <button
                      v-if="tab === 'candidate'"
                      type="button"
                      class="btn btn-primary btn-sm"
                      :disabled="batchActing"
                      @click="dispatchSelected([account.id])"
                    >
                      拿号入调度池
                    </button>
                    <button
                      v-else
                      type="button"
                      class="btn btn-secondary btn-sm"
                      :disabled="batchActing"
                      @click="parkSelected([account.id])"
                    >
                      移回候选池
                    </button>
                    <button type="button" class="text-xs font-medium text-primary-600 hover:underline dark:text-primary-400" @click="openAccountDetail(account)">
                      详情
                    </button>
                  </div>
                </td>
              </tr>
              <tr v-if="!accountsLoading && accounts.length === 0">
                <td colspan="5" class="px-4 py-10 text-center text-sm text-gray-500">
                  {{ tab === 'candidate' ? '候选池暂无待拿号账号' : '调度池暂无供号账号，请先从「候选池」拿号加入' }}
                </td>
              </tr>
            </tbody>
          </table>
        </div>

        <Pagination
          v-if="accountTotal > pageSize"
          v-model:page="accountPage"
          :total="accountTotal"
          :page-size="pageSize"
          :show-page-size-selector="false"
        />
      </div>

      <!-- Unified Settlement Pricing Tab -->
      <div v-else-if="tab === 'pricing'" class="workspace-panel space-y-5">
        <div class="flex flex-col gap-3 md:flex-row md:items-center md:justify-between">
          <div>
            <h2 class="text-lg font-medium text-gray-900 dark:text-white">平台统一结算单价</h2>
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
                    <option value="antigravity">Antigravity</option>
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
      </div>

      <OAuthReview v-else-if="tab === 'oauth'" />
      <!-- Contributor Profiles Tab -->
      <div v-else class="card overflow-x-auto">
        <table class="w-full min-w-[760px] divide-y divide-gray-200 dark:divide-dark-700">
          <thead class="bg-gray-50 dark:bg-dark-700/50">
            <tr>
              <th class="px-4 py-3 text-left text-xs font-medium uppercase text-gray-500">供号主体</th>
              <th class="px-4 py-3 text-left text-xs font-medium uppercase text-gray-500">账号邮箱</th>
              <th class="px-4 py-3 text-left text-xs font-medium uppercase text-gray-500">状态</th>
              <th class="px-4 py-3 text-left text-xs font-medium uppercase text-gray-500">备注</th>
              <th class="px-4 py-3 text-right text-xs font-medium uppercase text-gray-500">操作</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-gray-100 dark:divide-dark-700">
            <tr v-for="profile in profiles" :key="profile.id">
              <td class="px-4 py-3 text-sm text-gray-900 dark:text-white">
                <div class="font-medium">{{ profile.company_name }}</div>
                <div class="text-xs text-gray-500">{{ profile.contact_name }} {{ profile.contact_email }}</div>
              </td>
              <td class="px-4 py-3 text-sm text-gray-600 dark:text-dark-300">{{ profile.user?.email || profile.user_id }}</td>
              <td class="px-4 py-3 text-sm">{{ profileStatusLabel(profile.status) }}</td>
              <td class="px-4 py-3 text-sm text-gray-600 dark:text-dark-300">{{ profile.review_note || '-' }}</td>
              <td class="px-4 py-3 align-top text-right text-sm">
                <div class="flex justify-end gap-3 whitespace-nowrap">
                  <RouterLink
                    class="text-xs font-medium text-primary-600 hover:underline dark:text-primary-400"
                    :to="{ path: '/admin/suppliers', query: { supplier_id: profile.id } }"
                  >
                    查看供号
                  </RouterLink>
                  <button
                    v-if="profile.status !== 'approved'"
                    class="font-medium text-green-600 hover:text-green-700"
                    @click="reviewProfile(profile.id, 'approved')"
                  >
                    启用
                  </button>
                  <button
                    v-if="profile.status !== 'rejected'"
                    class="font-medium text-red-600 hover:text-red-700"
                    @click="openRejectProfile(profile.id)"
                  >
                    暂停
                  </button>
                </div>
              </td>
            </tr>
            <tr v-if="profiles.length === 0">
              <td colspan="5" class="px-4 py-8 text-center text-sm text-gray-500">暂无供号用户</td>
            </tr>
          </tbody>
        </table>
        <Pagination v-if="profileTotal > pageSize" v-model:page="profilePage" :total="profileTotal" :page-size="pageSize" :show-page-size-selector="false" />
      </div>

      <div class="flex justify-end">
        <RouterLink to="/admin/supplier-settlements" class="workspace-tool">月度对账 <ArrowRight /></RouterLink>
      </div>
    </div>

    <!-- Suspend / Reject Profile Dialog -->
    <BaseDialog :show="showRejectProfileDialog" title="暂停供号权限" @close="closeRejectProfileDialog">
      <div class="space-y-4">
        <p class="text-sm text-gray-500 dark:text-dark-400">暂停后该用户将无法新增供号，历史跑量与月度结算单不受影响。</p>
        <textarea v-model="rejectProfileReason" class="input min-h-[120px]" placeholder="请输入暂停原因" />
      </div>
      <template #footer>
        <div class="flex justify-end gap-2">
          <button class="btn btn-secondary" @click="closeRejectProfileDialog">取消</button>
          <button class="btn btn-primary" :disabled="!rejectProfileReason.trim()" @click="submitRejectProfile">确认暂停</button>
        </div>
      </template>
    </BaseDialog>

    <!-- Account Detail & Custom Dispatch Dialog -->
    <BaseDialog
      :show="!!selectedAccount"
      :title="selectedAccount ? `供号详情 #${selectedAccount.id}` : '供号详情'"
      width="wide"
      :z-index="40"
      @close="selectedAccount = null"
    >
      <div v-if="selectedAccount" class="space-y-5">
        <div class="grid gap-4 md:grid-cols-3">
          <div>
            <div class="text-xs font-medium text-gray-500 dark:text-dark-400">账号</div>
            <div class="mt-1 text-sm font-medium text-gray-900 dark:text-white">{{ selectedAccount.name }}</div>
            <div class="mt-1 text-xs text-gray-500 dark:text-dark-400">{{ platformLabel(selectedAccount.platform) }} / {{ sourceLabel(selectedAccount) }}</div>
          </div>
          <div>
            <div class="text-xs font-medium text-gray-500 dark:text-dark-400">供号用户</div>
            <div class="mt-1 text-sm font-medium text-gray-900 dark:text-white">{{ selectedAccount.supplier?.user?.username || selectedAccount.supplier?.company_name || '-' }}</div>
            <div class="mt-1 text-xs text-gray-500 dark:text-dark-400">{{ selectedAccount.supplier?.user?.email || '-' }}</div>
            <RouterLink
              v-if="selectedAccount.supplier?.user_id"
              class="mt-1.5 inline-block text-xs font-medium text-primary-600 hover:underline dark:text-primary-400"
              :to="{ path: '/admin/provider-usage', query: { user_id: selectedAccount.supplier.user_id } }"
            >
              查看用户跑量 ↗
            </RouterLink>
          </div>
          <div>
            <div class="text-xs font-medium text-gray-500 dark:text-dark-400">池与运行状态</div>
            <div class="mt-2 flex flex-wrap gap-2">
              <span
                class="rounded-full px-2.5 py-1 text-xs font-medium"
                :class="selectedAccount.schedulable ? 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300' : 'bg-blue-100 text-blue-700 dark:bg-blue-900/30 dark:text-blue-300'"
              >
                {{ selectedAccount.schedulable ? '调度池 · 运行中' : '候选池 · 待拿号' }}
              </span>
              <span class="rounded-full px-2.5 py-1 text-xs font-medium" :class="runtimeStatusClass(selectedAccount.status)">
                {{ runtimeStatusLabel(selectedAccount.status) }}
              </span>
            </div>
          </div>
        </div>

        <div v-if="selectedAccount.error_message" class="rounded-lg bg-rose-50 p-3 text-sm text-rose-700 dark:bg-rose-900/20 dark:text-rose-300">
          异常信息：{{ selectedAccount.error_message }}
        </div>

        <div>
          <h3 class="text-sm font-medium text-gray-900 dark:text-white">支持模型</h3>
          <div v-if="selectedAccount.supported_models?.length" class="mt-2 flex flex-wrap gap-1.5">
            <span
              v-for="model in selectedAccount.supported_models"
              :key="model"
              class="rounded-full bg-gray-100 px-2.5 py-1 text-xs text-gray-700 dark:bg-dark-700 dark:text-dark-300"
            >
              {{ model }}
            </span>
          </div>
          <p v-else class="mt-2 text-sm text-gray-500">使用平台默认模型列表</p>
          <p class="mt-2 text-xs text-gray-500">
            并发上限 {{ selectedAccount.concurrency }}
            <span v-if="selectedAccount.supplier_tested_at"> · 连通性验证通过于 {{ formatDateTime(selectedAccount.supplier_tested_at) }}</span>
            <span v-if="selectedAccount.expires_at"> · 授权截止 {{ formatDateTime(new Date(selectedAccount.expires_at * 1000).toISOString()) }}</span>
          </p>
        </div>

        <div class="rounded-lg border border-gray-200 bg-gray-50/70 p-3 dark:border-dark-700 dark:bg-dark-900/30">
          <h3 class="text-sm font-medium text-gray-900 dark:text-white">调度分组与参数</h3>
          <p class="mt-1 text-xs text-gray-500 dark:text-dark-400">
            拿号入调度池时默认绑定 {{ platformLabel(selectedAccount.platform) }} 统一池分组，也可按需勾选其他分组并调整调度优先级或统计倍率。
          </p>
          <div v-if="platformGroups(selectedAccount.platform).length" class="mt-3 flex flex-wrap gap-2">
            <label
              v-for="group in platformGroups(selectedAccount.platform)"
              :key="group.id"
              class="flex cursor-pointer items-center gap-1.5 rounded-lg border border-gray-200 bg-white px-2.5 py-1.5 text-xs dark:border-dark-600 dark:bg-dark-800"
            >
              <input v-model="detailDraft.group_ids" type="checkbox" :value="group.id" class="rounded border-gray-300" />
              <span>{{ group.name }}</span>
              <span class="text-[10px] text-gray-400">{{ group.supplier_profile_id ? '专属' : '统一池' }}</span>
            </label>
          </div>
          <div class="mt-3 grid gap-3 md:grid-cols-2">
            <label class="block">
              <span class="text-xs font-medium text-gray-600 dark:text-dark-300">调度优先级</span>
              <input v-model.number="detailDraft.priority" class="input mt-1" type="number" placeholder="50" />
            </label>
            <label class="block">
              <span class="text-xs font-medium text-gray-600 dark:text-dark-300">成本统计倍率</span>
              <input v-model.number="detailDraft.rate_multiplier" class="input mt-1" type="number" step="0.01" placeholder="1" />
            </label>
          </div>
        </div>
      </div>

      <template #footer>
        <div v-if="selectedAccount" class="flex flex-wrap justify-end gap-2">
          <button class="btn btn-secondary" @click="selectedAccount = null">关闭</button>
          <button
            v-if="!selectedAccount.schedulable"
            class="btn btn-primary"
            :disabled="batchActing"
            @click="dispatchFromDetail"
          >
            {{ batchActing ? '处理中...' : '拿号入调度池' }}
          </button>
          <template v-else>
            <button class="btn btn-secondary" :disabled="batchActing" @click="parkSelected([selectedAccount.id], true)">
              移回候选池
            </button>
            <button class="btn btn-primary" @click="goCreateKey(selectedAccount)">
              <KeyRound :size="14" />调用密钥
            </button>
          </template>
        </div>
      </template>
    </BaseDialog>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { ArrowRight, CheckCircle2, KeyRound, Plus, RefreshCw } from '@lucide/vue'
import { useRoute, useRouter } from 'vue-router'
import AppLayout from '@/components/layout/AppLayout.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Pagination from '@/components/common/Pagination.vue'
import { adminAPI } from '@/api'
import OAuthReview from './components/OAuthReview.vue'
import { useAppStore } from '@/stores'
import type { Account, AdminGroup, ChannelModelPricing } from '@/types'
import type { SupplierProfile, SupplierStatus } from '@/api'
import { perTokenToMTok } from '@/utils/supplierPricing'

type AdminSupplierTab = 'candidate' | 'dispatch' | 'pricing' | 'profiles' | 'oauth'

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
const router = useRouter()
const route = useRoute()

const selectedSupplier = computed(() => {
  const id = Number(route.query.supplier_id)
  return Number.isSafeInteger(id) && id > 0 ? id : undefined
})

const initialTab = (): AdminSupplierTab => {
  const raw = route.query.tab
  if (raw === 'dispatch' || raw === 'oauth' || raw === 'pricing' || raw === 'profiles' || raw === 'candidate') return raw
  return 'candidate'
}

const tab = ref<AdminSupplierTab>(initialTab())
const pageSize = 20

// Pool policy
const autoDispatch = ref(false)
const policySaving = ref(false)

// Accounts list (candidate / dispatch)
const accounts = ref<Account[]>([])
const accountPage = ref(1)
const accountTotal = ref(0)
const accountsLoading = ref(false)
const accountPlatform = ref('')
const accountSearch = ref('')
const selectedAccountIds = ref<number[]>([])
const batchTargetGroupId = ref<number>(0)
const batchActing = ref(false)
const lastBatch = ref<{ ok: boolean; message: string; ids: number[]; state: string } | null>(null)
let accountSeq = 0

// Groups
const allGroups = ref<AdminGroup[]>([])
const groupNameById = computed(() => {
  const map = new Map<number, string>()
  for (const g of allGroups.value) map.set(g.id, g.name)
  return map
})

// Account detail dialog
const selectedAccount = ref<Account | null>(null)
const detailDraft = reactive<{ group_ids: number[]; priority?: number; rate_multiplier?: number }>({
  group_ids: [],
  priority: 50,
  rate_multiplier: 1
})

// Unified pricing tab
const pricingRows = ref<UnifiedPricingRow[]>([])
const pricingLoading = ref(false)
const pricingLoaded = ref(false)
const pricingSaving = ref(false)
const pricingError = ref('')

// Profiles tab
const profiles = ref<SupplierProfile[]>([])
const profilePage = ref(1)
const profileTotal = ref(0)
const profileStatus = ref<SupplierStatus | ''>('')
const showRejectProfileDialog = ref(false)
const rejectProfileId = ref<number | null>(null)
const rejectProfileReason = ref('')
let profileSeq = 0

const allPageSelected = computed(() =>
  accounts.value.length > 0 && accounts.value.every(acc => selectedAccountIds.value.includes(acc.id))
)
const somePageSelected = computed(() =>
  accounts.value.some(acc => selectedAccountIds.value.includes(acc.id))
)

const selectedAccounts = computed(() =>
  accounts.value.filter(acc => selectedAccountIds.value.includes(acc.id))
)

const batchGroupOptions = computed(() => {
  const platforms = new Set(selectedAccounts.value.map(acc => acc.platform))
  if (platforms.size !== 1) return []
  const onlyPlatform = [...platforms][0]
  return platformGroups(onlyPlatform)
})

watch(batchGroupOptions, options => {
  if (!options.some(g => g.id === batchTargetGroupId.value)) {
    batchTargetGroupId.value = 0
  }
})

function switchTab(next: AdminSupplierTab) {
  tab.value = next
  selectedAccountIds.value = []
  lastBatch.value = null
  if (next === 'pricing' && !pricingLoaded.value) {
    void loadUnifiedPricing()
  }
}

function toggleSelectAllPage() {
  if (allPageSelected.value) {
    selectedAccountIds.value = []
  } else {
    selectedAccountIds.value = accounts.value.map(acc => acc.id)
  }
}

function platformLabel(value: string) {
  return ({ anthropic: 'Claude', openai: 'OpenAI', gemini: 'Gemini', antigravity: 'Antigravity' } as Record<string, string>)[value] || value
}

function sourceLabel(account: Account) {
  if (account.type === 'setup-token') return 'Setup Token'
  if (account.connection_kind === 'oauth' || account.type === 'oauth') return 'OAuth'
  if (account.connection_kind === 'api' || account.type === 'apikey') return 'API Key'
  return account.type
}

function runtimeStatusLabel(status?: string) {
  return ({ active: '正常', error: '异常', inactive: '停用' } as Record<string, string>)[status || ''] || (status || '-')
}

function runtimeStatusClass(status?: string) {
  if (status === 'active') return 'bg-green-100 text-green-700 dark:bg-green-900/30 dark:text-green-300'
  if (status === 'error') return 'bg-rose-100 text-rose-700 dark:bg-rose-900/30 dark:text-rose-300'
  return 'bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-dark-300'
}

function profileStatusLabel(status: string) {
  return ({ approved: '已启用', pending: '待审核', rejected: '已暂停' } as Record<string, string>)[status] || status
}

function modelSummary(account: Account) {
  const models = account.supported_models || []
  if (!models.length) return '默认模型'
  if (models.length <= 3) return models.join(', ')
  return `${models.slice(0, 3).join(', ')} 等 ${models.length} 个模型`
}

function accountGroupNames(account: Account): string[] {
  const ids = account.group_ids || []
  return ids.map(id => groupNameById.value.get(id) || `分组 #${id}`)
}

function platformGroups(platform: string) {
  return allGroups.value
    .filter(g => g.status === 'active' && g.platform === platform)
    .sort((a, b) => {
      const aUnified = a.supplier_profile_id ? 1 : 0
      const bUnified = b.supplier_profile_id ? 1 : 0
      if (aUnified !== bUnified) return aUnified - bUnified
      return (a.sort_order ?? 0) - (b.sort_order ?? 0) || a.id - b.id
    })
}

function defaultUnifiedGroupIds(platform: string): number[] {
  const candidate = platformGroups(platform).find(
    g => !g.supplier_profile_id && g.subscription_type === 'standard' && !g.is_exclusive
  )
  return candidate ? [candidate.id] : []
}

function formatDateTime(value?: string | null) {
  if (!value) return '-'
  return new Date(value).toLocaleString()
}

function apiErrorMessage(err: any, fallback: string) {
  return err?.response?.data?.message || err?.response?.data?.detail || err?.message || fallback
}

async function loadPoolPolicy() {
  try {
    const res = await adminAPI.suppliers.getPoolPolicy()
    autoDispatch.value = Boolean(res.auto_dispatch)
  } catch {
    // Keep default
  }
}

async function toggleAutoDispatch() {
  policySaving.value = true
  try {
    const next = !autoDispatch.value
    const res = await adminAPI.suppliers.setPoolPolicy(next)
    autoDispatch.value = Boolean(res.auto_dispatch)
    appStore.showSuccess(autoDispatch.value ? '已开启：新提交账号将直通调度池' : '已切换：新提交账号将先进入候选池')
  } catch (err) {
    appStore.showError(apiErrorMessage(err, '更新入池策略失败'))
  } finally {
    policySaving.value = false
  }
}

async function loadGroups() {
  try {
    allGroups.value = await adminAPI.groups.getAll()
  } catch {
    allGroups.value = []
  }
}

async function loadAccounts() {
  if (tab.value !== 'candidate' && tab.value !== 'dispatch') return
  const seq = ++accountSeq
  accountsLoading.value = true
  try {
    const data = await adminAPI.suppliers.listAccounts(accountPage.value, pageSize, '', selectedSupplier.value, {
      pool: tab.value,
      platform: accountPlatform.value || undefined,
      search: accountSearch.value || undefined
    })
    if (seq !== accountSeq) return
    accountTotal.value = data.total
    if (accountPage.value > 1 && !data.items.length) {
      accountPage.value--
      return
    }
    accounts.value = data.items
    selectedAccountIds.value = selectedAccountIds.value.filter(id => data.items.some(item => item.id === id))
  } catch (err) {
    if (seq === accountSeq) appStore.showError(apiErrorMessage(err, '供号池列表加载失败'))
  } finally {
    if (seq === accountSeq) accountsLoading.value = false
  }
}

function showBatchError(ids: number[], err: unknown) {
  const status = Number((err as { status?: number } | null)?.status)
  const rejected = status >= 400 && status < 500 && status !== 408
  const message = apiErrorMessage(err, '操作未完成，请刷新列表核对')
  lastBatch.value = { ok: false, message, ids, state: rejected ? '整批未提交' : '结果待核对' }
  appStore.showError(message)
}

async function dispatchSelected(ids: number[], custom?: { group_ids?: number[]; priority?: number; rate_multiplier?: number }) {
  if (!ids.length || batchActing.value) return
  ids = [...new Set(ids)]
  batchActing.value = true
  try {
    const groupIds = custom?.group_ids?.length
      ? custom.group_ids
      : batchTargetGroupId.value > 0
        ? [batchTargetGroupId.value]
        : undefined
    const res = await adminAPI.suppliers.dispatchAccounts({
      account_ids: ids,
      group_ids: groupIds,
      priority: custom?.priority,
      rate_multiplier: custom?.rate_multiplier
    })
    selectedAccountIds.value = []
    lastBatch.value = { ok: true, ids, message: '已将 ' + res.updated + ' 个账号加入调度池。', state: '已加入调度池' }
    appStore.showSuccess(`已将 ${res.updated} 个账号拿号加入调度池`)
    await loadAccounts()
    return true
  } catch (err) {
    showBatchError(ids, err)
    await loadAccounts()
  } finally {
    batchActing.value = false
  }
}

async function parkSelected(ids: number[], closeDetail = false) {
  if (!ids.length || batchActing.value) return
  ids = [...new Set(ids)]
  batchActing.value = true
  try {
    const res = await adminAPI.suppliers.parkAccounts(ids)
    selectedAccountIds.value = []
    if (closeDetail) selectedAccount.value = null
    lastBatch.value = { ok: true, ids, message: '已将 ' + res.updated + ' 个账号移回候选池。', state: '已移回候选池' }
    appStore.showSuccess(`已移回候选池（${res.updated} 个）`)
    await loadAccounts()
  } catch (err) {
    showBatchError(ids, err)
    await loadAccounts()
  } finally {
    batchActing.value = false
  }
}

function openAccountDetail(account: Account) {
  const existingGroups = account.group_ids ?? []
  detailDraft.group_ids = existingGroups.length ? [...existingGroups] : defaultUnifiedGroupIds(account.platform)
  detailDraft.priority = account.priority ?? 50
  detailDraft.rate_multiplier = account.rate_multiplier ?? 1
  selectedAccount.value = account
}

async function dispatchFromDetail() {
  if (!selectedAccount.value) return
  const saved = await dispatchSelected([selectedAccount.value.id], {
    group_ids: detailDraft.group_ids,
    priority: detailDraft.priority,
    rate_multiplier: detailDraft.rate_multiplier
  })
  if (saved) selectedAccount.value = null
}

function goCreateKey(account: Account) {
  const group = account.group_ids?.[0]
  if (!group) {
    void router.push({ path: '/keys', query: { pool: 'all' } })
    return
  }
  void router.push({ path: '/keys', query: { group } })
}

// Unified Pricing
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
    pricingError.value = apiErrorMessage(err, '加载统一结算单价失败，请刷新重试')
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
    const msg = apiErrorMessage(err, '保存统一单价失败')
    pricingError.value = msg
    appStore.showError(msg)
  } finally {
    pricingSaving.value = false
  }
}

// Profiles
async function loadProfiles() {
  const seq = ++profileSeq
  try {
    const data = await adminAPI.suppliers.listProfiles(profilePage.value, pageSize, profileStatus.value)
    if (seq !== profileSeq) return
    profileTotal.value = data.total
    if (profilePage.value > 1 && !data.items.length) {
      profilePage.value--
      return
    }
    profiles.value = data.items
  } catch (err) {
    if (seq === profileSeq) appStore.showError(apiErrorMessage(err, '供号用户加载失败'))
  }
}

async function reviewProfile(id: number, nextStatus: SupplierStatus, reviewNote = '') {
  try {
    await adminAPI.suppliers.reviewProfile(id, nextStatus, reviewNote)
    appStore.showSuccess('供号用户状态已更新')
    await loadProfiles()
  } catch (err) {
    appStore.showError(apiErrorMessage(err, '操作失败'))
  }
}

function openRejectProfile(id: number) {
  rejectProfileId.value = id
  rejectProfileReason.value = ''
  showRejectProfileDialog.value = true
}

function closeRejectProfileDialog() {
  showRejectProfileDialog.value = false
  rejectProfileId.value = null
  rejectProfileReason.value = ''
}

async function submitRejectProfile() {
  if (!rejectProfileId.value || !rejectProfileReason.value.trim()) return
  const targetId = rejectProfileId.value
  const reason = rejectProfileReason.value.trim()
  closeRejectProfileDialog()
  await reviewProfile(targetId, 'rejected', reason)
}

onMounted(() => {
  void loadGroups()
  void loadPoolPolicy()
  void loadUnifiedPricing()
})

watch(selectedSupplier, (id) => {
  if (id && tab.value !== 'candidate' && tab.value !== 'dispatch') {
    tab.value = 'candidate'
  }
})
watch(profileStatus, () => { profilePage.value = 1 }, { flush: 'sync' })
watch([tab, accountPlatform, selectedSupplier], () => { accountPage.value = 1 }, { flush: 'sync' })
watch([profileStatus, profilePage], loadProfiles, { immediate: true })
watch([tab, accountPlatform, accountPage, selectedSupplier], loadAccounts, { immediate: true })
</script>
