<template>
  <header
    class="sticky top-0 z-40 border-b border-slate-200 bg-white/90 backdrop-blur dark:border-slate-800 dark:bg-slate-950/90"
  >
    <div class="mx-auto flex max-w-7xl items-center gap-4 px-4 py-3 sm:gap-6">
      <router-link
        to="/"
        class="flex items-center gap-2 text-sm font-semibold tracking-tight text-slate-900 dark:text-slate-100"
      >
        <span
          class="inline-flex h-7 w-7 items-center justify-center rounded-lg bg-indigo-600 text-white shadow-sm"
          aria-hidden="true"
        >
          <svg class="h-4 w-4" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path
              stroke-linecap="round"
              stroke-linejoin="round"
              stroke-width="2"
              d="M15 17h5l-1.405-1.405A2.032 2.032 0 0118 14.158V11a6.002 6.002 0 00-4-5.659V5a2 2 0 10-4 0v.341C7.67 6.165 6 8.388 6 11v3.159c0 .538-.214 1.055-.595 1.436L4 17h5m6 0v1a3 3 0 11-6 0v-1m6 0H9"
            />
          </svg>
        </span>
        notimulti
      </router-link>

      <nav class="flex items-center gap-1 text-sm font-medium" aria-label="Primary">
        <router-link
          to="/"
          exact-active-class="bg-slate-100 text-slate-900 dark:bg-slate-800 dark:text-white"
          class="rounded-lg px-3 py-1.5 text-slate-600 transition-colors hover:bg-slate-100 hover:text-slate-900 dark:text-slate-400 dark:hover:bg-slate-800 dark:hover:text-white"
        >
          Dashboard
        </router-link>
        <router-link
          to="/history"
          active-class="bg-slate-100 text-slate-900 dark:bg-slate-800 dark:text-white"
          class="rounded-lg px-3 py-1.5 text-slate-600 transition-colors hover:bg-slate-100 hover:text-slate-900 dark:text-slate-400 dark:hover:bg-slate-800 dark:hover:text-white"
        >
          History
        </router-link>
        <router-link
          to="/settings"
          active-class="bg-slate-100 text-slate-900 dark:bg-slate-800 dark:text-white"
          class="rounded-lg px-3 py-1.5 text-slate-600 transition-colors hover:bg-slate-100 hover:text-slate-900 dark:text-slate-400 dark:hover:bg-slate-800 dark:hover:text-white"
        >
          Settings
        </router-link>
      </nav>

      <div class="ml-auto flex items-center gap-2">
        <span
          class="h-2 w-2 rounded-full"
          :class="isOffline ? 'bg-red-500' : 'bg-emerald-500'"
          :title="isOffline ? 'Server unreachable' : 'Connected'"
          aria-hidden="true"
        ></span>
        <ThemeToggle />
        <button
          v-if="hasStoredApiKey"
          type="button"
          @click="signOut"
          class="rounded-lg border border-slate-300 px-3 py-1.5 text-sm font-medium text-slate-700 transition-colors hover:bg-slate-100 focus:outline-none focus:ring-2 focus:ring-indigo-500 focus:ring-offset-2 focus:ring-offset-white dark:border-slate-700 dark:text-slate-300 dark:hover:bg-slate-800 dark:focus:ring-offset-slate-950"
        >
          Sign out
        </button>
      </div>
    </div>
  </header>
</template>

<script setup lang="ts">
import ThemeToggle from './ThemeToggle.vue'
import { hasStoredApiKey, signOut } from '../services/auth'
import { isOffline } from '../services/connection'
</script>
