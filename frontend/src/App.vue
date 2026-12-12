<script setup lang="ts">
import { onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Moon, Search, Sun } from 'lucide-vue-next'
import { request } from './api'
import type { Site } from './types'

const router = useRouter()
const route = useRoute()
const title = ref('Turbo Blog')
const term = ref('')
const searchInput = ref<HTMLInputElement>()
const dark = ref(localStorage.getItem('turbo-theme') === 'dark')
let timer: ReturnType<typeof setTimeout>

watch(dark, value => {
  const theme = value ? 'dark' : 'light'
  document.documentElement.dataset.theme = theme
  localStorage.setItem('turbo-theme', theme)
}, { immediate: true })

watch(() => route.fullPath, () => {
  clearTimeout(timer)
  term.value = typeof route.query.q === 'string' ? route.query.q : ''
}, { immediate: true })

function search() {
  clearTimeout(timer)
  const target = { path: '/', query: { q: term.value.trim() || undefined } }
  if (route.path === '/') void router.replace(target)
  else void router.push(target)
}

function scheduleSearch() {
  clearTimeout(timer)
  if (route.path === '/') timer = setTimeout(search, 220)
}

function shortcut(event: KeyboardEvent) {
  if (event.key !== '/' || event.metaKey || event.ctrlKey || event.altKey || event.isComposing) return
  if (event.target instanceof HTMLElement && (event.target.isContentEditable || event.target.closest('input,textarea,select'))) return
  event.preventDefault()
  searchInput.value?.select()
}

onMounted(async () => {
  document.addEventListener('keydown', shortcut)
  try {
    const site = await request<Site>('/api/site')
    title.value = site.title || title.value
  } catch {
    // Each view handles request failures independently, so navigation stays available.
  }
})
onUnmounted(() => {
  clearTimeout(timer)
  document.removeEventListener('keydown', shortcut)
})
</script>

<template>
  <header class="site-header">
    <div class="header-inner page-width">
      <RouterLink class="brand" to="/"><img src="/art/avatar.png" width="44" height="44" alt="" />{{ title }}</RouterLink>
      <nav aria-label="主导航">
        <RouterLink to="/" :class="{ current: route.name === 'post' }">文章</RouterLink>
        <RouterLink to="/ask">知识问答</RouterLink>
        <RouterLink to="/editor" :class="{ current: route.name === 'editor' }">写作</RouterLink>
        <RouterLink to="/about">关于</RouterLink>
      </nav>
      <div class="utilities">
        <form role="search" @submit.prevent="search">
          <button type="submit" aria-label="搜索文章"><Search :size="18" /></button>
          <input ref="searchInput" v-model="term" type="search" placeholder="搜索文章"
            aria-label="搜索文章" @input="scheduleSearch" @compositionend="scheduleSearch" />
          <kbd v-if="!term">/</kbd>
        </form>
        <button class="theme-btn" :aria-label="dark ? '切换浅色模式' : '切换深色模式'" @click="dark = !dark">
          <Sun v-if="dark" :size="21" /><Moon v-else :size="21" />
        </button>
      </div>
    </div>
  </header>
  <RouterView />
</template>

<style scoped>
.site-header {
  position: sticky; top: 0; z-index: 20;
  height: var(--header-height); background: var(--surface); border-bottom: 1px solid var(--line);
}
.header-inner, .brand, nav, nav a, .utilities, form, button { display: flex; align-items: center }
.header-inner { height: 100%; justify-content: space-between; position: relative }
.brand { gap: 11px; font: 750 25px/1 "Segoe UI", Arial, sans-serif; letter-spacing: -.8px }
.brand img { border-radius: 50% }
nav { position: absolute; left: 50%; transform: translateX(-50%); height: 100%; gap: clamp(24px,3.35vw,48px); font-size: 17px }
nav a { height: 100%; position: relative; white-space: nowrap }
nav a:is(.current, .router-link-exact-active) { color: var(--accent); font-weight: 700 }
nav a:is(.current, .router-link-exact-active)::after {
  content: ""; position: absolute; inset: auto 0 0; height: 3px; background: currentColor; border-radius: 2px;
}
.utilities { gap: 20px }
form { width: 198px; height: 38px; gap: 9px; padding: 0 10px 0 14px; background: var(--bg);
  border: 1px solid var(--line); border-radius: 10px; color: var(--muted); font-size: 14px }
form:focus-within { border-color: var(--accent) }
input { width: 100%; min-width: 0; padding: 0; border: 0; background: transparent; outline: none; color: var(--text) }
input::placeholder { color: var(--muted) }
kbd { border-radius: 5px; border: 1px solid var(--line); background: var(--surface); text-align: center; width: 21px; flex: none }
.theme-btn { padding-left: 20px; border-left: 1px solid var(--line) }
button:hover, nav a:hover { color: var(--accent) }
@media(max-width: 960px) {
  form { width: 160px }
  .brand { font-size: 21px }
  .utilities { gap: 12px }
  .theme-btn { padding-left: 12px }
}
@media(max-width: 800px) {
  .header-inner { display: grid; grid-template-columns: auto 1fr; grid-template-rows: 60px 43px }
  .brand { font-size: 19px; gap: 6px }
  .brand img { width: 34px; height: 34px }
  nav { position: static; grid-row: 2; grid-column: 1 / -1; transform: none; justify-content: space-around; font-size: 15px; gap: 8px }
  .utilities { justify-self: end; gap: 10px }
  form { width: clamp(100px, 34vw, 180px); gap: 6px; padding: 0 7px; height: 34px; font-size: 13px }
  kbd { display: none }
  .theme-btn { border: 0; padding-left: 0 }
}
</style>
