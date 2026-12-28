<template>
  <AppLayout>
    <div class="space-y-5">
      <WorkspaceHeading :title="t('workspace.supplySubmit')" :description="t('market.supplyForm.subtitle')">
        <button class="workspace-icon" :aria-label="t('common.refresh')" :disabled="loading || busy" @click="loadMarket">
          <RefreshCw :class="{ 'animate-spin': loading }" />
        </button>
        <RouterLink to="/supplier/tasks" class="btn btn-secondary btn-sm">
          <ListChecks :size="15" />{{ t('workspace.tasks') }}
        </RouterLink>
        <RouterLink to="/supplier/accounts" class="btn btn-secondary btn-sm">
          <Database :size="15" />{{ t('workspace.pool') }}
        </RouterLink>
      </WorkspaceHeading>

      <p v-if="paused" class="workspace-box text-sm">
        {{ t('supply.paused') }} <RouterLink class="underline" to="/tickets">{{ t('workspace.tickets') }}</RouterLink>
      </p>

      <div v-if="loading" class="flex justify-center py-12"><LoadingSpinner /></div>
      <EmptyState
        v-else-if="!market"
        :title="t('workspace.loadFailed')"
        :action-text="t('workspace.retry')"
        @action="loadMarket"
      />
      <EmptyState
        v-else-if="!market.offers.length"
        :icon="Upload"
        :title="t('market.paused')"
        :description="t('market.empty')"
      />

      <div v-else class="grid items-start gap-5 lg:grid-cols-[minmax(0,1fr)_340px]">
        <!-- Left column: Supply submission form -->
        <section class="supply-card">
          <form class="space-y-5 text-sm" autocomplete="off" @submit.prevent="handleSubmit">
            <p v-if="!secure" role="alert" class="rounded-lg bg-amber-50 px-3.5 py-2.5 text-xs text-amber-800 dark:bg-amber-950/40 dark:text-amber-300">
              {{ t('supply.https') }}
            </p>

            <fieldset :disabled="busy || paused || !secure" class="min-w-0 space-y-5">
              <!-- 1. Mode switch -->
              <div>
                <label class="supply-label">{{ t('market.supplyForm.modeLabel') }}</label>
                <div class="mt-2 grid gap-2.5 sm:grid-cols-2">
                  <button
                    v-for="m in modes"
                    :key="m.id"
                    type="button"
                    class="mode-option"
                    :aria-pressed="mode === m.id"
                    @click="selectMode(m.id)"
                  >
                    <span class="flex items-center gap-2 font-semibold">
                      <component :is="m.icon" :size="16" />
                      {{ t('market.' + m.id) }}
                      <span class="mode-badge">{{ modeChannelCount(m.id) }}</span>
                      <Check v-if="mode === m.id" :size="15" class="ml-auto text-primary-600 dark:text-primary-400" />
                    </span>
                    <span class="workspace-caption mt-1.5 block text-left leading-5">{{ t('market.' + m.id + 'Note') }}</span>
                  </button>
                </div>
              </div>

              <!-- 2. Vendor / Channel -->
              <div v-if="!channelsInMode.length" class="rounded-lg border border-dashed p-5 text-center text-sm text-gray-500 dark:border-dark-700 dark:text-dark-400">
                {{ t('market.supplyForm.noChannel') }}
              </div>
              <template v-else>
                <div>
                  <label for="supply-channel-select" class="supply-label">{{ t('market.supplyForm.channelLabel') }}</label>
                  <select
                    id="supply-channel-select"
                    v-model="selectedChannel"
                    class="input mt-2"
                    @change="onChannelChanged"
                  >
                    <option v-for="ch in channelsInMode" :key="ch.name" :value="ch.name">
                      {{ ch.name }} · {{ ch.offers.length }} {{ t('market.model') }} · {{ ch.rateLabel }}
                    </option>
                  </select>

                  <div v-if="activeOffer" class="mt-2.5 rounded-lg bg-gray-50 px-3.5 py-2.5 text-xs dark:bg-dark-800/80">
                    <div class="flex flex-wrap items-center gap-2">
                      <PlatformIcon :platform="activeOffer.platform" size="sm" />
                      <span class="font-medium">{{ activeOffer.channel }}</span>
                      <span class="rounded bg-white px-1.5 py-0.5 text-[11px] text-gray-600 ring-1 ring-gray-200 dark:bg-dark-900 dark:text-dark-300 dark:ring-dark-700">
                        {{ activeOffer.auth === 'project' ? t('market.project') : t('market.' + activeOffer.mode) }}
                      </span>
                      <span v-if="isAzureOffer" class="rounded bg-sky-50 px-1.5 py-0.5 text-[11px] font-medium text-sky-700 ring-1 ring-sky-200 dark:bg-sky-950/50 dark:text-sky-300 dark:ring-sky-800/70">
                        {{ t('market.supplyForm.azureBadge') }}
                      </span>
                      <span class="workspace-caption ml-auto break-all font-mono">{{ activeOffer.base_url }}</span>
                    </div>
                    <p v-if="channelConditions.length" class="mt-1.5 text-amber-700 dark:text-amber-300">
                      {{ t('market.channelNotice') }}：{{ channelConditions.join('；') }}
                    </p>
                    <p v-if="needsReview" class="mt-1 text-amber-700 dark:text-amber-300">
                      {{ t('market.review') }}
                    </p>
                  </div>
                </div>

                <!-- 3. Project OAuth vs Key-based models + credentials -->
                <template v-if="activeOffer?.auth === 'project'">
                  <div>
                    <label class="supply-label" for="supply-project-id">{{ t('market.projectID') }}</label>
                    <input
                      id="supply-project-id"
                      v-model.trim="projectId"
                      required
                      class="input mt-2"
                      pattern="[a-z][a-z0-9\-]{4,28}[a-z0-9]"
                      placeholder="example-project"
                    />
                  </div>
                  <label class="supply-consent">
                    <input v-model="projectConsent" type="checkbox" required class="mt-0.5 rounded" />
                    <span>{{ t('market.consent') }}</span>
                  </label>
                </template>

                <template v-else-if="activeOffer">
                  <SupplyProxyConfig
                    v-if="activeOffer.auth === 'key' || activeOffer.auth === 'refresh_token'"
                    v-model="proxyConfig"
                    :disabled="busy || paused || !secure"
                    id-prefix="supply-submit"
                  />

                  <!-- Models multi-select -->
                  <div>
                    <div class="flex flex-wrap items-center justify-between gap-2">
                      <span class="supply-label">
                        {{ t('market.supplyForm.modelsLabel') }}
                        <span class="workspace-caption ml-1 font-normal">({{ selectedModels.length }} / {{ channelOffers.length }})</span>
                      </span>
                      <div class="flex items-center gap-3 text-xs">
                        <button type="button" class="text-primary-600 hover:underline dark:text-primary-400" @click="selectAllModels">
                          {{ t('market.supplyForm.selectAll') }}
                        </button>
                        <button type="button" class="text-gray-600 hover:underline dark:text-dark-300" @click="selectFirstModel">
                          {{ t('market.supplyForm.selectFirst') }}
                        </button>
                        <button v-if="selectedModels.length" type="button" class="text-gray-500 hover:underline dark:text-dark-400" @click="selectedModels = []">
                          {{ t('market.supplyForm.clear') }}
                        </button>
                      </div>
                    </div>

                    <div v-if="channelOffers.length > 6" class="mt-2">
                      <input
                        v-model.trim="modelFilter"
                        type="search"
                        class="input"
                        :placeholder="t('market.supplyForm.modelsSearch')"
                      />
                    </div>

                    <div class="mt-2 max-h-60 divide-y divide-gray-100 overflow-y-auto rounded-lg border border-gray-200 dark:divide-dark-700 dark:border-dark-700">
                      <label
                        v-for="offer in filteredChannelOffers"
                        :key="offer.model"
                        class="flex cursor-pointer items-center gap-2.5 px-3 py-2 hover:bg-gray-50 dark:hover:bg-dark-800/70"
                      >
                        <input
                          v-model="selectedModels"
                          type="checkbox"
                          class="rounded"
                          :value="offer.model"
                          :disabled="selectedModels.length >= 50 && !selectedModels.includes(offer.model)"
                        />
                        <span class="min-w-0 flex-1 break-all">
                          <span class="font-mono text-xs">{{ offer.model }}</span>
                          <small v-if="offer.condition" class="workspace-caption block">{{ offer.condition }}</small>
                        </span>
                        <span class="shrink-0 text-right text-xs tabular-nums">
                          <span class="font-semibold">{{ formatPercent(offer.discount) }}</span>
                          <span class="ml-1.5 text-emerald-700 dark:text-emerald-400">{{ priceUSD(offer.discount) }}</span>
                        </span>
                      </label>
                    </div>
                    <AntigravityTestModel
                      v-if="activeOffer.auth === 'refresh_token'"
                      v-model="testModel"
                      :models="selectedModels"
                    />
                    <p v-else class="workspace-caption mt-1.5">{{ t('market.limit') }}</p>
                  </div>

                  <!-- Name / prefix -->
                  <div>
                    <label for="supply-name" class="supply-label">{{ t('market.supplyForm.nameLabel') }}</label>
                    <input
                      id="supply-name"
                      v-model.trim="accountName"
                      class="input mt-2"
                      maxlength="80"
                      required
                      :placeholder="t('market.supplyForm.namePlaceholder')"
                    />
                    <p v-if="submissionItems.length > 1" class="workspace-caption mt-1">
                      {{ t('market.supplyForm.nameBatchHint') }}
                    </p>
                  </div>

                  <GeminiSupplyAuthorization v-if="activeOffer.auth === 'gemini_oauth'" :key="activeOffer.channel"
                    v-model="geminiGrant" :channel="activeOffer.channel" />

                  <AntigravitySupplyAuthorization v-if="activeOffer.auth === 'refresh_token'" :key="activeOffer.channel"
                    v-model="antigravityGrant" v-model:method="antigravityMethod"
                    :channel="activeOffer.channel" :proxy-config="proxyConfig">
                    <div>
                      <label for="supply-refresh-token" class="supply-label">{{ t('market.antigravityRefreshToken') }}</label>
                      <textarea
                        id="supply-refresh-token"
                        v-model="refreshToken"
                        rows="3"
                        required
                        autocomplete="off"
                        autocapitalize="off"
                        spellcheck="false"
                        class="input mt-2 font-mono text-xs leading-6 masked-textarea"
                        maxlength="82000"
                        :placeholder="t('market.antigravityRefreshTokenPlaceholder')"
                      />
                      <p class="workspace-caption mt-1.5">{{ t('market.antigravityBatch', { count: refreshRows.size }) }}</p>
                      <p class="workspace-caption mt-1">{{ t('market.rtHelp') }}</p>
                      <p v-if="refreshRows.size > 1" class="mt-1.5 text-xs font-medium" aria-live="polite">
                        {{ t(proxyConfig.mode === 'custom' ? 'market.rtBatchCustom' : 'market.rtBatchSystem', { count: refreshRows.size }) }}
                      </p>
                      <p v-if="refreshRows.size > maxBatchKeys" role="alert" class="text-xs text-rose-600">{{ t('market.rtLimit') }}</p>
                    </div>
                  </AntigravitySupplyAuthorization>
                  <!-- Azure Resource Endpoint (when channel uses Azure dynamic template) -->
                  <div v-if="isAzureOffer" class="space-y-2">
                    <div class="flex flex-wrap items-center justify-between gap-2">
                      <label for="supply-azure-endpoint" class="supply-label">{{ t('market.supplyForm.azureEndpointLabel') }}</label>
                      <span class="workspace-caption">{{ t('market.supplyForm.azureEndpointOptionalTag') }}</span>
                    </div>
                    <input
                      id="supply-azure-endpoint"
                      v-model.trim="azureEndpoint"
                      type="url"
                      autocomplete="off"
                      autocapitalize="off"
                      spellcheck="false"
                      class="input font-mono text-xs"
                      :placeholder="t(azurePlatform === 'anthropic' ? 'market.supplyForm.azureEndpointAnthropicPlaceholder' : 'market.supplyForm.azureEndpointOpenAIPlaceholder')"
                    />
                    <p v-if="azureEndpointResult.ok" class="text-xs text-emerald-700 dark:text-emerald-400">
                      {{ t('market.supplyForm.azureNormalizedPreview', { url: azureEndpointResult.normalized }) }}
                    </p>
                    <p v-else-if="azureEndpoint.trim()" role="alert" class="text-xs text-rose-600 dark:text-rose-400">
                      {{ azureEndpointErrorText(azureEndpointResult.reason) }}
                    </p>
                    <div class="space-y-1 rounded-lg bg-sky-50/70 px-3 py-2 text-xs leading-5 text-sky-900 dark:bg-sky-950/30 dark:text-sky-200">
                      <p>{{ t(azurePlatform === 'anthropic' ? 'market.supplyForm.azureAnthropicGuide' : 'market.supplyForm.azureOpenAIGuide') }}</p>
                      <p class="text-sky-800/85 dark:text-sky-300/85">{{ t('market.supplyForm.azureBatchHint') }}</p>
                    </div>
                  </div>

                  <!-- Multi-line batch API Keys -->
                  <div v-if="activeOffer.auth === 'key'">
                    <div class="flex flex-wrap items-center justify-between gap-2">
                      <label for="supply-keys" class="supply-label">{{ t(isAzureOffer ? 'market.supplyForm.azureKeysLabel' : 'market.supplyForm.keysLabel') }}</label>
                      <button
                        type="button"
                        class="inline-flex items-center gap-1 text-xs text-gray-500 hover:text-gray-800 dark:text-dark-400 dark:hover:text-dark-200"
                        @click="showKeys = !showKeys"
                      >
                        <component :is="showKeys ? EyeOff : Eye" :size="14" />
                        {{ t(showKeys ? 'market.supplyForm.hideKeys' : 'market.supplyForm.showKeys') }}
                      </button>
                    </div>
                    <textarea
                      id="supply-keys"
                      v-model="keysInput"
                      rows="4"
                      autocomplete="off"
                      autocapitalize="off"
                      spellcheck="false"
                      class="input mt-2 font-mono text-xs leading-6"
                      :class="{ 'masked-textarea': !showKeys }"
                      :placeholder="isAzureOffer
                        ? t(azurePlatform === 'anthropic' ? 'market.supplyForm.azureClaudeKeysPlaceholder' : 'market.supplyForm.azureKeysPlaceholder')
                        : t('market.supplyForm.keysPlaceholder')"
                    />
                    <div class="mt-1.5 flex flex-wrap items-center justify-between gap-2 text-xs">
                      <span class="workspace-caption">
                        {{ t(activeOffer.mode === 'subscription' && activeOffer.platform === 'openai' ? 'market.openAISubscriptionHint' : 'market.keyHint') }}
                      </span>
                      <span
                        class="shrink-0 font-medium tabular-nums"
                        :class="submissionItems.length > maxBatchKeys || hasInvalidBatchItems ? 'text-rose-600 dark:text-rose-400' : 'text-gray-600 dark:text-dark-300'"
                      >
                        {{ t('market.supplyForm.keysCount', { count: submissionItems.length }) }}
                      </span>
                    </div>
                    <p v-if="submissionItems.length > 1" class="mt-1.5 text-xs font-medium text-gray-700 dark:text-dark-200" aria-live="polite">
                      {{ t(proxyConfig.mode === 'custom' ? 'supplyProxy.batchCustom' : 'supplyProxy.batchSystem', { count: submissionItems.length }) }}
                    </p>
                    <p v-if="batchDuplicates > 0" class="mt-1 text-xs text-amber-600 dark:text-amber-400">
                      {{ t('market.supplyForm.duplicateRemoved', { count: batchDuplicates }) }}
                    </p>
                    <p v-if="submissionItems.length > maxBatchKeys" class="mt-1 text-xs text-rose-600 dark:text-rose-400">
                      {{ t('market.supplyForm.keysLimit') }}
                    </p>
                    <p v-else-if="isAzureOffer && parsedAzureBatch.missingEndpoint" class="mt-1 text-xs text-rose-600 dark:text-rose-400">
                      {{ t('market.supplyForm.azureErrorMissing') }}
                    </p>
                    <p v-else-if="isAzureOffer && parsedAzureBatch.invalidEndpoint" class="mt-1 text-xs text-rose-600 dark:text-rose-400">
                      {{ t('market.supplyForm.azureBatchInvalidEndpoint') }}
                    </p>
                    <p v-else-if="hasInvalidKeyLength" class="mt-1 text-xs text-rose-600 dark:text-rose-400">
                      {{ t('market.supplyForm.invalidKeyLength') }}
                    </p>
                  </div>

                  <!-- Expiry + Notes -->
                  <div class="grid gap-4 sm:grid-cols-2">
                    <div>
                      <label for="supply-expiry" class="supply-label">{{ t('market.until') }}</label>
                      <input id="supply-expiry" v-model="expiry" type="datetime-local" class="input mt-2" />
                    </div>
                    <div>
                      <div class="flex items-center justify-between">
                        <label for="supply-notes" class="supply-label">{{ t('market.supplyForm.notesLabel') }}</label>
                        <span class="workspace-caption tabular-nums">{{ notes.length }} / 255</span>
                      </div>
                      <input
                        id="supply-notes"
                        v-model="notes"
                        type="text"
                        maxlength="255"
                        class="input mt-2"
                        :placeholder="t('market.supplyForm.notesPlaceholder')"
                      />
                    </div>
                  </div>

                  <!-- Consent -->
                  <label class="supply-consent">
                    <input v-model="accepted" type="checkbox" required class="mt-0.5 rounded" />
                    <span>{{ t(activeOffer.auth === 'refresh_token' ? 'market.antigravityConsent' : activeOffer.auth === 'gemini_oauth' ? 'market.geminiConsent' : 'market.accept') }}</span>
                  </label>
                </template>
              </template>
            </fieldset>

            <p v-if="error" role="alert" class="rounded-lg bg-rose-50 px-3.5 py-2.5 text-sm text-rose-600 dark:bg-rose-950/30 dark:text-rose-400">
              {{ error }}
            </p>

            <!-- Submit Footer -->
            <div v-if="activeOffer" class="flex flex-wrap items-center justify-between gap-3 border-t border-gray-100 pt-4 dark:border-dark-700">
              <div class="flex flex-wrap items-center gap-3 text-xs">
                <button v-if="market && !market.configured && !paused" type="button" class="btn btn-secondary btn-sm" @click="legacy = true">
                  {{ t('market.legacy') }}
                </button>
                <button v-if="!paused" type="button" class="text-gray-500 underline hover:text-gray-800 dark:text-dark-400" @click="identity = true">
                  {{ t('market.identity') }}
                </button>
              </div>
              <button type="submit" class="btn btn-primary" :disabled="!canSubmit">
                <Upload v-if="!busy" :size="15" />
                {{ submitLabel }}
              </button>
            </div>
          </form>

          <!-- Batch / Submission results panel -->
          <div v-if="results.length" class="mt-5 space-y-3 border-t border-gray-100 pt-5 dark:border-dark-700">
            <div class="flex flex-wrap items-center justify-between gap-2">
              <h3 class="text-sm font-semibold">
                {{ t('market.supplyForm.batchResultsTitle', { ok: succeededCount, fail: failedCount }) }}
              </h3>
              <div class="flex items-center gap-2">
                <button v-if="failedCount > 0 && !busy && activeOffer?.auth === 'key'" type="button" class="btn btn-secondary btn-sm" @click="keepFailedOnly">
                  {{ t('market.supplyForm.keepFailed') }}
                </button>
                <RouterLink v-if="succeededCount > 0 && !busy" to="/supplier/accounts" class="btn btn-primary btn-sm">
                  {{ t('market.supplyForm.viewMyAccounts') }}
                </RouterLink>
              </div>
            </div>
            <ul class="divide-y divide-gray-100 rounded-lg border border-gray-200 text-xs dark:divide-dark-700 dark:border-dark-700">
              <li v-for="(item, idx) in results" :key="idx" class="flex flex-wrap items-center justify-between gap-2 px-3 py-2.5">
                <div class="min-w-0">
                  <span class="font-medium">{{ item.name }}</span>
                  <span class="workspace-caption ml-2 font-mono">{{ item.masked }}</span>
                  <span v-if="item.endpointHost" class="workspace-caption ml-2 font-mono">{{ item.endpointHost }}</span>
                </div>
                <span
                  v-if="item.status === 'ok'"
                  class="rounded-full bg-emerald-100 px-2 py-0.5 font-medium text-emerald-700 dark:bg-emerald-900/40 dark:text-emerald-300"
                >
                  {{ t('market.supplyForm.batchStatusOk', { id: item.accountId }) }}
                </span>
                <span v-else class="text-rose-600 dark:text-rose-400">
                  {{ item.message || t('market.supplyForm.batchStatusFail') }}
                </span>
              </li>
            </ul>
          </div>
        </section>

        <!-- Right column: Sticky "本次填写" Summary Card -->
        <aside class="supply-card lg:sticky lg:top-16">
          <h2 class="text-sm font-semibold">{{ t('market.supplyForm.summaryTitle') }}</h2>
          <dl class="mt-4 space-y-3 text-sm">
            <div class="summary-row">
              <dt>{{ t('market.supplyForm.summaryMode') }}</dt>
              <dd class="font-medium">{{ t('market.' + mode) }}</dd>
            </div>
            <div class="summary-row">
              <dt>{{ t('market.supplyForm.summaryChannel') }}</dt>
              <dd class="flex items-center justify-end gap-1.5 font-medium">
                <PlatformIcon v-if="activeOffer" :platform="activeOffer.platform" size="sm" />
                <span>{{ activeOffer?.channel || t('market.supplyForm.summaryEmpty') }}</span>
              </dd>
            </div>
            <div v-if="activeOffer?.auth === 'key' || activeOffer?.auth === 'refresh_token'" class="summary-row" aria-live="polite">
              <dt>{{ t('supplyProxy.title') }}</dt>
              <dd class="font-medium">
                {{ t(proxyConfig.mode === 'custom' ? 'supplyProxy.custom' : 'supplyProxy.system') }}
                <template v-if="proxyConfig.mode === 'custom'">
                  <span v-if="proxySummary" class="workspace-caption block break-all font-mono">{{ proxySummary }}</span>
                  <span v-else class="block text-xs text-amber-700 dark:text-amber-300">{{ t('supplyProxy.incomplete') }}</span>
                </template>
              </dd>
            </div>
            <div class="summary-row">
              <dt>{{ t('market.supplyForm.summaryModels') }}</dt>
              <dd class="font-medium tabular-nums">
                {{ activeOffer?.auth === 'project' ? channelOffers.length : selectedModels.length }}
              </dd>
            </div>
            <div v-if="previewModels.length" class="flex flex-wrap gap-1.5">
              <span v-for="m in previewModels" :key="m" class="model-pill">{{ m }}</span>
              <span v-if="overflowModelCount > 0" class="model-pill muted">+{{ overflowModelCount }}</span>
            </div>
            <div class="summary-row">
              <dt>{{ t('market.supplyForm.summaryDiscount') }}</dt>
              <dd class="font-semibold tabular-nums">{{ discountSummary }}</dd>
            </div>
            <div class="summary-row">
              <dt>{{ t('market.supplyForm.summaryPerDollar') }}</dt>
              <dd class="font-semibold tabular-nums text-emerald-700 dark:text-emerald-400">{{ perDollarSummary }}</dd>
            </div>
            <div class="summary-row">
              <dt>{{ t('market.supplyForm.summaryQuantity') }}</dt>
              <dd class="font-medium tabular-nums">
                {{ activeOffer?.auth === 'project'
                  ? t('market.supplyForm.summaryQuantityProject')
                  : activeOffer?.auth === 'refresh_token'
                    ? (antigravityMethod === 'rt' ? refreshRows.size : 1)
                    : activeOffer?.auth === 'gemini_oauth' ? 1
                    : t('market.supplyForm.summaryQuantityKeys', { count: submissionItems.length }) }}
              </dd>
            </div>
            <div class="summary-row">
              <dt>{{ t('market.supplyForm.summaryNotes') }}</dt>
              <dd class="max-w-[180px] truncate text-right">{{ notes.trim() || t('market.supplyForm.summaryEmpty') }}</dd>
            </div>
            <div v-if="activeOffer" class="border-t border-gray-100 pt-3 dark:border-dark-700">
              <dt class="workspace-caption">{{ t('market.supplyForm.summaryEndpoint') }}</dt>
              <dd class="mt-1 break-all font-mono text-xs text-gray-700 dark:text-dark-300">{{ summaryEndpointDisplay }}</dd>
            </div>
          </dl>

          <div class="mt-4 flex items-start gap-2 rounded-lg bg-gray-50 p-3 text-xs leading-5 text-gray-600 dark:bg-dark-800/80 dark:text-dark-300">
            <ShieldCheck :size="15" class="mt-0.5 shrink-0 text-emerald-600 dark:text-emerald-400" />
            <span>{{ t('market.supplyForm.summaryTip') }}</span>
          </div>
        </aside>
      </div>

      <SupplyConnectionDialog
        v-if="identity || legacy"
        :identity-only="identity"
        :account="null"
        initial-platform=""
        @submitted="onLegacyDone"
        @linked="onLegacyDone"
        @close="identity = legacy = false"
      />
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { Check, Cloud, Database, Eye, EyeOff, KeyRound, ListChecks, RefreshCw, ShieldCheck, Upload } from '@lucide/vue'
import AppLayout from '@/components/layout/AppLayout.vue'
import WorkspaceHeading from '@/components/workspace/WorkspaceHeading.vue'
import PlatformIcon from '@/components/common/PlatformIcon.vue'
import EmptyState from '@/components/common/EmptyState.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import SupplyConnectionDialog from './components/SupplyConnectionDialog.vue'
import AntigravityTestModel from './components/AntigravityTestModel.vue'
import AntigravitySupplyAuthorization from './components/AntigravitySupplyAuthorization.vue'
import GeminiSupplyAuthorization from './components/GeminiSupplyAuthorization.vue'
import SupplyProxyConfig from './components/SupplyProxyConfig.vue'
import { formatPercent, priceUSD, supplyCatalogAPI, type AntigravityGrant, type ProjectGrant, type SupplyMarket, type SupplyMode, type SupplyOffer } from '@/api/supplyCatalog'
import { supplierAPI, type SupplierAccountInput } from '@/api/supplier'
import { beginProjectOAuth } from '@/utils/supplyOAuth'
import {
  antigravitySupplyErrorKey,
  buildSupplierProxyPayload,
  createDefaultProxyConfig,
  formatProxyConfigSummary,
  isProxyConfigReady,
  type SupplyProxyConfigValue
} from '@/utils/supplyProxy'
import {
  formatAzureEndpointHost,
  isAzureEndpointTemplate,
  normalizeAzureEndpointInput,
  parseAzureSupplyLines,
  type AzurePlatform
} from '@/utils/supplyAzure'
import { useAppStore, useAuthStore } from '@/stores'
import { useWorkloadStore } from '@/stores/workload'

