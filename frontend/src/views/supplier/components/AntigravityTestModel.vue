<template>
  <div class="mt-2">
    <label v-if="models.length" class="block text-xs font-medium">
      {{ t('market.antigravityTestModel') }}
      <select v-model="testModel" data-antigravity-test-model class="input mt-1 font-mono text-xs" :disabled="models.length === 1">
        <option v-for="model in models" :key="model" :value="model">{{ model }}</option>
      </select>
    </label>
    <p class="workspace-caption mt-1">{{ t('market.antigravityTestHint') }}</p>
  </div>
</template>

<script setup lang="ts">
import { watch } from 'vue'
import { useI18n } from 'vue-i18n'

const { t } = useI18n()
const props = defineProps<{ models: string[] }>()
const testModel = defineModel<string>({ required: true })

// Prefer a Hub model with a known default thinking level. Never expand the selected scope.
const preferred = ['gemini-4-carbon', 'gemini-4-neon', 'gemini-4-hydrogen']
watch(() => props.models, models => {
  if (!models.includes(testModel.value)) {
    testModel.value = preferred.find(model => models.includes(model)) ?? models[0] ?? ''
  }
}, { immediate: true, deep: true })
</script>
