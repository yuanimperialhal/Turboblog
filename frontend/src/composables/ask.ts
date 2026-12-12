import { computed, onBeforeUnmount, ref } from 'vue'
import { ApiError, request } from '../api'

type Source = { slug: string; title: string }
type Answer = { answer: string; sources: Source[]; mode: 'local-search' | 'rag-model' | 'pi-agent'; model?: string }
export type Turn = Answer & { question: string; slug: string; feedback?: 'up' | 'down' }
export type Conversation = { title: string; updated: number; turns: Turn[] }
const storageKey = 'turbo.ask.v1'

function isAnswer(value: Answer): boolean {
  return !!value && typeof value.answer === 'string' && !!value.answer.trim() &&
    Array.isArray(value.sources) && value.sources.every(source =>
      source && typeof source.slug === 'string' && typeof source.title === 'string')
}

function readConversations(): Conversation[] {
  try {
    const saved = JSON.parse(localStorage.getItem(storageKey) || '[]')
    if (!Array.isArray(saved)) return []
    return saved.filter(chat => chat && typeof chat.title === 'string' && Number.isFinite(chat.updated) &&
      Array.isArray(chat.turns) && chat.turns.length && chat.turns.every((turn: Turn) =>
        isAnswer(turn) && typeof turn.question === 'string' && typeof turn.slug === 'string'))
  } catch {
    return []
  }
}

function emptyChat(): Conversation {
  return { title: '', updated: Date.now(), turns: [] }
}

export function useAsk(initialSlug: string) {
  const chats = ref(readConversations())
  const chat = ref(chats.value.find(item => item.turns.at(-1)?.slug === initialSlug) || emptyChat())
  const slug = ref(initialSlug)
  const question = ref('')
  const pending = ref('')
  const error = ref('')
  const storageWarning = ref('')
  let controller: AbortController | undefined

  const groups = computed(() => {
    const today = new Date()
    today.setHours(0, 0, 0, 0)
    const start = today.getTime()
    const week = today.setDate(today.getDate() - 7)
    return [
      { title: '今天', items: chats.value.filter(c => c.updated >= start) },
      { title: '过去 7 天', items: chats.value.filter(c => c.updated < start && c.updated >= week) },
      { title: '更早', items: chats.value.filter(c => c.updated < week) },
    ].filter(group => group.items.length)
  })

  function save() {
    try {
      localStorage.setItem(storageKey, JSON.stringify(chats.value))
      storageWarning.value = ''
    } catch {
      storageWarning.value = '浏览器未能保存更改，刷新后可能丢失。'
    }
  }

  function stop() {
    controller?.abort()
    controller = undefined
    pending.value = ''
  }

  function open(next = emptyChat(), scope = next.turns.at(-1)?.slug || '') {
    stop()
    chat.value = next
    slug.value = scope
    question.value = error.value = ''
  }

  function remove() {
    chats.value = chats.value.filter(item => item !== chat.value)
    open(chats.value[0])
    save()
  }

  function rate(turn: Turn, value: 'up' | 'down') {
    turn.feedback = turn.feedback === value ? undefined : value
    save()
  }

  async function submit(retry = false) {
    if (pending.value) return
    const turns = chat.value.turns
    const last = retry ? turns.at(-1) : undefined
    const input = last?.question ?? question.value.trim()
    const scope = last?.slug ?? slug.value
    if ([...input].length < 2) {
      error.value = '请至少输入两个字。'
      return
    }
    const history = turns.slice(0, last ? -1 : turns.length)
      .filter(turn => turn.slug === scope).slice(-3)
      .flatMap(turn => [
        { role: 'user', content: turn.question },
        { role: 'assistant', content: turn.answer },
      ])
    error.value = ''
    pending.value = input
    controller = new AbortController()
    const { signal } = controller
    try {
      const result = await request<Answer>('/api/ai/ask', {
        method: 'POST', signal,
        body: JSON.stringify({ question: input, slug: scope || undefined, history: history.length ? history : undefined }),
      })
      if (signal.aborted) return
      if (!isAnswer(result)) throw new Error('回答格式有误，请重试。')
      const turn = {
        ...result, question: input, slug: scope,
        sources: result.sources.map(({ title, slug }) => ({ title, slug })),
      }
      if (last) turns.pop()
      turns.push(turn)
      if (!last) question.value = ''
      chat.value.title ||= input.slice(0, 50)
      chat.value.updated = Date.now()
      chats.value = [chat.value, ...chats.value.filter(item => item !== chat.value)]
      save()
    } catch (cause) {
      if (signal.aborted) return
      if (cause instanceof ApiError && cause.status === 429) {
        error.value = '问答服务繁忙，请稍后重试。'
        return
      }
      error.value = cause instanceof Error ? cause.message : '提问失败，请重试。'
      if (error.value === 'Question is too short') error.value = '请至少输入两个字。'
    } finally {
      if (!signal.aborted) {
        controller = undefined
        pending.value = ''
      }
    }
  }

  onBeforeUnmount(stop)
  return { groups, chat, slug, question, pending, error, storageWarning, open, remove, save, rate, submit, stop }
}
