<template>
  <div class="workspace-heading">
    <div class="min-w-0">
      <h1>{{ title }}</h1>
      <p v-if="description">{{ description }}</p>
      <slot name="note" />
    </div>
    <div v-if="$slots.default" class="workspace-tools">
      <slot />
    </div>
  </div>
</template>

<script setup lang="ts">
defineProps<{ title: string; description?: string }>()
</script>
