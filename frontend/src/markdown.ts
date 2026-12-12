import MarkdownIt from 'markdown-it'

// Keep MarkdownIt's URL validation and escape raw HTML for posts and live previews.
const md = new MarkdownIt({ html: false, breaks: true })

export function renderMarkdown(source: string): string {
  return md.render(source)
}
