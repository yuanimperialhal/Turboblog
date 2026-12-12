// @vitest-environment jsdom
import { mount, flushPromises } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import { expect, it, vi } from 'vitest'
import App from '../src/App.vue'

vi.mock('../src/api', () => ({ request: async () => ({ title: 'Turbo Blog' }) }))

it('lets readers change theme and search from a different page', async () => {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: ['/', '/ask', '/editor', '/about'].map(path => ({
      path, component: { template: '<div />' },
    })),
  })
  await router.push('/ask')
  const wrapper = mount(App, { global: { plugins: [router] } })
  await wrapper.get('button[aria-label="切换深色模式"]').trigger('click')
  expect(document.documentElement.dataset.theme).toBe('dark')
  await wrapper.get('input[type=search]').setValue('技术')
  await wrapper.get('form').trigger('submit')
  await flushPromises()
  expect(router.currentRoute.value.path).toBe('/')
  expect(router.currentRoute.value.query.q).toBe('技术')
  wrapper.unmount()
})
