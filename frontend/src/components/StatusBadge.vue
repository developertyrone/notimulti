<template>
  <span
    :class="badgeClasses"
    :aria-label="`Status: ${status}`"
    role="status"
    class="inline-flex items-center gap-1.5 rounded-full px-2.5 py-0.5 text-xs font-medium"
  >
    <svg
      class="h-3 w-3 flex-shrink-0"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      stroke-width="2.5"
      aria-hidden="true"
      focusable="false"
    >
      <path :d="shapePath" stroke-linecap="round" stroke-linejoin="round" />
    </svg>
    {{ statusText }}
  </span>
</template>

<script setup lang="ts">
import { computed } from 'vue'

interface Props {
  status: string
}

const props = defineProps<Props>()

const normalizedStatus = computed(() => props.status.toLowerCase())

// The badge carries a shape for every status so meaning never depends on hue
// alone. The path is decorative; the adjacent text is the accessible label.
const shapePaths: Record<string, string> = {
  active: 'M5 13l4 4L19 7',
  sent: 'M5 13l4 4L19 7',
  success: 'M5 13l4 4L19 7',
  error: 'M6 6l12 12M18 6L6 18',
  failed: 'M6 6l12 12M18 6L6 18',
  disabled: 'M5 12h14',
  initializing: 'M12 7v5l3 2',
  pending: 'M12 7v5l3 2',
  retrying: 'M4 10a8 8 0 0114-3M20 14a8 8 0 01-14 3',
  test: 'M8 5v14l11-7z'
}

const shapePath = computed(() => shapePaths[normalizedStatus.value] ?? 'M12 12h.01')

const badgeClasses = computed(() => {
  switch (normalizedStatus.value) {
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
