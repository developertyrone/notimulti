import { createApp } from 'vue'
import './assets/tailwind.css'
import App from './App.vue'
import router from './router'
import { initTheme } from './services/theme'

initTheme()

createApp(App).use(router).mount('#app')
