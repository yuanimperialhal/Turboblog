<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { Rss, ArrowLeft } from 'lucide-vue-next'
import { request } from '../api'
import type { Site } from '../types'

const site = ref<Site>()
onMounted(async () => {
  site.value = await request<Site>('/api/site').catch(() => undefined)
})
</script>

<template>
  <main class="page-width">
    <RouterLink to="/"><ArrowLeft :size="17" />全部文章</RouterLink>
    <img src="/art/notes.webp" alt="窗前摊开的手账与茶杯" />
    <h1>关于 {{ site?.title || 'Turbo Blog' }}</h1>
    <p>{{ site?.description || '记录代码、生活与灵感的个人博客。' }}</p>
    <p>这里收录技术文章、生活片段和日常札记。欢迎在文章下留言，也可以在知识问答里查找相关内容。</p>
    <a class="blog-button" href="/rss.xml"><Rss :size="18" />订阅 RSS</a>
  </main>
</template>

<style scoped>
main { max-width: 780px; padding-block: 40px 72px }
a:first-child { display: inline-flex; gap: 8px; align-items: center; color: var(--muted) }
img { display: block; margin: 25px 0; width: 100%; aspect-ratio: 2.8; object-fit: cover; border-radius: 14px }
p { margin-block: 18px; font-size: 18px; line-height: 1.9 }
</style>
