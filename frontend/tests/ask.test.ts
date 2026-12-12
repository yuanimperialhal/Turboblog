// @vitest-environment jsdom
import { flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { request } from '../src/api'
import AskView from '../src/views/AskView.vue'

vi.mock('../src/api', () => ({ request: vi.fn() }))
const api = vi.mocked(request)
const posts = [
  { slug: 'light', title: '轻量博客', status: 'published', tags: ['技术'], publishedAt: '2026-04-26' },
  { slug: 'note', title: '关于记录', status: 'published', tags: ['札记'], publishedAt: '2026-04-18' },
]
const answer = {
  answer: '1. **正文优先** [1]\n\n<script>alert(1)</script>',
  mode: 'local-search',
  sources: [{ ...posts[0], url: 'javascript:alert(1)' }],
}

async function setup(path = '/ask') {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: '/ask', component: AskView }, { path: '/post/:slug', component: { template: '<div/>' } }],
  })
  await router.push(path)
  api.mockResolvedValueOnce({ posts })
  const view = mount(AskView, { global: { plugins: [router] } })
  await flushPromises()
  const click = (label: string) => view.get('button[aria-label="' + label + '"]').trigger('click')
  const ask = async (question: string) => {
    await view.get('textarea').setValue(question)
    await view.get('form').trigger('submit')
    await flushPromises()
  }
  return { view, ask, click, router }
}

beforeEach(() => {
  localStorage.clear()
  api.mockReset()
})
afterEach(() => vi.restoreAllMocks())

it('distinguishes Pi Agent answers and keeps their source links after restoring history', async () => {
  const { view, ask } = await setup()
  api.mockResolvedValueOnce({ ...answer, mode: 'pi-agent', model: 'test-model' })
  await ask('如何轻量化？')
  expect(view.text()).toContain('Pi Agent · test-model')
  view.unmount()
  const restored = await setup()
  expect(restored.view.text()).toContain('Pi Agent · test-model')
  expect(restored.view.get('.ask-cite').attributes('href')).toBe('/post/light')
  restored.view.unmount()
})

it('uses the article route, safely renders model text and only links to internal sources', async () => {
  const { view, ask, router } = await setup('/ask?slug=light')
  api.mockResolvedValueOnce(answer)
  await ask('如何轻量化？')
  expect(api).toHaveBeenCalledWith('/api/ai/ask', expect.objectContaining({ method: 'POST' }))
  expect(JSON.parse(String(api.mock.calls[1]![1]?.body))).toEqual({ question: '如何轻量化？', slug: 'light' })
  expect(view.find('script').exists()).toBe(false)
  expect(view.text()).toContain('<script>alert(1)</script>')
  expect(view.findAll('a[href="/post/light"]')).toHaveLength(2)
  expect(view.text()).toContain('2026.04.26')
  await router.push('/ask?slug=note')
  expect((view.get('select').element as HTMLSelectElement).value).toBe('note')
  expect(view.text()).not.toContain('正文优先')
  view.unmount()
})

it('sends recent same-scope history, supports follow-ups, regeneration, and all articles', async () => {
  const { view, ask, click } = await setup()
  api.mockResolvedValue(answer)
  await ask('如何轻量化？')
  await view.get('.ask-prompts button').trigger('click')
  await flushPromises()
  const follow = JSON.parse(String(api.mock.calls[2]![1]?.body))
  expect(follow.history).toEqual([{ role: 'user', content: '如何轻量化？' }, { role: 'assistant', content: answer.answer }])
  await click('重新回答')
  await flushPromises()
  expect(JSON.parse(String(api.mock.calls[3]![1]?.body))).toEqual(follow)
  expect(view.findAll('.ask-question')).toHaveLength(2)
  await view.get('select').setValue('note')
  await ask('请总结一下')
  expect(JSON.parse(String(api.mock.calls[4]![1]?.body))).toEqual({ question: '请总结一下', slug: 'note' })
  view.unmount()
})

it('keeps feedback and chats locally, allows copy, new chat, sidebar toggle, restore and delete', async () => {
  const copy = vi.fn().mockResolvedValue(undefined)
  Object.defineProperty(navigator, 'clipboard', { value: { writeText: copy }, configurable: true })
  const { view, ask, click } = await setup()
  api.mockResolvedValueOnce(answer)
  await ask('如何轻量化？')
  await click('复制回答')
  expect(copy).toHaveBeenCalledWith(answer.answer)
  await click('有帮助')
  await click('收起侧栏')
  await click('展开侧栏')
  await click('新建对话')
  expect(view.text()).not.toContain('正文优先')
  await view.get('.ask-history-item').trigger('click')
  expect(view.text()).toContain('正文优先')
  view.unmount()
  const restored = await setup()
  expect(restored.view.get('[aria-label="有帮助"]').attributes('aria-pressed')).toBe('true')
  vi.spyOn(window, 'confirm').mockReturnValue(true)
  await restored.click('对话选项')
  await restored.click('删除对话')
  expect(restored.view.find('.ask-history-item').exists()).toBe(false)
  restored.view.unmount()
})

it('rejects short questions, keeps failed input, and ignores a stale request after new chat', async () => {
  const { view, ask, click } = await setup()
  await ask('?')
  expect(api).toHaveBeenCalledTimes(1)
  expect(view.get('[role="alert"]').text()).toContain('两个')
  api.mockRejectedValueOnce(new Error('请求失败'))
  await ask('博客问题')
  expect(view.get('[role="alert"]').text()).toContain('请求失败')
  expect((view.get('textarea').element as HTMLTextAreaElement).value).toBe('博客问题')
  let finish!: (value: unknown) => void
  api.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
  await ask('再问一次')
  expect(view.get('button[type="submit"]').attributes('disabled')).toBeDefined()
  await click('新建对话')
  finish(answer)
  await flushPromises()
  expect(view.text()).not.toContain('正文优先')
  view.unmount()
})

it('restores the article thread after returning from a citation and syncs scope changes with the URL', async () => {
  const initial = await setup('/ask?slug=note')
  api.mockResolvedValueOnce(answer)
  await initial.ask('请总结一下')
  initial.view.unmount()
  const restored = await setup('/ask?slug=note')
  expect(restored.view.text()).toContain('正文优先')
  await restored.view.get('select').setValue('')
  await flushPromises()
  expect(restored.router.currentRoute.value.fullPath).toBe('/ask')
  restored.view.unmount()
})

it('keeps the mobile sidebar closed, handles IME input and malformed storage, and shows no-source answers', async () => {
  vi.spyOn(window, 'innerWidth', 'get').mockReturnValue(390)
  localStorage.setItem('turbo.ask.v1', 'invalid json')
  const { view, click } = await setup()
  expect(view.find('aside').exists()).toBe(false)
  await click('展开侧栏')
  await click('新建对话')
  expect(view.find('aside').exists()).toBe(false)
  const input = view.get('textarea')
  await input.setValue('没有关键词')
  await input.trigger('keydown', { key: 'Enter', isComposing: true })
  expect(api).toHaveBeenCalledTimes(1)
  api.mockResolvedValueOnce({ mode: 'local-search', answer: '没有匹配文章', sources: [] })
  await input.trigger('keydown', { key: 'Enter' })
  await flushPromises()
  expect(view.text()).toContain('没有匹配文章')
  expect(view.find('.ask-sources').exists()).toBe(false)
  view.unmount()
})
