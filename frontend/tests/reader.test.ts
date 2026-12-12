// @vitest-environment jsdom
import { beforeEach, afterEach, it, expect, vi } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import HomeView from '../src/views/HomeView.vue'
import PostView from '../src/views/PostView.vue'
import { request } from '../src/api'

vi.mock('../src/api', () => ({ request: vi.fn() }))

const post = {
  id: '1', title: '海风', slug: '海风', tags: ['生活'], excerpt: '周末的海边', readingMinutes: 3,
  content: '## 清晨\n\n一段正文', status: 'published', createdAt: '2026-05-08',
  comments: [{ approved: false, content: '待审核' }, { approved: true, author: '访客', content: '已通过', createdAt: '2026-05-09' }],
}
const posts = [post, { ...post, id: '2', title: '开发', slug: 'tech', tags: ['技术'] }]

async function setup(path: string) {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/', name: 'home', component: HomeView },
      { path: '/ask', name: 'ask', component: HomeView },
      { path: '/about', name: 'about', component: HomeView },
      { path: '/post/:slug', name: 'post', component: PostView },
    ],
  })
  await router.push(path)
  const wrapper = mount(path.startsWith('/post') ? PostView : HomeView, { global: { plugins: [router] } })
  await flushPromises()
  return wrapper
}

beforeEach(() => {
  vi.mocked(request).mockImplementation(async url => {
    if (url === '/api/captcha') return { captcha: { id: 'q', question: '1 + 2 = ?' } }
    if (url.endsWith('/comments')) return { message: '等待审核后展示' }
    if (url.startsWith('/api/posts/')) return { post }
    return { posts }
  })
})
afterEach(() => { vi.resetAllMocks() })

it('shows real posts and filters by category', async () => {
  const wrapper = await setup('/')
  expect(wrapper.text()).toContain('海风')
  expect(wrapper.text()).toContain('3 分钟阅读')
  await wrapper.findAll('button').find(button => button.text() === '技术')!.trigger('click')
  await flushPromises()
  expect(wrapper.text()).not.toContain('海风')
  expect(wrapper.text()).toContain('开发')
  wrapper.unmount()
})

it('loads a Chinese slug, builds the outline and submits comments with a fresh captcha', async () => {
  const wrapper = await setup('/post/海风')
  expect(vi.mocked(request).mock.calls[0][0]).toBe('/api/posts/' + encodeURIComponent('海风'))
  expect(wrapper.text()).toContain('清晨')
  expect(wrapper.text()).not.toContain('待审核')
  expect(wrapper.text()).toContain('已通过')
  await wrapper.get('textarea').setValue('留言内容')
  await wrapper.get('input[name=captchaAnswer]').setValue('3')
  await wrapper.get('form').trigger('submit')
  await flushPromises()
  expect(wrapper.text()).toContain('等待审核后展示')
  expect(vi.mocked(request).mock.calls.filter(([url]) => url === '/api/captcha')).toHaveLength(2)
  wrapper.unmount()
})
