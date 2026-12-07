<template>
  <span 
    :class="badgeClasses"
    :aria-label="`Status: ${status}`"
    role="status"
    class="inline-flex items-center px-2.5 py-0.5 rounded-full text-xs font-medium"
  >
    {{ statusText }}
  </span>
</template>

<script setup lang="ts">
import { computed } from 'vue'

interface Props {
  status: string
}

const props = defineProps<Props>()

const badgeClasses = computed(() => {
  const normalizedStatus = props.status.toLowerCase()
  
  switch (normalizedStatus) {
    case 'active':
      return 'bg-green-100 text-green-800 dark:bg-emerald-500/15 dark:text-emerald-300'
    case 'error':
    case 'failed':
      return 'bg-red-100 text-red-800 dark:bg-red-500/15 dark:text-red-300'
    case 'disabled':
      return 'bg-gray-100 text-gray-800 dark:bg-slate-700/60 dark:text-slate-300'
    case 'initializing':
    case 'pending':
      return 'bg-yellow-100 text-yellow-800 dark:bg-amber-500/15 dark:text-amber-300'
    case 'test':
      return 'bg-blue-100 text-blue-800 dark:bg-blue-500/15 dark:text-blue-300'
    case 'sent':
    case 'success':
      return 'bg-green-100 text-green-800 dark:bg-emerald-500/15 dark:text-emerald-300'
    case 'retrying':
      return 'bg-orange-100 text-orange-800 dark:bg-orange-500/15 dark:text-orange-300'
    default:
      return 'bg-gray-100 text-gray-800 dark:bg-slate-700/60 dark:text-slate-300'
  }
})

const statusText = computed(() => {
  return props.status.charAt(0).toUpperCase() + props.status.slice(1)
})
</script>
