<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { ArrowDown, ArrowUpRight, LayoutGrid, List, Sparkles, Rss } from 'lucide-vue-next'
import { useRoute } from 'vue-router'
import { request } from '../api'
import { categoryOf, coverFor, formatDate } from '../art'
import type { PostSummary } from '../types'

const route = useRoute()
const query = computed(() => typeof route.query.q === 'string' ? route.query.q : '')
const posts = ref<PostSummary[]>([])
const category = ref('全部')
const layout = ref(localStorage.getItem('turbo-layout') === 'list' ? 'list' : 'grid')
const filtered = computed(() => posts.value.filter(post => category.value === '全部' || categoryOf(post) === category.value))
const loading = ref(true)
const failure = ref(false)
const reload = ref(0)

watch([query, reload], async ([q], _previous, onCleanup) => {
  const controller = new AbortController()
  onCleanup(() => controller.abort())
  category.value = '全部'
  loading.value = true
  failure.value = false
  try {
    const result = await request<{ posts: PostSummary[] }>('/api/posts' + (q ? '?q=' + encodeURIComponent(q) : ''), { signal: controller.signal })
    if (!controller.signal.aborted) posts.value = result.posts
  } catch {
    if (!controller.signal.aborted) failure.value = true
  } finally {
    if (!controller.signal.aborted) loading.value = false
  }
}, { immediate: true })

function setLayout(value: 'list' | 'grid') {
  layout.value = value
  localStorage.setItem('turbo-layout', value)
}
</script>

<template>
  <main>
    <section v-if="!query" class="hero">
      <div class="page-width">
        <div class="hello">你好，我是 Turbo</div>
        <h1>写下正在发生的<em>想法。</em></h1>
        <p>在这里，记录代码、生活与一闪而过的灵感。</p>
        <div class="actions">
          <a class="blog-button" href="#posts">阅读文章 <ArrowDown :size="19" /></a>
          <RouterLink to="/ask" class="blog-button ask-link"><Sparkles :size="19" /> 知识问答</RouterLink>
        </div>
      </div>
    </section>

    <section id="posts" class="page-width recent">
      <div v-if="query" class="query">
        <span>搜索「{{ query }}」</span><RouterLink to="/">清除搜索</RouterLink>
      </div>
      <div class="toolbar">
        <h2>{{ query ? '搜索结果' : '近期文章' }}</h2>
        <div class="filters" role="group" aria-label="文章分类">
          <button v-for="tag in ['全部', '技术', '札记', '生活']" :key="tag"
            :aria-pressed="category === tag" @click="category = tag">{{ tag }}</button>
        </div>
        <div class="views" role="group" aria-label="浏览方式">
          <button aria-label="网格视图" :aria-pressed="layout === 'grid'" @click="setLayout('grid')"><LayoutGrid :size="20" /></button>
          <button aria-label="列表视图" :aria-pressed="layout === 'list'" @click="setLayout('list')"><List :size="22" /></button>
        </div>
      </div>
      <p v-if="loading" class="blog-status" role="status">正在加载文章…</p>
      <p v-else-if="failure" class="blog-status" role="alert">暂时无法读取文章。<button @click="reload++">重试</button></p>
      <p v-else-if="!filtered.length" class="blog-status" role="status">暂时没有符合条件的文章。</p>
      <div v-else class="entries" :class="{ list: layout === 'list' }">
        <RouterLink v-for="(post, index) in filtered" :key="post.id" class="entry"
          :to="{ name: 'post', params: { slug: post.slug } }">
          <div class="cover">
            <img :src="coverFor(post)" alt="" :loading="index < 3 ? 'eager' : 'lazy'" />
          </div>
          <div class="info">
            <div class="meta">
              <span class="post-category" :data-tag="categoryOf(post)">{{ categoryOf(post) }}</span>
              <time>{{ formatDate(post.publishedAt || post.createdAt) }}</time>
              <span class="count">{{ post.readingMinutes ? post.readingMinutes + ' 分钟阅读' : post.commentCount + ' 条评论' }}</span>
            </div>
            <h3>{{ post.title }}<ArrowUpRight :size="22" /></h3>
            <p>{{ post.excerpt }}</p>
          </div>
        </RouterLink>
      </div>
    </section>
  </main>
  <footer id="about" class="page-width">
    <RouterLink to="/about">关于 Turbo Blog</RouterLink>
    <a href="/rss.xml"><Rss :size="15" /> RSS 订阅</a>
  </footer>
</template>

