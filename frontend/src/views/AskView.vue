<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import {
  ArrowUp, ArrowUpRight, BookOpen, ChevronDown, Ellipsis, MessageSquare,
  PanelLeftClose, PanelLeftOpen, Plus, Square,
} from 'lucide-vue-next'
import AskAnswer from '../components/AskAnswer.vue'
import SavedChats from '../components/SavedChats.vue'
import { useAsk, type Conversation } from '../composables/ask'
import { request } from '../api'
import type { PostSummary } from '../types'
import '../styles/ask.css'

const route = useRoute()
const router = useRouter()
const avatar = '/art/avatar.png'
const article = computed(() => typeof route.query.slug === 'string' ? route.query.slug : '')
const { groups, chat, slug, question, pending, error, storageWarning, open, remove, save, rate, submit, stop } = useAsk(article.value)
const posts = ref<PostSummary[]>([])
const postsError = ref(false)
const narrow = ref(window.innerWidth <= 760)
const sidebar = ref(!narrow.value)
const options = ref(false)
const thread = ref<HTMLElement>()
const input = ref<HTMLTextAreaElement>()
const selected = computed(() => posts.value.find(post => post.slug === slug.value))
const prompts = computed(() => {
  if (chat.value.turns.at(-1)?.slug === slug.value) return ['请举一个具体例子。', '有哪些要点值得记住？']
  if (selected.value) return ['《' + selected.value.title + '》讲了什么？', '《' + selected.value.title + '》有哪些建议？']
  return posts.value.slice(0, 2).map(post => '《' + post.title + '》讲了什么？')
})

async function loadPosts() {
  postsError.value = false
  try {
    const result = await request<{ posts: PostSummary[] }>('/api/posts')
    posts.value = result.posts.filter(post => post.status === 'published')
  } catch {
    postsError.value = true
  }
}

function resize() {
  narrow.value = window.innerWidth <= 760
}

function choose(item?: Conversation, scope?: string) {
  open(item, scope)
  options.value = false
  if (narrow.value) sidebar.value = false
  input.value?.focus()
}

function rename() {
  options.value = false
  const name = window.prompt('对话名称', chat.value.title)?.trim()
  if (name) {
    chat.value.title = name.slice(0, 50)
    save()
  }
}

function deleteChat() {
  options.value = false
  if (window.confirm('删除这段对话及其本地记录？')) remove()
}

function sendOnEnter(event: KeyboardEvent) {
  if (event.isComposing || event.keyCode === 229) return
  event.preventDefault()
  submit()
}

function showLatest() {
  const panel = thread.value
  if (!panel) return
  const latest = panel.querySelector<HTMLElement>('article:last-child')
  panel.scrollTop = latest ? latest.offsetTop - 18 : 0
}

watch(article, scope => {
  if (route.path === '/ask' && scope !== slug.value) choose(undefined, scope)
})
watch(slug, scope => {
  if (scope !== article.value) void router.replace({ query: { ...route.query, slug: scope || undefined } })
})
watch(narrow, value => { sidebar.value = !value })
watch([chat, pending], showLatest, { flush: 'post' })
onMounted(() => {
  loadPosts()
  showLatest()
  window.addEventListener('resize', resize)
})
onBeforeUnmount(() => window.removeEventListener('resize', resize))
</script>

