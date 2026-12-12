// @vitest-environment jsdom
import { mount, flushPromises } from '@vue/test-utils'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import SavedChats from '../src/components/SavedChats.vue'
import { request, setToken } from '../src/api'

vi.mock('../src/api', async importOriginal => ({ ...await importOriginal<typeof import('../src/api')>(), request: vi.fn() }))
const api = vi.mocked(request)
const chat = {
  title: '我的提问', updated: 1,
  turns: [{ question: '问题', answer: '处理方式', slug: '', mode: 'local-search' as const, sources: [] }],
}
const props = { chat, pending: false }
beforeEach(() => {
  setToken('')
  api.mockReset()
  HTMLDialogElement.prototype.showModal = function () { this.open = true }
  HTMLDialogElement.prototype.close = function () { this.open = false }
})
afterEach(() => { localStorage.clear(); vi.restoreAllMocks() })

it('keeps the guest and unavailable-storage experiences local', async () => {
  const guest = mount(SavedChats, { props })
  expect(api).not.toHaveBeenCalled()
  expect(guest.find('button').exists()).toBe(false)
  guest.unmount()
  setToken('saved-session')
  api.mockRejectedValueOnce(new Error('unsupported'))
  const sqlite = mount(SavedChats, { props })
  await flushPromises()
  expect(sqlite.find('button').exists()).toBe(false)
  sqlite.unmount()
})

it('requires an explicit save, opens a private copy and deletes only that copy', async () => {
  setToken('saved-session')
  api.mockResolvedValueOnce({ chats: [] })
  const view = mount(SavedChats, { props })
  await flushPromises()
  expect(api).toHaveBeenCalledTimes(1)
  expect(api.mock.calls[0][0]).toBe('/api/chats')
  expect(api.mock.calls[0][1]?.body).toBeUndefined()
  await view.get('[aria-label="已保存的对话"]').trigger('click')
  expect(api).toHaveBeenCalledTimes(1)
  const saved = { id: 'copy1', title: '我的提问', createdAt: '2026-04-26' }
  api.mockResolvedValueOnce({ chat: saved })
  await view.get('[aria-label="保存当前对话"]').trigger('click')
  await flushPromises()
  const messages = [{ role: 'user', content: '问题' }, { role: 'assistant', content: '处理方式' }]
  expect(JSON.parse(String(api.mock.calls[1][1]?.body))).toEqual({ title: saved.title, messages })
  api.mockResolvedValueOnce({ messages })
  await view.get('[aria-label="查看 我的提问"]').trigger('click')
  await flushPromises()
  expect(view.text()).toContain('处理方式')
  await view.get('[aria-label="返回副本列表"]').trigger('click')
  vi.spyOn(window, 'confirm').mockReturnValue(true)
  api.mockResolvedValueOnce({ ok: true })
  await view.get('[aria-label="删除 我的提问"]').trigger('click')
  await flushPromises()
  expect(api).toHaveBeenLastCalledWith('/api/chats/copy1', { method: 'DELETE' })
  expect(view.find('[aria-label="查看 我的提问"]').exists()).toBe(false)
  expect(chat.turns).toHaveLength(1)
  view.unmount()
})

it('keeps local messages on save failure and ignores a previous account’s pending response', async () => {
  setToken('session-a')
  api.mockResolvedValueOnce({ chats: [{ id: 'a', title: '甲的副本', createdAt: '2026-04-26' }] })
  const view = mount(SavedChats, { props })
  await flushPromises()
  await view.get('[aria-label="已保存的对话"]').trigger('click')
  api.mockRejectedValueOnce(new Error('offline'))
  await view.get('[aria-label="保存当前对话"]').trigger('click')
  await flushPromises()
  expect(view.text()).toContain('浏览器中的对话仍保留')
  expect(chat.turns[0].answer).toBe('处理方式')

  let resolveDetail!: (result: unknown) => void
  api.mockImplementationOnce(() => new Promise(resolve => { resolveDetail = resolve }))
  await view.get('[aria-label="查看 甲的副本"]').trigger('click')
  api.mockResolvedValueOnce({ chats: [] })
  setToken('session-b')
  window.dispatchEvent(new StorageEvent('storage', { key: 'turbo-blog-admin-token' }))
  resolveDetail({ messages: [{ role: 'user', content: '甲的提问' }] })
  await flushPromises()
  expect(view.text()).not.toContain('甲的')
  expect(view.text()).toContain('还没有保存的副本')
  view.unmount()
})
