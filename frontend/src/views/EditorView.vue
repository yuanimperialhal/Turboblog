<script setup lang="ts">
import { nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { onBeforeRouteLeave, onBeforeRouteUpdate, useRoute, useRouter } from 'vue-router'
import { ArrowLeft, ChevronDown, ChevronRight, CloudCheck, Plus, X } from 'lucide-vue-next'
import { ApiError, request, setToken } from '../api'
import type { Post, PostSummary } from '../types'
import { draftOf, readDraft } from '../composables/editorDraft'
import EditorWorkspace from '../components/EditorWorkspace.vue'
import EditorLibrary from '../components/EditorLibrary.vue'

const route = useRoute()
const router = useRouter()
const phase = ref<'loading' | 'login' | 'ready' | 'failed'>('loading')
const username = ref('')
const password = ref('')
const useToken = ref(false)
const busy = ref(false)
const uploading = ref(false)
const fullscreen = ref(false)
const library = ref(false)
const publish = ref<HTMLDialogElement>()
const error = ref('')
const notice = ref('')
const post = ref<Post>()
const form = ref(draftOf())
const tag = ref('')
const tagField = ref<HTMLInputElement>()
const addingTag = ref(false)
const conflict = ref(false)
const unsaved = ref(false)
let generation = 0
let version = ''
let key = ''
let cached: string | null = null
const authorKey = 'turbo-blog-editor-author'

function draftKey(id?: string) {
  const user = localStorage.getItem(authorKey) || 'legacy'
  return 'turbo-blog:draft:' + encodeURIComponent(user) + ':' + (id || 'new')
}

function restore(source?: Post) {
  key = ''
  post.value = source
  form.value = draftOf(source)
  version = source?.updatedAt || ''
  conflict.value = false
  unsaved.value = false
  notice.value = source ? '已保存' : ''
  tag.value = ''
  addingTag.value = false
  try {
    const name = draftKey(source?.id)
    cached = localStorage.getItem(name)
    const copy = readDraft(cached)
    if (copy) {
      form.value = copy.form
      conflict.value = copy.version !== version
      version = copy.version
      notice.value = '已恢复本地草稿'
    }
    key = name
  } catch {
    error.value = '无法读取本地草稿，请手动保存。'
  }
}

// Never replace a draft another tab wrote after this one opened.
function checkLocal() {
  if (!key || localStorage.getItem(key) !== cached) throw new Error('本地草稿不可用或已在其他窗口修改。')
}

watch(form, () => {
  if (!key && phase.value !== 'ready') return
  try {
    checkLocal()
    const next = JSON.stringify({ form: form.value, version })
    localStorage.setItem(key, next)
    cached = next
    notice.value = '已自动保存到本机'
    unsaved.value = false
  } catch {
    notice.value = ''
    unsaved.value = true
  }
}, { deep: true, flush: 'sync' })

function clearDraft() {
  if (key && localStorage.getItem(key) === cached) localStorage.removeItem(key)
  cached = null
}

function checkAuthor() {
  if (key && key !== draftKey(post.value?.id)) {
    throw new Error('登录账号已切换，请在原账号下继续编辑。')
  }
}

function report(e: unknown) {
  if (e instanceof ApiError && e.status === 401) {
    error.value = phase.value === 'login' ? '用户名、密码或令牌不正确。' : '登录已过期，请重新登录。'
    if (!unsaved.value) {
      publish.value?.close()
      library.value = false
      phase.value = 'login'
      setToken('')
    }
  } else if (e instanceof ApiError && e.status === 409) {
    error.value = '文章地址已被使用，请修改 URL Slug 后重试。'
  } else {
    error.value = e instanceof Error ? e.message : '请求失败，请重试。'
  }
}

async function load() {
  const run = ++generation
  phase.value = 'loading'
  error.value = ''
  library.value = false
  const slug = String(route.params.slug || '')
  try {
    const { authenticated } = await request<{ authenticated: boolean }>('/api/auth/me')
    if (run !== generation) return
    if (!authenticated) {
      phase.value = 'login'
      return
    }
    const data = slug ? await request<{ post: Post }>('/api/posts/' + encodeURIComponent(slug)) : null
    if (run !== generation) return
    restore(data?.post)
    phase.value = 'ready'
  } catch (e) {
    if (run !== generation) return
    phase.value = 'failed'
    report(e)
  }
}

async function login() {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try {
    const body = useToken.value ? { token: password.value.trim() } : { username: username.value.trim(), password: password.value }
    const data = await request<{ token: string; user: { username: string } }>('/api/auth/login', {
      method: 'POST', body: JSON.stringify(body),
    })
    setToken(data.token)
    localStorage.setItem(authorKey, data.user.username)
    await load()
  } catch (e) {
    report(e)
  } finally {
    password.value = ''
    busy.value = false
  }
}

async function logout() {
  library.value = false
  if (!canLeave()) return
  busy.value = true
  try {
    await request('/api/auth/logout', { method: 'POST', body: '{}' })
    setToken('')
    localStorage.removeItem(authorKey)
    unsaved.value = false
    phase.value = 'login'
    fullscreen.value = false
    error.value = ''
  } catch (e) {
    report(e)
  } finally {
    busy.value = false
  }
}

function addTag() {
  const values = tag.value.split(/[,，]/).map(s => s.trim()).filter(Boolean)
  if (values.length) form.value.tags = [...new Set([...form.value.tags, ...values])]
  tag.value = ''
  addingTag.value = false
}

async function save(status: Post['status'], asNew = false) {
  if (busy.value || uploading.value) return
  error.value = ''
  addTag()
  if (!form.value.title.trim() || (status === 'published' && !form.value.content.trim())) {
    error.value = '请填写文章标题，发布前还需要填写正文。'
    publish.value?.close()
    return
  }
  const id = !asNew && post.value?.id
  if (id && post.value?.status === 'published' && status === 'draft' &&
    !confirm('保存为草稿将撤下当前已发布文章，确定继续吗？')) return
  busy.value = true
  try {
    checkAuthor()
    const url = '/api/posts' + (id ? '/' + encodeURIComponent(id) : '')
    if (id) {
      const latest = await request<{ post: Post }>(url)
      checkAuthor()
      if (latest.post.updatedAt !== version || latest.post.id !== id) {
        conflict.value = true
        publish.value?.close()
        return
      }
    }
    // Preserve fractional seconds exactly for the server's conditional update.
    const payload = { ...form.value, status, expectedUpdatedAt: id ? version : undefined }
    if (asNew) payload.slug = (payload.slug || payload.title).slice(0, 64) + '-' + Date.now()
    const saved = await request<{ post: Post }>(url, { method: id ? 'PUT' : 'POST', body: JSON.stringify(payload) })
    publish.value?.close()
    try { clearDraft() } catch { error.value = '已保存到服务器，本机草稿未能清理。' }
    phase.value = 'loading'
    restore(saved.post)
    busy.value = false
    if (route.params.slug !== saved.post.slug) {
      await router.replace({ name: 'editor', params: { slug: saved.post.slug } })
    } else {
      phase.value = 'ready'
      notice.value = status === 'published' ? '已发布' : '草稿已保存'
    }
  } catch (e) {
    if (id && e instanceof ApiError && e.status === 409 && e.message === 'Post has changed') {
      conflict.value = true
      publish.value?.close()
    } else {
      report(e)
    }
  } finally {
    busy.value = false
  }
}

function discard() {
  if (!confirm('确定放弃本地修改并重新加载服务器版本吗？')) return
  try {
    checkLocal()
    clearDraft()
    void load()
  } catch (e) { report(e) }
}

function select(item?: PostSummary) {
  library.value = false
  if (!item && !post.value) {
    if (!cached && !unsaved.value) return
    discard()
    return
  }
  void router.push({ name: 'editor', params: { slug: item?.slug || '' } })
}

function deleted(id: string) {
  try { localStorage.removeItem(draftKey(id)) } catch { error.value = '本地草稿未能清理。' }
  if (id === post.value?.id) {
    unsaved.value = false
    library.value = false
    void router.replace('/editor')
  }
}

function canLeave() {
  if (busy.value || uploading.value) return false
  return !unsaved.value || confirm('本地自动保存失败，离开将丢失当前修改。确定离开吗？')
}

function beforeUnload(event: BeforeUnloadEvent) {
  if (unsaved.value || busy.value || uploading.value) {
    event.preventDefault()
    event.returnValue = true
  }
}

function escape(event: KeyboardEvent) {
  if (event.key === 'Escape' && !document.querySelector('dialog[open]')) fullscreen.value = false
}

onBeforeRouteUpdate(canLeave)
onBeforeRouteLeave(canLeave)
watch(() => route.params.slug, load, { immediate: true })
onMounted(() => {
  window.addEventListener('beforeunload', beforeUnload)
  window.addEventListener('keydown', escape)
})
onBeforeUnmount(() => {
  generation++
  window.removeEventListener('beforeunload', beforeUnload)
  window.removeEventListener('keydown', escape)
})
</script>

<template>
  <main class="writing" :class="{ full: fullscreen }">
    <form v-if="phase === 'login'" class="login" @submit.prevent="login">
      <img :src="'/art/avatar.png'" width="54" height="54" alt="" />
      <h1>管理员登录</h1>
      <label v-if="!useToken">用户名<input v-model="username" name="username" required autocomplete="username" placeholder="输入用户名" /></label>
      <label>
        {{ useToken ? '管理员令牌' : '密码' }}
        <input v-model="password" name="password" type="password" autocomplete="current-password" required :placeholder="useToken ? '输入管理员令牌' : '输入密码'" />
      </label>
      <p v-if="error" role="alert">{{ error }}</p>
      <button class="primary" :disabled="busy" type="submit">进入写作后台</button>
      <button type="button" @click="useToken = !useToken; password = ''; error = ''">{{ useToken ? '使用用户名和密码' : '使用管理员令牌' }}</button>
    </form>
    <div v-else-if="phase === 'failed'" class="login">
      <p role="alert">{{ error }}</p>
      <button class="primary" @click="load">重试</button>
      <RouterLink to="/editor">返回写作首页</RouterLink>
    </div>
    <p v-else-if="phase === 'loading'" class="loading" role="status">正在加载编辑器…</p>
    <div v-else class="wrap-editor">
      <div class="dochead">
        <button :disabled="busy || uploading" @click="library = true"><ArrowLeft :size="20" />我的文章</button>
        <ChevronRight :size="16" />
        <strong>{{ post?.status === 'published' ? '编辑文章' : '编辑草稿' }}</strong>
        <span class="notice" role="status">
          <template v-if="busy">处理中…</template>
          <template v-else-if="notice"><CloudCheck :size="18" />{{ notice }}</template>
        </span>
        <div class="actions">
          <button class="secondary" :disabled="busy || uploading || conflict" @click="save('draft')">保存草稿</button>
          <button class="primary" :disabled="busy || uploading || conflict" @click="error = ''; publish?.showModal()">
            {{ post?.status === 'published' ? '更新文章' : '发布文章' }}<ChevronDown :size="17" />
          </button>
        </div>
      </div>
      <p v-if="error" role="alert">{{ error }} <button @click="error = ''">关闭</button></p>
      <p v-if="unsaved" role="alert">自动保存失败，可能有其他窗口正在编辑，请手动保存后再离开。</p>
      <p v-if="conflict" role="alert">
        服务器上的文章已经更新。为避免覆盖，请选择保留哪一版。
        <button :disabled="busy || uploading" @click="save('draft', true)">另存为新草稿</button>
        <button :disabled="busy || uploading" @click="discard">放弃本地修改</button>
      </p>
      <div class="paper" :inert="busy">
        <div class="meta">
          <input v-model="form.title" class="title" name="title" aria-label="文章标题" placeholder="输入文章标题" />
          <div class="tags">
            <button v-for="(label, index) in form.tags" :key="index" :aria-label="'移除标签 ' + label" @click="form.tags.splice(index, 1)">
              {{ label }}<X :size="14" />
            </button>
            <input v-if="addingTag" ref="tagField" v-model="tag" name="tag" aria-label="新标签" placeholder="回车添加" @blur="addTag"
              @keydown.enter.prevent="!$event.isComposing && addTag()" @keydown.esc="tag = ''; addingTag = false" />
            <button v-else class="add" @click="addingTag = true; nextTick(() => tagField?.focus())"><Plus :size="17" />添加标签</button>
          </div>
        </div>
        <EditorWorkspace v-model="form.content" v-model:fullscreen="fullscreen" @error="report" @uploading="uploading = $event" />
      </div>
      <dialog ref="publish" aria-label="文章设置" @cancel="busy && $event.preventDefault()">
        <form @submit.prevent="save('published')">
          <h2>文章设置</h2>
          <label>URL Slug<input v-model="form.slug" :disabled="busy" name="slug" placeholder="留空由系统生成" /></label>
          <label>摘要<textarea v-model="form.excerpt" :disabled="busy" name="excerpt" placeholder="用一两句话介绍文章" rows="4" /></label>
          <p v-if="error" role="alert">{{ error }}</p>
          <div class="actions">
            <button type="button" :disabled="busy" @click="publish?.close()">返回编辑</button>
            <button type="submit" class="primary" :disabled="busy">{{ post?.status === 'published' ? '确认更新' : '确认发布' }}</button>
          </div>
        </form>
      </dialog>
      <EditorLibrary v-if="library" :current="post?.id" @close="library = false" @select="select" @deleted="deleted" @logout="logout" />
    </div>
  </main>
</template>

<style>
.writing {
  --wash: color-mix(in srgb, var(--surface), var(--accent) 8%);
  --body-ink: color-mix(in srgb, var(--text), var(--muted) 40%);
  --danger: #bc4035;
  color: var(--text);
  background: color-mix(in srgb, var(--surface), var(--accent) 4%);
  min-height: calc(100dvh - var(--header-height));
  padding: 0 clamp(16px, 4vw, 64px) 40px;
}
html[data-theme=dark] .writing { --danger: #ff978a; background: var(--bg); }
.writing.full { position: fixed; inset: 0; z-index: 1000; padding: 0 12px 12px; overflow: auto; }
body:has(.writing.full), body:has(.writing dialog[open]) { overflow: hidden; }
.writing button {
  display: inline-flex; justify-content: center; align-items: center; gap: 8px;
  background: none; border: 0; font: inherit; color: inherit; padding: 0; cursor: pointer;
}
.writing button:hover { color: var(--accent); }
.writing button:disabled { cursor: default; opacity: .55; }
.writing .actions { display: flex; gap: 12px; margin-left: auto; }
.writing button.primary, .writing button.secondary {
  padding: 0 18px; height: 40px; font-size: 15px; border-radius: 9px; font-weight: 600;
  color: white; background: linear-gradient(115deg, #397eff, #2165e9); box-shadow: 0 4px 12px #3566d923;
}
.writing button.secondary { color: var(--body-ink); background: var(--surface); border: 1px solid color-mix(in srgb, var(--line), var(--accent) 20%); box-shadow: none; }
.writing button.primary:hover:not(:disabled), .writing button.secondary:hover:not(:disabled) { filter: brightness(.95); }
.writing dialog, .writing .login {
  width: min(90vw, 420px); padding: clamp(18px, 3vw, 30px); border: 1px solid var(--line);
  background: var(--surface); border-radius: 16px; color: var(--text);
  margin: auto; box-shadow: 0 12px 40px #152f5a0d;
}
.writing dialog::backdrop { background: #132f554f; }
.writing form, .writing .login { display: flex; flex-direction: column; gap: 18px; }
.writing .login { position: relative; top: clamp(20px, 8vh, 96px); margin-bottom: 100px; text-align: center; }
.writing .login img { border-radius: 100%; align-self: center; }
.writing .login h1 { font-size: 24px; margin: 0; }
.writing form label { font-size: 14px; color: var(--muted); text-align: left; }
.writing form input:not([type=checkbox]), .writing textarea {
  display: block; font: inherit; font-size: 16px; margin-top: 6px; width: 100%; color: var(--text);
  border: 1px solid var(--line); border-radius: 8px; background: var(--surface); padding: 9px 12px; resize: vertical;
}
.writing [role=alert] { color: var(--danger); font-size: 14px; margin-bottom: 8px; overflow-wrap: anywhere; }
.writing [role=alert] button { color: var(--accent); margin-left: 8px; }
</style>

<style scoped>
.wrap-editor { max-width: 1312px; margin: 0 auto; display: flex; flex-direction: column; min-height: calc(100dvh - var(--header-height) - 40px); }
.full .wrap-editor { max-width: none; min-height: calc(100dvh - 12px); }
.loading { text-align: center; padding-top: 10vh; color: var(--muted); }
.dochead, .meta, .tags, .notice { display: flex; align-items: center; }
.dochead { min-height: 86px; gap: 12px; color: var(--muted); flex-wrap: wrap; }
.dochead strong { color: var(--body-ink); }
.dochead > button { gap: 12px; }
.notice { font-size: 14px; gap: 7px; margin-left: 11px; }
.notice svg { color: #289775; }
.paper {
  display: flex; flex-direction: column; flex: 1 0 auto; height: calc(100dvh - var(--header-height) - 126px);
  min-height: 540px; overflow: hidden; background: var(--surface); border: 1px solid var(--line);
  border-radius: 16px; box-shadow: 0 5px 20px #334f7807;
}
.full .paper { height: calc(100dvh - 98px); }
.meta { min-height: 90px; padding: 10px 32px; gap: 16px; flex: none; }
.title { flex: 1; min-width: 0; font: inherit; font-size: 33px; font-weight: bold; letter-spacing: -.7px; color: var(--text); background: none; border: 0; outline: none; padding: 0; }
.title::placeholder { color: color-mix(in srgb, var(--muted), var(--surface) 26%); }
.tags { gap: 8px; color: var(--muted); font-size: 14px; flex-wrap: wrap; max-width: 55%; max-height: 110px; overflow: auto; }
.tags button:not(.add), .tags input {
  background: var(--wash); color: var(--accent); border-radius: 7px; padding: 5px 10px;
  overflow-wrap: anywhere; gap: 9px; max-width: 100%;
}
.tags input { width: 120px; border: 0; font: inherit; }
.tags .add { margin-left: 5px; }
@media (max-width: 759px) {
  .writing { padding: 0 10px 14px; }
  .dochead { gap: 6px; min-height: 82px; padding-block: 10px; font-size: 14px; }
  .dochead > button { gap: 4px; }
  .dochead > svg, .dochead strong { display: none; }
  .actions { gap: 6px; }
  .actions button.primary, .actions button.secondary { font-size: 13px; padding: 0 9px; gap: 3px; height: 35px; }
  .notice { order: 1; width: 100%; font-size: 12px; margin: 0; }
  .notice:empty { display: none; }
  .paper { height: calc(100dvh - var(--header-height) - 96px); min-height: 500px; border-radius: 12px; }
  .meta { padding: 10px 14px; flex-direction: column; align-items: stretch; gap: 6px; }
  .title { font-size: 23px; }
  .tags { max-width: 100%; max-height: 66px; font-size: 13px; }
  .tags .add { margin: 0; }
}
</style>