<template>
  <main class="ask-page" @keydown.esc="options = false; narrow && (sidebar = false)" @click="options = false">
    <button v-if="narrow && sidebar" class="ask-backdrop" aria-label="关闭历史记录" @click="sidebar = false" />
    <aside v-if="sidebar" class="ask-sidebar" aria-label="本地对话历史">
      <div class="ask-sidebar-heading">
        <h2>知识问答</h2>
        <button aria-label="收起侧栏" @click="sidebar = false"><PanelLeftClose :size="19" /></button>
      </div>
      <button class="ask-new" aria-label="新建对话" @click="choose()"><Plus :size="20" />新建对话</button>
      <div class="ask-history">
        <p v-if="!groups.length">对话记录将保存在此浏览器中。</p>
        <section v-for="group in groups" :key="group.title">
          <h3>{{ group.title }}</h3>
          <button v-for="(item, index) in group.items" :key="index" class="ask-history-item"
            :aria-current="item === chat" :title="item.title" @click="choose(item)">
            <MessageSquare :size="17" /><span>{{ item.title }}</span>
          </button>
        </section>
      </div>
      <div class="ask-scene" />
    </aside>

    <section class="ask-chat" aria-label="知识问答">
      <div class="ask-heading">
        <button v-if="!sidebar" aria-label="展开侧栏" @click="sidebar = true"><PanelLeftOpen :size="19" /></button>
        <h1>{{ chat.title || pending || '新建对话' }}</h1>
        <SavedChats :chat="chat" :pending="!!pending" />
        <button v-if="chat.turns.length" aria-label="对话选项" :aria-expanded="options" @click.stop="options = !options">
          <Ellipsis :size="22" />
        </button>
        <div v-if="options" class="ask-options">
          <button @click="rename">重命名</button>
          <button aria-label="删除对话" @click="deleteChat">删除对话</button>
        </div>
      </div>
      <div ref="thread" class="ask-thread" aria-live="polite">
        <div v-if="!chat.turns.length && !pending" class="ask-welcome">
          <img :src="avatar" alt="" width="66" height="66" />
          <h2>想了解{{ selected ? '这篇文章的哪些内容' : '什么' }}？</h2>
          <p>{{ selected ? '正在阅读《' + selected.title + '》' : '我会从已发布的文章中查找答案，并标出出处。' }}</p>
        </div>
        <article v-for="(turn, index) in chat.turns" :key="index">
          <div class="ask-question">{{ turn.question }}</div>
          <AskAnswer :key="turn.answer" :turn="turn" :posts="posts" :latest="index === chat.turns.length - 1"
            :busy="!!pending" @retry="submit(true)" @rate="rate(turn, $event)" />
        </article>
        <article v-if="pending">
          <div class="ask-question">{{ pending }}</div>
          <div class="ask-author" role="status">
            <img :src="avatar" alt="" width="40" height="40" />正在查找相关文章…
          </div>
        </article>
      </div>

      <div class="ask-bottom">
        <p v-if="storageWarning" role="alert">{{ storageWarning }}</p>
        <p v-if="postsError" role="alert">文章列表加载失败。<button @click="loadPosts">重试</button></p>
        <p v-if="error" role="alert">{{ error }}</p>
        <div v-if="prompts.length && !pending && !error" class="ask-prompts">
          <button v-for="prompt in prompts" :key="prompt" :title="prompt" @click="question = prompt.slice(0, 300); submit()">
            <span>{{ prompt }}</span><ArrowUpRight :size="15" />
          </button>
        </div>
        <form class="ask-compose" @submit.prevent="submit()">
          <textarea ref="input" v-model="question" name="question" aria-label="你的问题" maxlength="300" rows="2"
            :placeholder="chat.turns.length ? '继续提问…' : '输入你的问题…'" :disabled="!!pending"
            @keydown.enter.exact="sendOnEnter" @input="error = ''" />
          <div>
            <label>
              <BookOpen :size="17" /><span>{{ selected?.title || slug || '全部文章' }}</span><ChevronDown :size="15" />
              <select v-model="slug" aria-label="提问范围" :disabled="!!pending">
                <option value="">全部文章</option>
                <option v-if="slug && !selected" :value="slug">{{ slug }}</option>
                <option v-for="post in posts" :key="post.slug" :value="post.slug">{{ post.title }}</option>
              </select>
            </label>
            <button v-if="pending" type="button" aria-label="停止回答" title="停止回答" @click="stop">
              <Square :size="16" fill="currentColor" />
            </button>
            <button v-else type="submit" aria-label="发送问题"><ArrowUp :size="22" /></button>
          </div>
        </form>
        <small>回答基于博客中已发布的文章，可点击来源查看原文。</small>
      </div>
    </section>
  </main>
</template>
