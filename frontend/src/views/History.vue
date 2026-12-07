<template>
  <div class="mx-auto max-w-7xl space-y-6 px-4 py-8">
    <div class="flex flex-wrap items-end justify-between gap-4">
      <div>
        <p class="text-xs font-semibold uppercase tracking-[0.2em] text-indigo-600 dark:text-indigo-400">
          Deliveries
        </p>
        <h1 class="mt-1 text-2xl font-semibold tracking-tight text-slate-900 dark:text-slate-100">
          Notification History
        </h1>
        <p class="mt-1 max-w-2xl text-sm text-slate-600 dark:text-slate-400">
          Every delivery attempt, with the filters and delivery evidence needed to diagnose a failure.
        </p>
      </div>
    </div>

    <NotificationHistory @show-detail="showDetail" />

    <NotificationDetail
      :notification="selectedNotification"
      :is-open="isDetailOpen"
      @close="closeDetail"
    />
  </div>
</template>

<script setup>
import { ref } from 'vue'
import NotificationHistory from '../components/NotificationHistory.vue'
import NotificationDetail from '../components/NotificationDetail.vue'

const selectedNotification = ref(null)
const isDetailOpen = ref(false)

function showDetail(notification) {
  selectedNotification.value = notification
  isDetailOpen.value = true
}

function closeDetail() {
  isDetailOpen.value = false
  selectedNotification.value = null
}
</script>
