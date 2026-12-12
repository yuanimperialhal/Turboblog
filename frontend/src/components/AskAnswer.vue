<script setup lang="ts">
import { computed, ref } from 'vue'
import { ArrowUpRight, BookOpen, Copy, RotateCw, ThumbsDown, ThumbsUp } from 'lucide-vue-next'
import type { PostSummary } from '../types'
import type { Turn } from '../composables/ask'
import { coverFor } from '../art'

const props = defineProps<{ turn: Turn; posts: PostSummary[]; latest: boolean; busy: boolean }>()
defineEmits<{ retry: []; rate: [value: 'up' | 'down'] }>()
const copied = ref('')
const modeLabel = computed(() => {
  if (props.turn.mode === 'pi-agent') return ['Pi Agent', props.turn.model].filter(Boolean).join(' · ')
  return props.turn.mode === 'rag-model' ? props.turn.model : '本地检索'
})
const avatar = '/art/avatar.png'
const sources = computed(() => props.turn.sources.map(source => {
  const post = props.posts.find(post => post.slug === source.slug)
  return {
    title: source.title,
    path: '/post/' + encodeURIComponent(source.slug),
    image: post && coverFor(post),
    meta: post && [post.tags[0], (post.publishedAt || post.createdAt)?.slice(0, 10).replaceAll('-', '.')].filter(Boolean).join(' · '),
  }
}))

// Only format emphasis, numbered lines, and verified source indices. All other text stays literal.
const lines = computed(() => props.turn.answer.trim().split(/\n+/).map(line => {
  const number = line.match(/^\s*(\d+[.、])\s+/)?.[1]
  const parts = line.replace(/^\s*\d+[.、]\s+/, '').split(/(\*\*.+?\*\*|\[\d+\])/).map(text => ({
    text,
    bold: /^\*\*.+\*\*$/.test(text),
    source: /^\[\d+\]$/.test(text) ? sources.value[Number(text.slice(1, -1)) - 1] : undefined,
  }))
  return { number, parts }
}))

async function copy() {
  try {
    await navigator.clipboard.writeText(props.turn.answer)
    copied.value = '已复制'
  } catch {
    copied.value = '复制失败，请手动选择文字复制。'
  }
}
</script>

<template>
  <div class="ask-author">
    <img :src="avatar" alt="" width="40" height="40" />
    <strong>Turbo 助手</strong>
    <span><BookOpen :size="16" />已参考 {{ sources.length }} 篇文章</span>
  </div>
  <div class="ask-reply">
    <p v-for="(line, index) in lines" :key="index">
      <b v-if="line.number">{{ line.number }}</b>
      <span>
        <template v-for="(part, j) in line.parts" :key="j">
          <strong v-if="part.bold">{{ part.text.slice(2, -2) }}</strong>
          <RouterLink v-else-if="part.source" :to="part.source.path" class="ask-cite" :aria-label="part.source.title">
            {{ part.text.slice(1, -1) }}
          </RouterLink>
          <template v-else>{{ part.text }}</template>
        </template>
      </span>
    </p>
    <template v-if="sources.length">
      <h3>参考文章</h3>
      <div class="ask-sources">
        <RouterLink v-for="(source, i) in sources" :key="i" :to="source.path" :title="source.title">
          <img v-if="source.image" :src="source.image" alt="" />
          <div>
            <strong>{{ source.title }}</strong>
            <small>[{{ i + 1 }}]　{{ source.meta }}</small>
          </div>
          <ArrowUpRight :size="17" />
        </RouterLink>
      </div>
    </template>
    <div class="ask-feedback">
      <button aria-label="复制回答" title="复制回答" @click="copy"><Copy :size="17" /></button>
      <button aria-label="有帮助" title="有帮助" :aria-pressed="turn.feedback === 'up'" @click="$emit('rate', 'up')">
        <ThumbsUp :size="17" />
      </button>
      <button aria-label="没帮助" title="没帮助" :aria-pressed="turn.feedback === 'down'" @click="$emit('rate', 'down')">
        <ThumbsDown :size="17" />
      </button>
      <button v-if="latest" aria-label="重新回答" title="重新回答" :disabled="busy" @click="$emit('retry')">
        <RotateCw :size="17" />
      </button>
      <small role="status">{{ copied || modeLabel }}</small>
    </div>
  </div>
</template>
