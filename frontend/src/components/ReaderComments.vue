<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { RefreshCw } from 'lucide-vue-next'
import { request } from '../api'
import type { Comment } from '../types'
import { formatDate } from '../art'

const props = defineProps<{ slug: string; comments: Comment[] }>()
const author = ref('')
const content = ref('')
const captcha = ref<{ id: string; question: string }>()
const answer = ref('')
const message = ref('')
const refreshing = ref(false)
const submitting = ref(false)

async function refreshCaptcha() {
  refreshing.value = true
  captcha.value = undefined
  answer.value = ''
  try {
    const data = await request<{ captcha: { id: string; question: string } }>('/api/captcha')
    captcha.value = data.captcha
  } catch {
    captcha.value = undefined
  } finally {
    refreshing.value = false
  }
}

const errors: Record<string, string> = {
  'Captcha verification failed': '验证码错误或已过期，请重新计算。',
  'Comment is too short': '评论至少需要两个字。',
  'Comment contains sensitive words': '评论包含敏感词，请调整内容。',
  'Too many comments. Please try again later.': '留言次数过多，请稍后重试。',
}

async function submit() {
  if (!captcha.value || submitting.value) return
  submitting.value = true
  message.value = ''
  try {
    const result = await request<{ message: string }>('/api/posts/' + encodeURIComponent(props.slug) + '/comments', {
      method: 'POST',
      body: JSON.stringify({
        author: author.value.trim(), content: content.value.trim(),
        captchaId: captcha.value.id, captchaAnswer: answer.value.trim(),
      }),
    })
    message.value = result.message || '评论已提交，等待审核。'
    content.value = ''
  } catch (error) {
    message.value = (error instanceof Error && errors[error.message]) || '提交失败，请稍后重试。'
  } finally {
    await refreshCaptcha()
    submitting.value = false
  }
}

onMounted(refreshCaptcha)
</script>

<template>
  <section id="comments">
    <h2>评论（{{ comments.length }}）</h2>
    <div v-for="item in comments" :key="item.id" class="comment">
      <strong>{{ item.author }}</strong>
      <time>{{ formatDate(item.createdAt) }}</time>
      <p>{{ item.content }}</p>
    </div>
    <form @submit.prevent="submit">
      <label>昵称<input v-model="author" maxlength="40" placeholder="匿名" /></label>
      <label>评论内容<textarea v-model="content" rows="4" minlength="2" maxlength="2000" required placeholder="写下你的想法…" /></label>
      <div class="verify">
        <label>
          {{ refreshing ? '正在加载…' : captcha?.question || '验证码获取失败' }}
          <input v-model="answer" name="captchaAnswer" aria-label="验证码" placeholder="计算结果"
            :disabled="!captcha" required inputmode="numeric" autocomplete="off" />
        </label>
        <button type="button" aria-label="刷新验证码" :disabled="refreshing || submitting" @click="refreshCaptcha"><RefreshCw :size="17" /></button>
        <button class="blog-button" :disabled="submitting || !captcha">{{ submitting ? '提交中…' : '提交评论' }}</button>
      </div>
      <p v-if="message" role="status">{{ message }}</p>
    </form>
  </section>
</template>

<style scoped>
section { border-top: 1px solid var(--line); margin-top: 48px; padding-top: 34px }
.comment { padding-block: 20px; border-bottom: 1px solid var(--line); overflow-wrap: anywhere }
time { color: var(--muted); margin-left: 14px; font-size: 14px }
p { margin-top: 8px; line-height: 1.8; white-space: pre-wrap }
form, label { display: grid; gap: 8px; min-width: 0 }
form { margin-top: 24px; gap: 16px }
input, textarea { width: 100%; padding: 12px; border: 1px solid var(--line); background: var(--bg); border-radius: 9px; resize: vertical }
.verify, .verify label { display: flex; gap: 12px; align-items: center; flex-wrap: wrap }
.verify input { width: 104px }
.verify button[type=button] { color: var(--muted) }
.blog-button { margin-left: auto }
</style>