interface BatchSubmissionItem {
  key: string
  retryLine: string
  masked: string
  endpointHost?: string
  name: string
  status: 'ok' | 'error'
  accountId?: number
  message?: string
}

const maxBatchKeys = 20
const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const app = useAppStore()
const auth = useAuthStore()
const workload = useWorkloadStore()

const secure = window.isSecureContext
const paused = computed(() => !!auth.user?.supplier_status && !auth.user.has_supplier_access && auth.user.supplier_status !== 'approved')
const modes = [{ id: 'api', icon: KeyRound }, { id: 'subscription', icon: Cloud }] as const

const loading = ref(true)
const market = ref<SupplyMarket>()
const mode = ref<SupplyMode>(route.query.mode === 'subscription' ? 'subscription' : 'api')
const selectedChannel = ref(typeof route.query.channel === 'string' ? route.query.channel : '')
const selectedModels = ref<string[]>([])
const modelFilter = ref('')
const accountName = ref('')
const azureEndpoint = ref('')
const keysInput = ref('')
const antigravityMethod = ref<'google' | 'rt'>('google')
const antigravityGrant = ref<AntigravityGrant>()
const testModel = ref('')
const refreshToken = ref('')
const geminiGrant = ref<ProjectGrant>()
const pendingRows = new Map<string, { line: number; grant?: string }>()
const refreshRows = computed(() => {
  const rows = new Map<string, number>()
  refreshToken.value.split(/\r\n?|\n/).forEach((raw, index) => {
    const token = raw.trim()
    if (token && !rows.has(token)) rows.set(token, index + 1)
  })
  return rows
})
const showKeys = ref(false)
const expiry = ref('')
const notes = ref('')
const proxyConfig = ref<SupplyProxyConfigValue>(createDefaultProxyConfig('system'))
const accepted = ref(false)
const projectId = ref('')
const projectConsent = ref(false)

