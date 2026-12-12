<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { LogOut, Plus, Trash2, X } from 'lucide-vue-next'
import { request } from '../api'
import type { Comment, PostSummary } from '../types'

const props = defineProps<{ current?: string }>()
const emit = defineEmits<{
  close: []
  select: [post?: PostSummary]
  deleted: [id: string]
  logout: []
}>()
const dialog = ref<HTMLDialogElement>()
const posts = ref<PostSummary[]>([])
const comments = ref<(Comment & { postTitle: string; postId: string })[]>([])
const tab = ref<'posts' | 'pending' | 'current'>('posts')
const busy = ref(false)
const error = ref('')

async function run(action: () => Promise<void>) {
  busy.value = true
  error.value = ''
  try {
    await action()
  } catch (e) {
    error.value = e instanceof Error ? e.message : '请求失败，请重试。'
  } finally {
    busy.value = false
  }
}

async function load() {
  if (tab.value === 'posts') {
    posts.value = (await request<{ posts: PostSummary[] }>('/api/posts?status=all')).posts
  } else {
    const status = tab.value === 'pending' ? 'pending' : 'all'
    const data = await request<{ comments: typeof comments.value }>('/api/admin/comments?status=' + status)
    comments.value = data.comments.filter(c => status === 'pending' || c.postId === props.current)
  }
}

function openTab(value: typeof tab.value) {
  tab.value = value
  comments.value = []
  void run(load)
}

function remove(post: PostSummary) {
  if (!confirm('确定永久删除《' + post.title + '》及全部评论和本地草稿吗？')) return
  void run(async () => {
    await request('/api/posts/' + encodeURIComponent(post.id), { method: 'DELETE' })
    posts.value = posts.value.filter(p => p.id !== post.id)
    emit('deleted', post.id)
  })
}

function review(id: string, status: 'approved' | 'rejected' | 'delete') {
  if (status === 'delete' && !confirm('确定永久删除这条评论吗？')) return
  void run(async () => {
    await request('/api/admin/comments/' + encodeURIComponent(id), status === 'delete'
      ? { method: 'DELETE' } : { method: 'PUT', body: JSON.stringify({ status }) })
    await load()
  })
}

onMounted(() => {
  dialog.value?.showModal()
  void run(load)
})
</script>

<template>
  <dialog ref="dialog" aria-label="我的文章" @cancel.prevent="!busy && emit('close')">
    <div class="bar">
      <h2>我的文章</h2>
      <button class="primary" :disabled="busy" @click="emit('select')"><Plus :size="16" />新文章</button>
      <button aria-label="关闭" :disabled="busy" @click="emit('close')"><X :size="20" /></button>
    </div>
    <div class="bar tabs">
      <button :disabled="busy" :aria-pressed="tab === 'posts'" @click="openTab('posts')">文章列表</button>
      <button :disabled="busy" :aria-pressed="tab === 'pending'" @click="openTab('pending')">评论审核</button>
      <button v-if="current" :disabled="busy" :aria-pressed="tab === 'current'" @click="openTab('current')">当前文章评论</button>
    </div>
    <div class="items">
      <p v-if="error" role="alert">{{ error }}</p>
      <p v-else-if="busy" role="status">正在处理…</p>
      <template v-else-if="tab === 'posts'">
        <div v-for="post in posts" :key="post.id" class="bar item">
          <button class="post" @click="emit('select', post)">
            <strong>{{ post.title }}</strong>
            <small>{{ post.status === 'draft' ? '草稿' : '已发布' }} · {{ post.updatedAt.slice(0, 10) }}</small>
          </button>
          <button class="danger" aria-label="删除文章" title="删除文章" @click="remove(post)"><Trash2 :size="17" /></button>
        </div>
        <p v-if="!posts.length">暂时还没有文章。</p>
      </template>
      <template v-else>
        <div v-for="comment in comments" :key="comment.id" class="item">
          <strong>{{ comment.author }} · {{ comment.postTitle }}</strong>
          <p>{{ comment.content }}</p>
          <div class="bar">
            <small>{{ comment.approved ? '已展示' : comment.status === 'rejected' ? '已拒绝' : '待审核' }}</small>
            <button v-if="!comment.approved" @click="review(comment.id, 'approved')">通过</button>
            <button v-if="comment.status !== 'rejected'" @click="review(comment.id, 'rejected')">拒绝</button>
            <button class="danger" @click="review(comment.id, 'delete')">删除评论</button>
          </div>
        </div>
        <p v-if="!comments.length">暂无{{ tab === 'pending' ? '待审核' : '' }}评论。</p>
      </template>
    </div>
    <button :disabled="busy" @click="emit('logout')"><LogOut :size="16" />退出登录</button>
  </dialog>
</template>

<style scoped>
dialog { width: min(560px, 94vw); }
.bar { display: flex; align-items: center; gap: 12px; }
h2, small { margin-right: auto; }
.tabs { margin-top: 20px; flex-wrap: wrap; gap: 8px; }
.tabs button { padding: 6px; font-size: 14px; }
button[aria-pressed="true"] { color: var(--accent); font-weight: bold; background: var(--wash); border-radius: 6px; }
.items { margin: 14px 0; min-height: 14vh; max-height: 50dvh; overflow: auto; overflow-wrap: anywhere; border-block: 1px solid var(--line); }
.item, p { padding: 12px 0; }
.item + .item { border-top: 1px solid var(--line); }
.post { align-items: flex-start; flex-direction: column; flex: 1; text-align: left; min-width: 0; }
.post strong { max-width: 100%; }
small { color: var(--muted); }
.danger { color: var(--danger); padding: 6px; }
</style>
