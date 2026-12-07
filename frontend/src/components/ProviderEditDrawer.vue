<template>
  <ProviderCreateDrawer
    :provider="provider"
    @close="emit('close')"
    @saving="emit('saving')"
    @save-failed="emit('save-failed')"
    @updated="handleUpdated"
  />
</template>

<script setup lang="ts">
import ProviderCreateDrawer from './ProviderCreateDrawer.vue'
import type { ProviderDetail, UpdatedProvider } from '../services/api'

defineProps<{
  /** The detail payload fetched from GET /providers/:id. */
  provider: ProviderDetail
}>()

const emit = defineEmits<{
  (event: 'close'): void
  (event: 'saving'): void
  (event: 'save-failed'): void
  (event: 'updated', provider: UpdatedProvider): void
}>()

function handleUpdated(provider: UpdatedProvider): void {
  emit('updated', provider)
}
</script>