const busy = ref(false)
const progress = ref({ current: 0, total: 0 })
const error = ref('')
const results = ref<BatchSubmissionItem[]>([])
const identity = ref(false)
const legacy = ref(false)
let disposed = false

function offersForMode(m: SupplyMode) {
  return market.value?.offers.filter(q => q.mode === m) || []
}

function modeChannelCount(m: SupplyMode) {
  return new Set(offersForMode(m).map(q => q.channel)).size
}

const channelsInMode = computed(() => {
  const map = new Map<string, SupplyOffer[]>()
  for (const offer of offersForMode(mode.value)) {
    const list = map.get(offer.channel) ?? []
    list.push(offer)
    map.set(offer.channel, list)
  }
  return Array.from(map.entries()).map(([name, offers]) => {
    const discounts = offers.map(o => o.discount)
    const min = Math.min(...discounts)
    const max = Math.max(...discounts)
    const rateLabel = min === max ? formatPercent(min) : `${formatPercent(min)} ~ ${formatPercent(max)}`
    return { name, offers, rateLabel }
  })
})

const channelOffers = computed(() => channelsInMode.value.find(c => c.name === selectedChannel.value)?.offers ?? [])
const activeOffer = computed(() => channelOffers.value[0])
const isAzureOffer = computed(() => isAzureEndpointTemplate(activeOffer.value?.base_url))
const azurePlatform = computed<AzurePlatform>(() => activeOffer.value?.platform === 'anthropic' ? 'anthropic' : 'openai')
const azureEndpointResult = computed(() => normalizeAzureEndpointInput(azureEndpoint.value, azurePlatform.value))
const filteredChannelOffers = computed(() => {
  const q = modelFilter.value.trim().toLowerCase()
  if (!q) return channelOffers.value
  return channelOffers.value.filter(o => o.model.toLowerCase().includes(q) || (o.condition || '').toLowerCase().includes(q))
})

