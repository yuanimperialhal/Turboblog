<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue'
import { ArrowLeft, Cloud, CloudUpload, Trash2, X } from 'lucide-vue-next'
import type { Conversation } from '../composables/ask'
import { ApiError, request } from '../api'

type Summary = { id: string; title: string; createdAt: string }
type Message = { role: 'user' | 'assistant'; content: string }
const props = defineProps<{ chat: Conversation; pending: boolean }>()
const dialog = ref<HTMLDialogElement>()
const copies = ref<Summary[]>()
const selected = ref<{ title: string; messages: Message[] }>()
const notice = ref('')
const busy = ref(false)
const tokenKey = 'turbo-blog-admin-token'
let generation = 0

// Never put remote copies into the browser's shared local history. Switching
// accounts in another tab also invalidates pending responses and the dialog.
async function load() {
  const current = ++generation
  dialog.value?.close()
  copies.value = selected.value = undefined
  busy.value = false
  notice.value = ''
  if (!localStorage.getItem(tokenKey)) return
  try {
    const result = await request<{ chats: Summary[] }>('/api/chats')
    if (current === generation) copies.value = result.chats
  } catch {
    // Guest, SQLite and unavailable servers retain the local-only experience.
  }
}

function onStorage(event: StorageEvent) {
  if (event.key === tokenKey || event.key === null) void load()
}
onMounted(() => {
  window.addEventListener('storage', onStorage)
  void load()
})
onUnmounted(() => {
  generation++
  window.removeEventListener('storage', onStorage)
})

async function perform(action: 'save' | 'open' | 'delete', item?: Summary) {
  if (busy.value || !copies.value) return
  if (action === 'delete' && !window.confirm('删除这份账号副本？浏览器中的原对话会保留。')) return
  const current = generation
  busy.value = true
  notice.value = ''
  try {
    if (action === 'save') {
      const messages = props.chat.turns.flatMap(turn => [
        { role: 'user', content: turn.question }, { role: 'assistant', content: turn.answer },
      ])
      const body = JSON.stringify({ title: props.chat.title, messages })
      if (messages.length > 60 || new TextEncoder().encode(body).length > 256 * 1024) {
        notice.value = '一份副本最多保存 30 轮问答，大小不超过 256 KiB。'
        return
      }
      const result = await request<{ chat: Summary }>('/api/chats', { method: 'POST', body })
      if (current !== generation) return
      copies.value.unshift(result.chat)
      notice.value = '已保存当前对话的副本。'
    } else if (item) {
      const path = '/api/chats/' + encodeURIComponent(item.id)
      if (action === 'open') {
        const result = await request<{ messages: Message[] }>(path)
        if (current === generation) selected.value = { title: item.title, messages: result.messages }
      } else {
        await request(path, { method: 'DELETE' })
        if (current === generation) copies.value = copies.value.filter(copy => copy.id !== item.id)
      }
    }
  } catch (err) {
    if (current !== generation) return
    if (err instanceof ApiError && [401, 403].includes(err.status)) {
      await load()
      return
    }
    notice.value = err instanceof ApiError && err.status === 409
      ? '账号已有 50 份副本，请先删除不需要的副本。'
      : '操作失败，浏览器中的对话仍保留。请稍后重试。'
  } finally {
    if (current === generation) busy.value = false
  }
}
</script>

<template>
  <template v-if="copies">
    <button aria-label="已保存的对话" title="已保存的对话" @click="dialog?.showModal()"><Cloud :size="21" /></button>
    <dialog ref="dialog" aria-labelledby="snapshot-title" @close="selected = undefined; notice = ''">
      <header>
        <button v-if="selected" aria-label="返回副本列表" @click="selected = undefined"><ArrowLeft :size="19" /></button>
        <h2 id="snapshot-title">{{ selected?.title || '已保存的对话' }}</h2>
        <button aria-label="关闭副本" @click="dialog?.close()"><X :size="20" /></button>
      </header>
      <template v-if="selected">
        <div v-for="(message, index) in selected.messages" :key="index" class="message">
          <strong>{{ message.role === 'user' ? '你' : 'Turbo 助手' }}</strong>
          <p>{{ message.content }}</p>
        </div>
      </template>
      <template v-else>
        <p class="intro">手动保存后，当前对话的标题和问答正文会上传到你的账号。后续对话不会自动同步。</p>
        <button class="save" aria-label="保存当前对话" :disabled="!chat.turns.length || pending || busy" @click="perform('save')">
          <CloudUpload :size="18" />保存当前对话
        </button>
        <p v-if="notice" role="status">{{ notice }}</p>
        <p v-if="!copies.length" class="intro">还没有保存的副本。</p>
        <div v-for="item in copies" :key="item.id" class="copy">
          <button class="open" :aria-label="'查看 ' + item.title" :disabled="busy" @click="perform('open', item)">
            {{ item.title }}<small>{{ new Date(item.createdAt).toLocaleString('zh-CN') }}</small>
          </button>
          <button :aria-label="'删除 ' + item.title" :disabled="busy" @click="perform('delete', item)"><Trash2 :size="17" /></button>
        </div>
      </template>
    </dialog>
  </template>
</template>

<style scoped>
dialog { width: min(520px, 94vw); max-height: 82dvh; padding: 22px; border: 1px solid var(--line); border-radius: 18px; background: var(--surface); color: var(--text); overflow-wrap: anywhere }
dialog::backdrop { background: #0a1c3959 }
header, .copy { display: flex; align-items: center; gap: 12px }
header h2 { flex: 1; min-width: 0; font-size: 19px }
dialog button { min-height: 36px; min-width: 32px }
dialog .save { width: 100%; margin: 16px 0; padding: 10px 14px; gap: 8px; color: var(--accent); background: var(--tint); border-radius: 10px }
dialog .save:disabled { cursor: not-allowed }
.copy, .message { border-top: 1px solid var(--line); padding: 14px 0 }
.message, .intro { margin-top: 14px }
.message p { margin-top: 6px; white-space: pre-wrap; line-height: 1.8 }
.intro, small { color: var(--muted); font-size: 14px }
dialog .open { display: block; flex: 1; text-align: left; min-width: 0 }
small { display: block; margin-top: 4px; font-size: 12px }
[role=status] { color: var(--accent); margin-bottom: 15px }
</style>