<style scoped>
.hero {
  height: clamp(350px, 29.167vw, 510px);
  background: linear-gradient(90deg,#f5faff 10%,#f5faffda 22%,#f5faffaa 36%,#f5faff00 53%),
    url('/art/hero.webp') right center / auto 100% no-repeat, #f5faff;
  color: #122443;
}
:root[data-theme="dark"] .hero {
  background: linear-gradient(90deg,#111c30 12%,#111c30f0 27%,#111c30ad 42%,#111c3029 75%),
    url('/art/hero.webp') right center / auto 100% no-repeat, #111c30;
  color: var(--text);
}
.hero .page-width { height: 100%; display: flex; flex-direction: column; justify-content: center; padding-bottom: 4px }
.hello { display: flex; align-items: center; gap: 12px; color: var(--accent); font-weight: 600; font-size: 18px }
.hello::before { content: ""; width: 32px; height: 3px; border-radius: 3px; background: currentColor }
h1 { font-size: clamp(36px,3.75vw,60px); line-height: 1.32; letter-spacing: -2px; margin: 16px 0 12px }
em { font-style: normal; color: var(--accent) }
.hero p { font-size: clamp(16px,1.32vw,20px); letter-spacing: .25px; opacity: .82 }
.actions { display: flex; gap: 14px; margin-top: 34px }
.actions a { min-height: 48px }
.ask-link { color: var(--text); background: var(--surface); border: 1px solid var(--line); box-shadow: none }
.ask-link svg { color: var(--accent) }
.recent { padding: 40px 0 64px; min-height: 45vh }
.query, .toolbar, .filters, .views, .meta, h3, footer, footer a { display: flex; align-items: center }
.query { color: var(--muted); gap: 20px; margin-bottom: 16px; overflow-wrap: anywhere }
.query a { color: var(--accent); flex-shrink: 0 }
.toolbar { margin-bottom: 24px }
h2 { font-size: 28px; letter-spacing: -.5px }
.filters { gap: 18px; margin-left: 38px; color: var(--muted) }
.filters button { padding: 6px 7px; border-radius: 9px }
.filters [aria-pressed=true] { padding-inline: 17px; font-weight: 600; background: var(--tint); color: var(--accent) }
.views { margin-left: auto; color: var(--muted) }
.views button { display: flex; padding: 0 14px }
.views button + button { padding-right: 0; border-left: 1px solid var(--line) }
button:hover, .views [aria-pressed=true], .entry:hover h3, footer a:hover { color: var(--accent) }
.entries { display: grid; grid-template-columns: repeat(3,minmax(0,1fr)); gap: 42px 28px }
.cover { overflow: hidden; border-radius: 14px; aspect-ratio: 2.05; background: var(--bg) }
.cover img { width: 100%; height: 100%; object-fit: cover; transition: transform .28s ease }
.entry:hover img { transform: scale(1.035) }
.meta { gap: 11px; margin: 19px 0 11px; color: var(--muted); font-size: 14px }
.count::before { content: ""; display: inline-block; background: var(--muted); vertical-align: middle; width: 3px; height: 3px; border-radius: 50%; margin-right: 11px }
.info { min-width: 0; overflow-wrap: anywhere }
h3 { justify-content: space-between; gap: 8px; font-size: 23px }
h3 svg { color: var(--muted) }
.entry p { margin-top: 7px; color: var(--muted); line-height: 1.78; display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 3; overflow: hidden }
.entries.list { display: block }
.list .entry { display: flex; align-items: center; gap: 30px; padding: 24px 0; border-top: 1px solid var(--line) }
.list .info { flex: 1 }
.list .cover { width: 25% }
.list .meta { margin-top: 0 }
footer { justify-content: space-between; border-top: 1px solid var(--line); color: var(--muted); padding: 24px 0; font-size: 14px }
footer a { gap: 8px }
@media(max-width: 1024px) {
  .entries { grid-template-columns: repeat(2,minmax(0,1fr)) }
}
@media(min-width: 651px) and (max-width: 1024px) {
  .hero {
    background: linear-gradient(90deg,#f5faff 8%,#f5faffe0 34%,#f5faffbd 43%,transparent 62%),
      url('/art/hero.webp') right center / auto 100% no-repeat;
  }
}
@media(max-width: 800px) {
  .hero { height: 300px }
  .hero .page-width { position: relative }
  .hero p { width: 47%; text-wrap: balance }
  .actions { margin-top: 20px; gap: 10px }
  .actions a { font-size: 14px; padding-inline: 14px; min-height: 42px }
  .recent { padding-top: 28px }
  .toolbar { flex-wrap: wrap; row-gap: 14px; margin-bottom: 20px }
  .filters { margin: 0; order: 3; width: 100%; gap: 12px }
  h2, h3 { font-size: 22px }
}
@media(max-width: 650px) {
  .hero, :root[data-theme="dark"] .hero {
    height: auto; padding-top: 48vw;
    background: linear-gradient(to bottom, transparent 36vw, var(--bg) 51vw),
      url('/art/hero.webp') 92% top / auto 51vw no-repeat, var(--bg);
    color: var(--text);
  }
  .hero .page-width { padding: 0 0 24px }
  .hello { display: none }
  h1 { font-size: clamp(24px,7vw,36px); margin: 0 0 8px; letter-spacing: -1px }
  .hero p { width: 100%; font-size: clamp(13px,3.65vw,16px) }
  .entries { grid-template-columns: 1fr; gap: 30px }
  .list .entry { gap: 12px; align-items: flex-start; padding: 18px 0 }
  .list .cover { width: 29%; aspect-ratio: 1.15; border-radius: 8px }
  .list .meta { font-size: 13px; margin-bottom: 6px }
  .list .count, .list h3 svg { display: none }
  .list h3 { font-size: 18px }
  .list p { font-size: 14px; -webkit-line-clamp: 2; margin-top: 4px }
}
</style>