const channelConditions = computed(() => Array.from(new Set(channelOffers.value.map(o => o.condition?.trim()).filter((v): v is string => !!v))))

const needsReview = computed(() => {
  if (!activeOffer.value || !market.value) return false
  if (activeOffer.value.mode === 'subscription') return true
  return channelOffers.value.some(q => selectedModels.value.includes(q.model) && (q.condition || market.value!.offers.some(
    other => other.auth === q.auth && other.base_url === q.base_url && other.model.toLowerCase() === q.model.toLowerCase() &&
      (other.discount !== q.discount || JSON.stringify(other.base) !== JSON.stringify(q.base))
  )))
})

const parsedKeys = computed(() => {
  const rawLines = keysInput.value.split(/\r?\n/).map(line => line.trim()).filter(Boolean)
  const seen = new Set<string>()
  const unique: string[] = []
  let duplicates = 0
  for (const line of rawLines) {
    if (seen.has(line)) {
      duplicates++
      continue
    }
    seen.add(line)
    unique.push(line)
  }
  const invalidLength = unique.some(k => k.length < 8 || k.length > 1024)
  return { keys: unique, duplicates, invalidLength }
})

const parsedAzureBatch = computed(() => parseAzureSupplyLines(keysInput.value, azureEndpoint.value, azurePlatform.value))

