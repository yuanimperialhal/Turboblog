// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import EditorView from '../src/views/EditorView.vue'

const post = {
  id: 'post_1', title: '周末', slug: '周末', content: '## 沿海慢车', tags: ['生活'],
  excerpt: '', status: 'draft', updatedAt: '2026-01-01T00:00:00Z', comments: [],
}
const comment = { id: 'comment_1', author: '读者', content: '写得好', status: 'pending', postId: post.id, postTitle: post.title }
const calls: { url: string, method: string, data: Record<string, unknown> }[] = []
let authenticated: boolean
let conflictOnWrite: boolean
let current: typeof post
let page: VueWrapper

beforeEach(() => {
  localStorage.clear()
  calls.length = 0
  current = { ...post }
  authenticated = true
  conflictOnWrite = false
  HTMLDialogElement.prototype.showModal = function () { this.open = true }
  HTMLDialogElement.prototype.close = function () { this.open = false }
  Range.prototype.getClientRects = () => [] as unknown as DOMRectList
  Range.prototype.getBoundingClientRect = () => new DOMRect()
  vi.stubGlobal('confirm', vi.fn(() => true))
  vi.stubGlobal('fetch', vi.fn(async (url: string, init: RequestInit) => {
    const path = new URL(url, location.href).pathname
    const method = init?.method || 'GET'
    const data = JSON.parse(String(init?.body || '{}'))
    calls.push({ url: path, method, data })
    if (path === '/api/auth/me') return Response.json({ authenticated })
    if (path === '/api/auth/login') {
      authenticated = true
      return Response.json({ token: 'session', user: { username: data.username || 'admin' } })
    }
    if (path === '/api/auth/logout') return Response.json({ ok: true })
    if (path === '/api/uploads') return Response.json({ image: { url: '/assets/uploads/a.png' } })
    if (path === '/api/admin/comments') return Response.json({ comments: [comment] })
    if (path === '/api/admin/comments/comment_1') return Response.json({ comment: { ...comment, ...data } })
    if (path === '/api/posts' && method === 'GET') return Response.json({ posts: [current] })
    if (path.startsWith('/api/posts')) {
      if (method === 'PUT' && conflictOnWrite) return Response.json({ error: 'Post has changed' }, { status: 409 })
      if (method !== 'GET') current = { ...current, ...data }
      return Response.json({ post: current })
    }
    throw new Error(path)
  }))
})
afterEach(() => {
  page?.unmount()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

async function visit(path = '/editor/周末') {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/editor/:slug?', name: 'editor', component: EditorView },
      { path: '/', component: { template: '<p>首页</p>' } },
    ],
  })
  await router.push(path)
  page = mount({ template: '<router-view />' }, { global: { plugins: [router] }, attachTo: document.body })
  await flushPromises()
  return router
}

async function click(label: string) {
  const button = page.findAll('button').find(b => (b.attributes('aria-label') || b.text().trim()) === label)
  expect(button, label).toBeDefined()
  await button!.trigger('click')
  await flushPromises()
}

it('requires a session before reading a draft, supports login and logout', async () => {
  authenticated = false
  await visit()
  expect(calls.some(c => c.url.startsWith('/api/posts'))).toBe(false)
  await page.get('[name=username]').setValue('admin')
  await page.get('[name=password]').setValue('password')
  await page.get('form').trigger('submit')
  await flushPromises()
  expect(calls.find(c => c.url === '/api/auth/login')?.data).toEqual({ username: 'admin', password: 'password' })
  expect(page.get('.markdown-body h2').text()).toBe('沿海慢车')
  await click('我的文章')
  await click('退出登录')
  expect(calls.some(c => c.url === '/api/auth/logout')).toBe(true)
  expect(page.find('[name=title]').exists()).toBe(false)
})

it('autosaves only locally, keeps drafts separate and refuses to overwrite a newer server version', async () => {
  const router = await visit()
  await page.get('[name=title]').setValue('本地草稿')
  await router.push('/editor')
  await flushPromises()
  expect((page.get('[name=title]').element as HTMLInputElement).value).toBe('')
  await router.push('/editor/周末')
  await flushPromises()
  expect((page.get('[name=title]').element as HTMLInputElement).value).toBe('本地草稿')
  current.updatedAt = '2026-02-02T00:00:00Z'
  await click('保存草稿')
  expect(calls.every(c => c.method === 'GET')).toBe(true)
  expect(page.text()).toContain('服务器')
})

it('creates a draft, edits tags and settings, then publishes by id', async () => {
  await visit('/editor')
  await page.get('[name=title]').setValue('周末')
  await click('添加标签')
  await page.get('[name=tag]').setValue('随笔')
  await page.get('[name=tag]').trigger('keydown', { key: 'Enter' })
  await click('加粗')
  expect(page.get('.markdown-body strong').text()).toBeTruthy()
  await click('保存草稿')
  expect(calls.find(c => c.url === '/api/posts' && c.method === 'POST')?.data).toMatchObject({
    title: '周末', tags: ['随笔'], status: 'draft',
  })
  await click('发布文章')
  await page.get('[name=slug]').setValue('周末-生活')
  await page.get('[name=excerpt]').setValue('摘要')
  await click('确认发布')
  expect(calls.find(c => c.method === 'PUT' && c.url === '/api/posts/post_1')?.data).toMatchObject({
    slug: '周末-生活', excerpt: '摘要', status: 'published',
  })
  vi.stubGlobal('confirm', vi.fn(() => false))
  await click('保存草稿')
  expect(confirm).toHaveBeenCalled()
  expect(calls.filter(c => c.method === 'PUT')).toHaveLength(1)
})

