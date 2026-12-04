<template>
  <div class="min-h-screen bg-gray-50">
    <header v-if="hasStoredApiKey" class="border-b border-gray-200 bg-white">
      <div class="container mx-auto flex items-center justify-between px-4 py-3">
        <span class="text-sm font-semibold text-slate-700">notimulti</span>
        <button
          type="button"
          @click="signOut"
          class="rounded-lg border border-gray-300 px-3 py-1.5 text-sm font-medium text-gray-700 hover:bg-gray-50 focus:outline-none focus:ring-2 focus:ring-indigo-500 focus:ring-offset-2"
        >
          Sign out
        </button>
      </div>
    </header>

    <main>
      <router-view />
    </main>

    <ApiKeyModal v-if="isAuthRequired" />
  </div>
</template>

<script setup lang="ts">
import ApiKeyModal from './components/ApiKeyModal.vue'
import { hasStoredApiKey, isAuthRequired, signOut } from './services/auth'
</script>