const submissionItems = computed(() => {
  if (isAzureOffer.value) {
    return parsedAzureBatch.value.items.map(item => ({
      key: item.key,
      baseUrl: item.endpoint,
      host: item.host,
      resource: item.resource,
      retryLine: item.hasInlineEndpoint ? `${item.endpoint} | ${item.key}` : item.key
    }))
  }
  const baseUrl = activeOffer.value?.base_url || ''
  return parsedKeys.value.keys.map(key => ({
    key,
    baseUrl,
    host: '',
    resource: '',
    retryLine: key
  }))
})

const batchDuplicates = computed(() => isAzureOffer.value ? parsedAzureBatch.value.duplicates : parsedKeys.value.duplicates)
const hasInvalidKeyLength = computed(() => isAzureOffer.value ? parsedAzureBatch.value.invalidKeyLength : parsedKeys.value.invalidLength)
const hasInvalidBatchItems = computed(() => {
  if (hasInvalidKeyLength.value) return true
  if (!isAzureOffer.value) return false
  if (azureEndpoint.value.trim() && !azureEndpointResult.value.ok) return true
  return parsedAzureBatch.value.missingEndpoint || parsedAzureBatch.value.invalidEndpoint
})

const summaryEndpointDisplay = computed(() => {
  if (!activeOffer.value) return ''
  if (!isAzureOffer.value) return activeOffer.value.base_url
  const distinct = parsedAzureBatch.value.distinctEndpoints
  if (distinct.length > 1) {
    return t('market.supplyForm.azureSummaryMulti', { count: distinct.length })
  }
  if (distinct.length === 1) return distinct[0]
  if (azureEndpointResult.value.ok) return azureEndpointResult.value.normalized
  return t('market.supplyForm.azureSummaryPending')
})

