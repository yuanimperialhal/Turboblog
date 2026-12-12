import type { PostSummary } from './types'

const artwork = { 技术: 'tech', 生活: 'train', 札记: 'notes' } as const

export function categoryOf(post: Pick<PostSummary, 'tags'>): keyof typeof artwork {
  if (post.tags.includes('技术')) return '技术'
  if (post.tags.includes('生活')) return '生活'
  return '札记'
}

export function coverFor(post: Pick<PostSummary, 'tags' | 'slug'>): string {
  return '/art/' + artwork[categoryOf(post)] + '.webp'
}

export function formatDate(date: string): string {
  return new Intl.DateTimeFormat('zh-CN', {
    year: 'numeric', month: '2-digit', day: '2-digit',
  }).format(new Date(date)).replaceAll('/', '.')
}
