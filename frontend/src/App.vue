<template>
  <div class="min-h-screen bg-slate-100 text-slate-900 transition-colors dark:bg-slate-950 dark:text-slate-100">
    <AppHeader />
    <ConnectionBanner />

    <main>
      <router-view />
    </main>

    <ApiKeyModal v-if="isAuthRequired" />
  </div>
</template>

<script setup lang="ts">
import ApiKeyModal from './components/ApiKeyModal.vue'
import AppHeader from './components/AppHeader.vue'
import ConnectionBanner from './components/ConnectionBanner.vue'
import { isAuthRequired } from './services/auth'
</script>