function azureEndpointErrorText(reason?: 'empty' | 'https' | 'host' | 'invalid') {
  if (reason === 'https') return t('market.supplyForm.azureErrorHttps')
  if (reason === 'host') {
    return t(azurePlatform.value === 'anthropic' ? 'market.supplyForm.azureErrorHostAnthropic' : 'market.supplyForm.azureErrorHostOpenAI')
  }
  return t('market.supplyForm.azureErrorInvalid')
}

const selectedOfferObjects = computed(() => {
  if (!channelOffers.value.length) return []
  if (activeOffer.value?.auth === 'project') return channelOffers.value
  return channelOffers.value.filter(o => selectedModels.value.includes(o.model))
})

const previewModels = computed(() => {
  const list = activeOffer.value?.auth === 'project' ? channelOffers.value.map(o => o.model) : selectedModels.value
  return list.slice(0, 4)
})
const overflowModelCount = computed(() => {
  const total = activeOffer.value?.auth === 'project' ? channelOffers.value.length : selectedModels.value.length
  return Math.max(0, total - 4)
})

const discountSummary = computed(() => {
  const list = selectedOfferObjects.value
  if (!list.length) return '—'
  const min = Math.min(...list.map(o => o.discount))
  const max = Math.max(...list.map(o => o.discount))
  return min === max ? formatPercent(min) : `${formatPercent(min)} ~ ${formatPercent(max)}`
})

const perDollarSummary = computed(() => {
  const list = selectedOfferObjects.value
  if (!list.length) return '—'
  const min = Math.min(...list.map(o => o.discount))
  const max = Math.max(...list.map(o => o.discount))
  return min === max ? priceUSD(min) : `${priceUSD(min)} ~ ${priceUSD(max)}`
})

const proxySummary = computed(() => formatProxyConfigSummary(proxyConfig.value))

const canSubmit = computed(() => {
  if (busy.value || paused.value || !secure || !activeOffer.value) return false
  if (activeOffer.value.auth === 'project') {
    return projectConsent.value && /^[a-z][a-z0-9-]{4,28}[a-z0-9]$/.test(projectId.value)
  }
  if (activeOffer.value.auth === 'gemini_oauth') {
    return accepted.value && !!accountName.value && selectedModels.value.length > 0 && !!geminiGrant.value
  }
  if (activeOffer.value.auth === 'refresh_token') {
    return (
      accepted.value &&
      !!accountName.value &&
      selectedModels.value.length > 0 &&
      isProxyConfigReady(proxyConfig.value) &&
      (antigravityMethod.value === 'google' ? !!antigravityGrant.value : refreshRows.value.size > 0 && refreshRows.value.size <= maxBatchKeys)
    )
  }
  return (
    accepted.value &&
    !!accountName.value &&
    selectedModels.value.length > 0 &&
    submissionItems.value.length > 0 &&
    submissionItems.value.length <= maxBatchKeys &&
    !hasInvalidBatchItems.value &&
    isProxyConfigReady(proxyConfig.value)
  )
})

const submitLabel = computed(() => {
  if (busy.value) {
    if (progress.value.total > 1) {
      return t('market.supplyForm.submitting', { current: progress.value.current, total: progress.value.total })
    }
    return t('market.testing')
  }
  if (activeOffer.value?.auth === 'project') return t('market.authorize')
  if (activeOffer.value?.auth === 'refresh_token' && antigravityMethod.value === 'rt' && refreshRows.value.size > 1) {
    return t('market.supplyForm.submitBatch', { count: refreshRows.value.size })
  }
  if (activeOffer.value?.auth === 'refresh_token' || activeOffer.value?.auth === 'gemini_oauth') return t('market.join')
  if (submissionItems.value.length > 1) {
    return t('market.supplyForm.submitBatch', { count: submissionItems.value.length })
  }
  return t('market.supplyForm.submitSingle')
})

const succeededCount = computed(() => results.value.filter(r => r.status === 'ok').length)
const failedCount = computed(() => results.value.filter(r => r.status === 'error').length)

function maskKey(key: string) {
  if (key.length <= 10) return `${key.slice(0, 2)}***${key.slice(-2)}`
  return `${key.slice(0, 6)}***${key.slice(-4)}`
}

