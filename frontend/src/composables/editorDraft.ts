import type { Post } from '../types'

export type Draft = Pick<Post, 'title' | 'slug' | 'content' | 'excerpt' | 'tags'>

export function draftOf(post?: Post): Draft {
  const { title = '', slug = '', content = '', excerpt = '', tags = [] } = post || {}
  return { title, slug, content, excerpt, tags: [...tags] }
}

// Save the version we started editing, not a fresh timestamp after a reload.
export function readDraft(value: string | null) {
  if (!value) return null
  const { form, version } = JSON.parse(value)
  if (typeof version !== 'string' || !form ||
    ![form.title, form.slug, form.content, form.excerpt].every(s => typeof s === 'string') ||
    !Array.isArray(form.tags) || !form.tags.every((s: unknown) => typeof s === 'string')) {
    throw new Error('本地草稿格式错误')
  }
  return { form: draftOf(form), version: version as string }
}
