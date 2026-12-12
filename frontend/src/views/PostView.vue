<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { ArrowLeft, Bookmark, Clock3, ListTree, MessageCircle, Share2, Sparkles } from 'lucide-vue-next'
import { request } from '../api'
import { categoryOf, coverFor, formatDate } from '../art'
import { renderMarkdown } from '../markdown'
import ReaderComments from '../components/ReaderComments.vue'
import type { Post, PostSummary } from '../types'

const route = useRoute()
const post = ref<Post>()
const related = ref<PostSummary[]>([])
const comments = computed(() => post.value?.comments.filter(item => item.approved) ?? [])
const notAvailable = ref(false)
const bookmarked = ref(false)
const shareMessage = ref('')
const progress = ref(0)
const current = ref(0)
const prose = ref<HTMLElement>()
const headings = ref<{ id: string; title: string; element: HTMLElement }[]>([])
const body = computed(() => renderMarkdown(post.value?.content || ''))
let shareTimer: ReturnType<typeof setTimeout>

function onScroll() {
  if (!prose.value) return
  const rect = prose.value.getBoundingClientRect()
  const visible = window.innerHeight - rect.top
  progress.value = Math.round(100 * Math.min(1, Math.max(0, visible / Math.max(rect.height, 1))))
  current.value = Math.max(0, headings.value.filter(item => item.element.getBoundingClientRect().top < 148).length - 1)
}

async function loadRelated(id: string, signal: AbortSignal) {
  try {
    const data = await request<{ posts: PostSummary[] }>('/api/posts', { signal })
    if (!signal.aborted) related.value = data.posts.filter(item => item.id !== id).slice(0, 2)
  } catch {
    // Recommendations are optional and never block reading.
  }
}