function clearSubmission() {
  testModel.value = ''
  keysInput.value = refreshToken.value = projectId.value = ''
  projectConsent.value = accepted.value = showKeys.value = false
  results.value = []
  pendingRows.clear()
}

function syncChannelDefaults(preferredModel?: string) {
  clearSubmission()
  antigravityMethod.value = route.query.auth === 'rt' ? 'rt' : 'google'
  const list = channelsInMode.value
  if (!list.length) {
    selectedChannel.value = ''
    selectedModels.value = []
    accountName.value = ''
    return
  }
  if (!list.some(c => c.name === selectedChannel.value)) {
    selectedChannel.value = list[0].name
  }
  const offers = channelOffers.value
  modelFilter.value = ''
  accepted.value = false
  if (preferredModel && offers.some(o => o.model === preferredModel)) {
    selectedModels.value = [preferredModel]
  } else {
    selectedModels.value = offers.slice(0, Math.min(offers.length, 50)).map(o => o.model)
  }
  accountName.value = selectedChannel.value
}

function selectMode(next: SupplyMode) {
  if (mode.value === next) return
  mode.value = next
  selectedChannel.value = ''
  azureEndpoint.value = ''
  refreshToken.value = ''
  error.value = ''
  syncChannelDefaults()
}

function onChannelChanged() {
  error.value = ''
  azureEndpoint.value = ''
  refreshToken.value = ''
  syncChannelDefaults()
}

function selectAllModels() {
  selectedModels.value = channelOffers.value.slice(0, 50).map(o => o.model)
}

function selectFirstModel() {
  if (channelOffers.value.length) selectedModels.value = [channelOffers.value[0].model]
}

watch(antigravityMethod, () => {
  for (const row of pendingRows.values()) {
    if (row.grant) void supplyCatalogAPI.cancelProject(row.grant).catch(() => {})
  }
  pendingRows.clear()
  refreshToken.value = error.value = ''
  results.value = []
  accepted.value = false
})

watch(proxyConfig, () => {
  if (activeOffer.value?.auth !== 'refresh_token') return
  for (const row of pendingRows.values()) row.grant = undefined
  error.value = ''
}, { deep: true })

watch([selectedModels, testModel], () => { accepted.value = false }, { deep: true })

async function loadMarket() {
  loading.value = true
  error.value = ''
  try {
    const data = await supplyCatalogAPI.market()
    if (disposed) return
    market.value = data
    const queryMode = route.query.mode === 'api' || route.query.mode === 'subscription' ? route.query.mode : undefined
    const queryChannel = typeof route.query.channel === 'string' ? route.query.channel : ''
    const queryModel = typeof route.query.model === 'string' ? route.query.model : ''

    if (queryMode) {
      mode.value = queryMode
    } else if (!offersForMode(mode.value).length && data.offers.length) {
      mode.value = data.offers[0].mode
    }
    if (queryChannel) selectedChannel.value = queryChannel
    syncChannelDefaults(queryModel)
  } catch {
    if (!disposed) market.value = undefined
  } finally {
    if (!disposed) loading.value = false
  }
}

async function submitSubscriptions(offer: SupplyOffer, revision: number, until: number | null) {
  const antigravity = offer.auth === 'refresh_token'
  const rt = antigravity && antigravityMethod.value === 'rt'
  const proxy = antigravity ? buildSupplierProxyPayload(proxyConfig.value) : null
  if (antigravity && !proxy) {
    error.value = t('supplyProxy.incomplete')
    return
  }
  const rows = rt ? refreshRows.value : new Map([['', 1]])
  const failed: string[] = []
  busy.value = true
  results.value = []
  progress.value = { current: 0, total: rows.size }
  try {
    for (const [token, line] of rows) {
      if (disposed) return
      progress.value.current++
      const row = pendingRows.get(token) ?? { line }
      const name = rows.size > 1 || pendingRows.has(token)
        ? accountName.value.slice(0, 73) + ' #' + row.line
        : accountName.value
      const masked = rt ? '#' + row.line : antigravity ? 'Antigravity' : 'Gemini'
      try {
        if (rt && proxy && !row.grant) {
          row.grant = (await supplyCatalogAPI.startAntigravity(offer.channel, token, true, proxy)).grant_id
        }
        if (disposed) return
        const grant = rt ? row.grant : (antigravity ? antigravityGrant.value : geminiGrant.value)?.grant_id
        if (!grant) throw new Error()
        const payload: SupplierAccountInput = {
          supply_mode: offer.mode, supply_channel: offer.channel, catalog_revision: revision,
          name, authorized: true, connection_kind: 'oauth', platform: offer.platform,
          type: 'oauth', oauth_grant_id: grant, expires_at: until, supported_models: [...selectedModels.value],
          ...proxy
        }
        const receipt = await supplierAPI.testAccount(antigravity ? { ...payload, test_model: testModel.value } : payload)
        if (disposed) return
        if (!receipt?.test_token) throw new Error()
        const created = await supplierAPI.createAccount({ ...payload, test_token: receipt.test_token })
        if (disposed) return
        pendingRows.delete(token)
        geminiGrant.value = antigravityGrant.value = undefined
        results.value.push({ key: '', retryLine: '', masked, name, status: 'ok', accountId: created?.id })
      } catch (cause) {
        if (disposed) return
        const { reason, message } = cause as { reason?: string; message?: string }
        if (reason === 'SUPPLY_OAUTH_EXPIRED' || reason === 'NO_AVAILABLE_SYSTEM_PROXY') {
          row.grant = undefined
          geminiGrant.value = antigravityGrant.value = undefined
        }
        if (rt) {
          pendingRows.set(token, row)
          failed.push(token)
        }
        const stale = ['SUPPLY_CATALOG_CHANGED', 'SUPPLY_QUOTE_UNAVAILABLE', 'SUPPLY_OAUTH_EXPIRED'].includes(reason || '')
        const proxyError = antigravity && antigravitySupplyErrorKey(reason)
        const safe = (!antigravity || rt) && message && !(token && message.includes(token)) && !(row.grant && message.includes(row.grant)) &&
          !(proxy?.custom_proxy?.password && message.includes(proxy.custom_proxy.password))
        results.value.push({ key: '', retryLine: '', masked, name, status: 'error',
          message: stale ? t('market.expired') : proxyError ? t(proxyError, { model: testModel.value }) : safe ? message : t('market.failed') })
      }
    }
    refreshToken.value = failed.join('\n')
    for (const token of pendingRows.keys()) if (!failed.includes(token)) pendingRows.delete(token)
    if (succeededCount.value) {
      accepted.value = false
      if (auth.user) void workload.refresh(auth.user.id)
      app.showSuccess(t('market.submitted'))
    } else if (rows.size === 1) error.value = results.value[0]?.message || t('market.failed')
  } finally {
    busy.value = false
    progress.value = { current: 0, total: 0 }
  }
}