it('supports undo, redo, image uploads, fullscreen and preview controls', async () => {
  await visit('/editor')
  await click('引用')
  expect(page.find('blockquote').exists()).toBe(true)
  await click('撤销')
  expect(page.find('blockquote').exists()).toBe(false)
  await click('重做')
  expect(page.find('blockquote').exists()).toBe(true)
  const file = page.get('input[type=file]')
  Object.defineProperty(file.element, 'files', { value: [new File(['image'], 'a.png', { type: 'image/png' })] })
  await file.trigger('change')
  await vi.waitFor(() => expect(page.get('.markdown-body img').attributes('src')).toBe('/assets/uploads/a.png'))
  await click('全屏')
  await click('退出全屏')
  await click('同步滚动')
  expect(page.get('[role=switch]').attributes('aria-checked')).toBe('false')
  await page.get('select').setValue('preview')
  expect(page.get('.cm-editor').isVisible()).toBe(false)
})

it('reviews comments separately and deletes a post only after confirmation', async () => {
  await visit()
  await page.get('[name=title]').setValue('保持编辑')
  await click('我的文章')
  await click('评论审核')
  await click('通过')
  expect(calls.find(c => c.url.endsWith('/comment_1'))?.data).toEqual({ status: 'approved' })
  await click('文章列表')
  vi.stubGlobal('confirm', vi.fn(() => false))
  await click('删除文章')
  expect(calls.some(c => c.method === 'DELETE')).toBe(false)
  expect((page.get('[name=title]').element as HTMLInputElement).value).toBe('保持编辑')
  vi.stubGlobal('confirm', vi.fn(() => true))
  await click('删除文章')
  expect(calls.some(c => c.url === '/api/posts/post_1' && c.method === 'DELETE')).toBe(true)
})

it('isolates autosaves across authors and recovers after signing in again', async () => {
  authenticated = false
  await visit('/editor')
  async function signIn(user: string) {
    await page.get('[name=username]').setValue(user)
    await page.get('[name=password]').setValue('password')
    await page.get('form').trigger('submit')
    await flushPromises()
  }
  await signIn('first')
  await page.get('[name=title]').setValue('第一份草稿')
  await click('我的文章')
  await click('退出登录')
  await signIn('second')
  expect((page.get('[name=title]').element as HTMLInputElement).value).toBe('')
  await click('我的文章')
  await click('退出登录')
  await signIn('first')
  expect((page.get('[name=title]').element as HTMLInputElement).value).toBe('第一份草稿')
})

it('keeps edits on a duplicate slug and does not leak the server error into the draft', async () => {
  await visit('/editor')
  await page.get('[name=title]').setValue('重名')
  vi.mocked(fetch).mockResolvedValueOnce(Response.json({ error: 'Post already exists' }, { status: 409 }))
  await click('保存草稿')
  expect(page.text()).toContain('文章地址已被使用')
  expect((page.get('[name=title]').element as HTMLInputElement).value).toBe('重名')
})

it('does not insert uploaded images over selected prose', async () => {
  await visit('/editor')
  await click('加粗')
  const file = page.get('input[type=file]')
  Object.defineProperty(file.element, 'files', { value: [new File(['image'], 'a.png', { type: 'image/png' })] })
  await file.trigger('change')
  await vi.waitFor(() => expect(page.find('.markdown-body img').exists()).toBe(true))
  expect(page.get('.markdown-body').text()).toContain('加粗文字')
})

it('blocks saving a stale open tab after the active account changes', async () => {
  await visit()
  await page.get('[name=title]').setValue('原账号草稿')
  localStorage.setItem('turbo-blog-editor-author', 'other')
  await click('保存草稿')
  expect(calls.every(c => c.method === 'GET')).toBe(true)
  expect(page.text()).toContain('账号')
})

it('sends the precise version on update and keeps the local text when a concurrent save wins', async () => {
  current.updatedAt = '2026-01-01T00:00:00.123456Z'
  await visit()
  await page.get('[name=title]').setValue('我的修改')
  conflictOnWrite = true
  await click('保存草稿')
  expect(calls.find(c => c.method === 'PUT')?.data.expectedUpdatedAt).toBe(current.updatedAt)
  expect(page.text()).toContain('服务器上的文章已经更新')
  expect((page.get('[name=title]').element as HTMLInputElement).value).toBe('我的修改')
  expect(page.text()).not.toContain('文章地址已被使用')
  await click('另存为新草稿')
  const copy = calls.find(c => c.method === 'POST' && c.url === '/api/posts')
  expect(copy?.data).toMatchObject({ title: '我的修改', status: 'draft' })
  expect(copy?.data).not.toHaveProperty('expectedUpdatedAt')
})