watch(() => route.params.slug, async (slug, _old, onCleanup) => {
  const controller = new AbortController()
  const { signal } = controller
  onCleanup(() => controller.abort())
  post.value = undefined
  notAvailable.value = false
  headings.value = []
  related.value = []
  shareMessage.value = ''
  progress.value = 0
  try {
    const data = await request<{ post: Post }>('/api/posts/' + encodeURIComponent(String(slug)), { signal })
    if (signal.aborted) return
    post.value = data.post
    bookmarked.value = localStorage.getItem('turbo-bookmark:' + data.post.id) === '1'
    void loadRelated(data.post.id, signal)
    await nextTick()
    if (signal.aborted || !prose.value) return
    headings.value = Array.from(prose.value.querySelectorAll<HTMLElement>('h1,h2,h3')).map((element, index) => {
      element.id = 'section-' + (index + 1)
      return { id: element.id, title: element.textContent || '', element }
    })
    onScroll()
    if (/^#(section-\d+|comments)$/.test(route.hash)) document.getElementById(route.hash.slice(1))?.scrollIntoView()
  } catch {
    if (!signal.aborted) notAvailable.value = true
  }
}, { immediate: true })

function toggleBookmark() {
  const key = 'turbo-bookmark:' + post.value!.id
  if (bookmarked.value) localStorage.removeItem(key)
  else localStorage.setItem(key, '1')
  bookmarked.value = !bookmarked.value
}

async function share() {
  const url = window.location.origin + route.path
  try {
    await navigator.clipboard.writeText(url)
    shareMessage.value = '已复制链接'
  } catch {
    window.prompt('复制文章链接', url)
  }
  clearTimeout(shareTimer)
  shareTimer = setTimeout(() => { shareMessage.value = '' }, 2000)
}

onMounted(() => {
  window.addEventListener('scroll', onScroll, { passive: true })
  window.addEventListener('resize', onScroll)
})
onUnmounted(() => {
  clearTimeout(shareTimer)
  window.removeEventListener('scroll', onScroll)
  window.removeEventListener('resize', onScroll)
})
</script>

<template>
  <main>
    <p v-if="notAvailable" class="blog-status" role="alert">文章不存在或暂时无法访问。<RouterLink to="/">返回首页</RouterLink></p>
    <p v-else-if="!post" class="blog-status" role="status">正在加载文章…</p>
    <div v-else class="page-width reader">
      <div class="reading-progress" :style="{ width: progress + '%' }"></div>
      <aside class="actions" aria-label="文章操作">
        <a href="#comments" aria-label="查看评论"><span><MessageCircle :size="21" /></span>{{ comments.length }}</a>
        <button :aria-pressed="bookmarked" @click="toggleBookmark"><span><Bookmark :size="21" :fill="bookmarked ? 'currentColor' : 'none'" /></span>{{ bookmarked ? '已收藏' : '收藏' }}</button>
        <button @click="share"><span><Share2 :size="21" /></span>{{ shareMessage || '分享' }}</button>
      </aside>
      <div class="main-col">
        <div class="crumb">
          <RouterLink to="/"><ArrowLeft :size="18" />全部文章</RouterLink>
          <span v-if="post.status === 'draft'" class="post-category">草稿</span>
          <span class="post-category" :data-tag="categoryOf(post)">{{ categoryOf(post) }}</span>
        </div>
        <h1>{{ post.title }}</h1>
        <div class="byline">
          <img src="/art/avatar.png" width="32" height="32" alt="" /><strong>Turbo</strong>
          <time>{{ formatDate(post.publishedAt || post.createdAt) }}</time>
          <span v-if="post.readingMinutes"><Clock3 :size="16" />{{ post.readingMinutes }} 分钟阅读</span>
          <a v-if="post.status === 'published'" href="#comments"><MessageCircle :size="16" />{{ comments.length }} 条评论</a>
        </div>
        <img class="feature" :src="coverFor(post)" alt="" />
        <article ref="prose" class="markdown-body" @load.capture="onScroll" v-html="body"></article>
        <ReaderComments v-if="post.status === 'published'" :key="post.id" :slug="post.slug" :comments="comments" />
      </div>
      <aside class="directory">
        <template v-if="headings.length">
          <h2><ListTree :size="20" />本文目录</h2>
          <div class="toc">
            <a v-for="(heading, index) in headings" :key="heading.id" :href="'#' + heading.id"
              :class="{ active: current === index }">{{ heading.title }}</a>
          </div>
        </template>
        <div class="progress">阅读进度<b>{{ progress }}%</b></div>
        <progress :value="progress" max="100" aria-label="阅读进度"></progress>
        <div v-if="related.length" class="related">
          <h2>接着读</h2>
          <RouterLink v-for="entry in related" :key="entry.id" :to="{ name: 'post', params: { slug: entry.slug } }">
            <img :src="coverFor(entry)" alt="" /><div><strong>{{ entry.title }}</strong><small>{{ categoryOf(entry) }} · {{ formatDate(entry.publishedAt || entry.createdAt) }}</small></div>
          </RouterLink>
        </div>
        <RouterLink v-if="post.status === 'published'" :to="{ name: 'ask', query: { slug: post.slug } }" class="blog-button light">
          <Sparkles :size="18" />问问这篇文章
        </RouterLink>
      </aside>
    </div>
  </main>
</template>

<style scoped>
.reader { display: grid; grid-template-columns: 78px minmax(0, 1fr) 232px; gap: clamp(24px,3.85vw,55px); padding-block: 39px 75px }
.reading-progress { height: 3px; position: fixed; z-index: 21; top: calc(var(--header-height) - 2px); left: 0; background: var(--accent) }
.actions, .directory { position: sticky; align-self: start; top: calc(var(--header-height) + 42px) }
.actions { margin-top: 184px; color: var(--muted); font-size: 13px }
.actions > * { display: block; text-align: center; margin: 0 auto 24px }
.actions span { width: 46px; height: 46px; display: grid; place-items: center; border: 1px solid var(--line); border-radius: 50%; margin: 0 auto 7px }
.actions [aria-pressed=true], .actions > :hover, a:not(.blog-button):hover { color: var(--accent) }
.main-col { min-width: 0 }
.crumb, .byline, .crumb a, .byline :is(a,span,time), h2, .progress, .related a { display: flex; align-items: center; gap: 9px }
.byline :is(a,span,time)::before { content: "·"; margin: 0 3px }
.crumb, .byline { flex-wrap: wrap; color: var(--muted); font-size: 15px }
.crumb a { padding-right: 16px; border-right: 1px solid var(--line); margin-right: 7px }
h1 { font-size: clamp(28px,3.2vw,42px); letter-spacing: -1px; margin: 17px 0 14px; line-height: 1.4; overflow-wrap: anywhere }
.byline strong { color: var(--text) }
.byline img { border-radius: 100% }
.feature { display: block; width: 100%; aspect-ratio: 3; margin: 27px 0 24px; border-radius: 14px; object-fit: cover }
article { font-size: 18px }
.directory { margin-top: 64px; overflow-wrap: anywhere; max-height: calc(100vh - var(--header-height) - 60px); overflow: auto }
h2 { font-size: 18px }
.toc { margin-top: 21px; border-left: 2px solid var(--line); color: var(--muted); font-size: 15px }
.toc a { display: block; padding-left: 16px; line-height: 25px; margin-bottom: 17px }
.toc a.active { border-left: 3px solid var(--accent); padding-left: 15px; margin-left: -2px; color: var(--accent); font-weight: bold }
.progress { color: var(--muted); justify-content: space-between; font-size: 14px; margin: 27px 0 11px }
.progress b { color: var(--accent) }
progress { display: block; height: 7px; width: 100%; accent-color: var(--accent) }
.related { margin-top: 33px; padding-top: 28px; border-top: 1px solid var(--line) }
.related a { gap: 12px; margin-top: 17px; font-size: 15px }
.related img { width: 74px; height: 54px; border-radius: 7px; object-fit: cover }
.related small { font-size: 13px; color: var(--muted); display: block; margin-top: 5px }
.blog-button { width: 100%; margin-top: 27px; font-size: 15px }
@media(max-width: 1024px) {
  .reader { grid-template-columns: minmax(0,1fr) 210px; padding-top: 24px }
  .actions { position: static; margin: 0; display: flex; gap: 22px; grid-column: 1 / -1 }
  .actions > * { display: flex; align-items: center; gap: 7px; margin: 0 }
  .actions span { border: 0; width: auto; height: auto; margin: 0 }
  .directory { margin-top: 10px }
}
@media(max-width: 800px) {
  .reader { display: flex; flex-direction: column; padding-bottom: 40px }
  .directory { width: 100%; position: static; max-height: none; overflow: visible }
  .toc, .directory > h2, .progress, progress { display: none }
  .related { margin-top: 0 }
  article { font-size: 17px }
  .byline { font-size: 14px }
  .byline :is(a,span,time)::before { display: none }
  .byline :is(a,span,time) { gap: 5px }
  .feature { aspect-ratio: 2; margin-block: 20px }
}
</style>
