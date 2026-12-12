import type { AgentTool } from '@earendil-works/pi-agent-core'
import { int, obj, opt, str } from '@earendil-works/pi-schema'
import type { Config } from './config.js'

export const slugPattern = /^[a-z0-9一-龥][a-z0-9一-龥-]{0,79}$/u
const limit = opt(int({ minimum: 1, maximum: 8 }))
const search = obj({ query: str({ minLength: 1, maxLength: 300 }), limit })
const list = obj({ limit })
const definitions = [
  ['search_knowledge', '在已发布文章中检索相关知识片段', search],
  ['search_articles', '按关键词搜索已发布文章', search],
  ['get_article', '按文章 slug 获取已发布正文', obj({ slug: str({ pattern: slugPattern.source }) })],
  ['get_latest_posts', '查找最新发布的文章', list],
  ['get_article_categories', '列出已发布文章的分类和对应来源', list],
] as const

export type Source = {
  title: string
  slug: string
  tags?: string[]
  excerpt?: string
  passages?: { snippet: string }[]
}
type EvidenceResult = {
  sources?: Source[]
  article?: { slug: string; content: string }
}

// Each request owns a single numbering scheme and a shared character budget.
export class Evidence {
  private readonly slugs: string[] = []
  private calls = 0
  private remaining: number

  constructor(private readonly cfg: Config, private readonly scope: string) {
    this.remaining = cfg.maxChars
  }

  collect({ sources, article }: EvidenceResult) {
    let text = ''
    for (const source of sources ?? []) {
      const { slug, title } = source
      if (!slugPattern.test(slug) || !title || (this.scope && slug !== this.scope)) continue
      const number = this.slugs.includes(slug) ? this.slugs.indexOf(slug) + 1 : this.slugs.length + 1
      if (number > 8) continue
      // A classification must fit alongside its own numbered article, never as a global summary.
      const labels = source.tags?.length ? '分类：' + source.tags.join('、') + '\n' : ''
      const heading = '[' + number + '] ' + title + ' (slug=' + slug + ')\n' + labels
      if (heading.length > this.remaining) continue
      const body = article?.slug === slug ? article.content : source.passages?.map(p => p.snippet).join('\n')
      const block = (heading + (body || source.excerpt || '') + '\n').slice(0, this.remaining)
      this.remaining -= block.length
      text += block
      if (number > this.slugs.length) this.slugs.push(slug)
    }
    return text
  }

  tools(initialQueries: string[]): AgentTool<any>[] {
    const normalize = (query: string) => query.trim().replace(/\s+/g, ' ')
    const seen = new Set(initialQueries.map(normalize))
    return definitions.map(([name, description, parameters]) => ({
      name, label: name, description, parameters,
      execute: async (_id, args, signal) => {
        if (++this.calls > 5 || !this.remaining) throw new Error('Tool budget exhausted')
        if (name === 'get_article' && this.scope && args.slug !== this.scope) throw new Error('Outside scope')
        if (name === 'search_knowledge') {
          const query = normalize(args.query)
          if (seen.has(query)) {
            return { content: [{ type: 'text', text: '已检索过此问题，请使用现有资料或改用更具体的关键词。' }], details: undefined }
          }
          seen.add(query)
        }
        try {
          const response = await fetch(this.cfg.go + '/internal/tools', {
            method: 'POST', signal, redirect: 'error',
            headers: { authorization: 'Bearer ' + this.cfg.token, 'content-type': 'application/json' },
            body: JSON.stringify({ name, slug: this.scope, arguments: args }),
          })
          if (!response.ok) throw new Error()
          const text = this.collect(await response.json() as EvidenceResult)
          return { content: [{ type: 'text', text: text || '没有符合条件的公开内容。' }], details: undefined }
        } catch {
          // Pi may forward a thrown error's message to the model. Do not include HTTP details.
          throw new Error('Knowledge service unavailable')
        }
      },
    }))
  }

  finish(raw: string) {
    const sources: { slug: string }[] = []
    const answer = raw.trim().replace(/\[(\d+)\]/g, (_match, value) => {
      const slug = this.slugs[Number(value) - 1]
      if (!slug) throw new Error('Unknown citation')
      const index = sources.findIndex(source => source.slug === slug)
      return '[' + (index < 0 ? sources.push({ slug }) : index + 1) + ']'
    })
    if (!sources.length || /https?:\/\/|\/post\/|\]\s*\(/i.test(answer) ||
        [this.cfg.key, this.cfg.token].some(key => answer.includes(key) || this.cfg.model.includes(key))) {
      throw new Error('Invalid answer')
    }
    return { answer, model: this.cfg.model, sources }
  }
}
