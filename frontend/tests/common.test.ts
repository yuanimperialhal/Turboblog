// @vitest-environment jsdom
import { afterEach, expect, it, vi } from 'vitest'
import { request, setToken } from '../src/api'
import { renderMarkdown } from '../src/markdown'
import { categoryOf, coverFor } from '../src/art'

afterEach(() => {
  setToken('')
  vi.unstubAllGlobals()
})

it('sends the active session only to the local API, and drops it on logout', async () => {
  const fetcher = vi.fn<typeof fetch>().mockImplementation(async () => Response.json({ ok: true }))
  vi.stubGlobal('fetch', fetcher)
  setToken('unit-test')
  await expect(request('/api/auth/me')).resolves.toEqual({ ok: true })
  expect(new Headers(fetcher.mock.calls[0][1]?.headers).get('Authorization')).toBe('Bearer unit-test')
  await expect(request('https://example.invalid/api/posts')).rejects.toThrow()
  setToken('')
  await request('/api/posts')
  expect(new Headers(fetcher.mock.calls[1][1]?.headers).has('Authorization')).toBe(false)
})

it('keeps API status and server error messages', async () => {
  vi.stubGlobal('fetch', async () => Response.json({ error: 'Post not found' }, { status: 404 }))
  await expect(request('/api/posts/missing')).rejects.toMatchObject({ status: 404, message: 'Post not found' })
})

it('renders rich text and uploaded images without executing HTML or script URLs', () => {
  const node = document.createElement('div')
  node.innerHTML = renderMarkdown('## 标题\n\n**正文** ![图](/assets/uploads/x.png)\n\n<script>alert(1)</script> [x](javascript:alert(1))')
  expect(node.querySelector('h2')?.textContent).toBe('标题')
  expect(node.querySelector('strong')?.textContent).toBe('正文')
  expect(node.querySelector('img')?.getAttribute('src')).toBe('/assets/uploads/x.png')
  expect(node.querySelector('script,a')).toBeNull()
})

it.each([['技术', 'tech'], ['生活', 'train'], ['札记', 'notes']])('assigns artwork to %s posts', (tag, file) => {
  const post = { tags: [tag], slug: 'sample' }
  expect(categoryOf(post)).toBe(tag)
  expect(coverFor(post)).toBe('/art/' + file + '.webp')
})