async function handleSubmit() {
  if (!canSubmit.value || !activeOffer.value || !market.value) return
  error.value = ''
  const offer = activeOffer.value

  if (offer.auth === 'project') {
    busy.value = true
    try {
      const start = await supplyCatalogAPI.startProject(offer.channel, projectId.value)
      if (!disposed) beginProjectOAuth(start, offer.channel, offer.model, market.value.revision)
    } catch {
      if (!disposed) error.value = t('market.failed')
    } finally {
      if (!disposed) busy.value = false
    }
    return
  }

  const until = expiry.value ? Math.floor(Date.parse(expiry.value) / 1000) : null
  if (until !== null && (!Number.isFinite(until) || until <= Date.now() / 1000)) {
    error.value = t('supply.invalidExpiry')
    return
  }

  if (offer.auth === 'refresh_token' || offer.auth === 'gemini_oauth') {
    await submitSubscriptions(offer, market.value.revision, until)
    return
  }
  const proxyPayload = buildSupplierProxyPayload(proxyConfig.value)
  if (!proxyPayload) {
    error.value = t('supplyProxy.incomplete')
    return
  }

  const items = submissionItems.value
  const baseName = accountName.value.trim()
  const noteVal = notes.value.trim()
  busy.value = true
  results.value = []
  progress.value = { current: 0, total: items.length }

  const failedLines: string[] = []
  let okCount = 0

  for (let i = 0; i < items.length; i++) {
    if (disposed) break
    const item = items[i]
    const key = item.key
    const itemName = items.length > 1 ? `${baseName} #${i + 1}` : baseName
    progress.value = { current: i + 1, total: items.length }
    try {
      const payload: SupplierAccountInput = {
        supply_mode: offer.mode,
        supply_channel: offer.channel,
        catalog_revision: market.value.revision,
        name: itemName,
        notes: noteVal ? noteVal : null,
        authorized: true,
        connection_kind: 'api',
        platform: offer.platform,
        type: 'apikey',
        credentials: { base_url: item.baseUrl, api_key: key },
        expires_at: until,
        supported_models: [...selectedModels.value],
        ...proxyPayload
      }
      const receipt = await supplierAPI.testAccount(payload)
      if (!receipt?.test_token) throw new Error()
      payload.test_token = receipt.test_token
      const created = await supplierAPI.createAccount(payload)
      okCount++
      results.value.push({
        key,
        retryLine: item.retryLine,
        masked: maskKey(key),
        endpointHost: isAzureOffer.value ? formatAzureEndpointHost(item.baseUrl) : undefined,
        name: itemName,
        status: 'ok',
        accountId: created?.id
      })
    } catch (cause) {
      const errObj = cause as { reason?: string; message?: string }
      const expired = ['SUPPLY_CATALOG_CHANGED', 'SUPPLY_QUOTE_UNAVAILABLE', 'SUPPLY_OAUTH_EXPIRED'].includes(errObj?.reason || '')
      const rawMsg = expired ? t('market.expired') : errObj?.message
      const proxySecret = proxyPayload.custom_proxy?.password
      const safeMsg = rawMsg && !rawMsg.includes(key) && (!proxySecret || !rawMsg.includes(proxySecret))
        ? rawMsg
        : t('market.failed')
      failedLines.push(item.retryLine)
      results.value.push({
        key,
        retryLine: item.retryLine,
        masked: maskKey(key),
        endpointHost: isAzureOffer.value ? formatAzureEndpointHost(item.baseUrl) : undefined,
        name: itemName,
        status: 'error',
        message: safeMsg
      })
    }
  }

  if (disposed) return
  busy.value = false
  progress.value = { current: 0, total: 0 }

  if (okCount > 0) {
    if (auth.user) void workload.refresh(auth.user.id)
    app.showSuccess(t('market.submitted'))
    if (failedLines.length === 0) {
      keysInput.value = ''
      accepted.value = false
    } else {
      keysInput.value = failedLines.join('\n')
    }
  } else if (items.length === 1 && results.value[0]?.message) {
    error.value = results.value[0].message
  }
}

function keepFailedOnly() {
  keysInput.value = results.value.filter(r => r.status === 'error').map(r => r.retryLine).join('\n')
}

function onLegacyDone() {
  identity.value = legacy.value = false
  if (auth.user) void workload.refresh(auth.user.id)
  void router.push('/supplier/accounts')
}

onMounted(loadMarket)
onBeforeUnmount(() => {
  disposed = true
  clearSubmission()
  proxyConfig.value.password = ''
})
</script>

<style scoped>
.supply-card {
  border: 1px solid var(--line);
  border-radius: 14px;
  background: var(--panel);
  padding: 20px;
}
.supply-label {
  display: block;
  font-size: 13px;
  font-weight: 600;
  color: var(--ink);
}
.mode-option {
  min-width: 0;
  border: 1px solid var(--line);
  border-radius: 12px;
  padding: 12px 14px;
  text-align: left;
  transition: border-color .15s ease, background-color .15s ease;
}
.mode-option:hover,
.mode-option[aria-pressed='true'] {
  border-color: rgb(59 130 246 / 75%);
  background: rgb(59 130 246 / 5%);
}
.mode-badge {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-width: 20px;
  height: 18px;
  padding: 0 6px;
  border-radius: 99px;
  font-size: 11px;
  font-weight: 500;
  background: var(--soft);
  color: var(--muted);
}
.supply-consent {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  cursor: pointer;
  border-radius: 10px;
  background: var(--soft);
  padding: 10px 12px;
  font-size: 12px;
  line-height: 1.6;
  color: var(--muted);
}
.masked-textarea {
  -webkit-text-security: disc;
}
.summary-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}
.summary-row dt {
  color: var(--muted);
  font-size: 13px;
  flex-shrink: 0;
}
.summary-row dd {
  font-size: 13px;
  text-align: right;
  min-width: 0;
}
.model-pill {
  display: inline-block;
  max-width: 100%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  border-radius: 6px;
  background: var(--soft);
  padding: 2px 7px;
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
  font-size: 11px;
}
.model-pill.muted {
  color: var(--muted);
  font-family: inherit;
}
</style>
