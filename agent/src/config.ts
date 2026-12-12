import { existsSync, readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { parseEnv } from 'node:util'

export function loadConfig(env: NodeJS.ProcessEnv = process.env) {
  const path = env.ENV_FILE ?? fileURLToPath(new URL('../../backend/.env', import.meta.url))
  const file = path && (env.ENV_FILE !== undefined || existsSync(path))
    ? parseEnv(readFileSync(path, 'utf8').replace(/^\uFEFF/, '')) : {}
  const value = (key: string) => (env[key] ?? file[key] ?? '').trim()
  const provider = value('AI_PROVIDER').toLowerCase() || 'local'
  const base = value('AI_API_BASE') || (
    provider === 'deepseek' ? 'https://api.deepseek.com' : provider === 'openai' ? 'https://api.openai.com/v1' : ''
  )
  const url = value('AI_API_URL') || (base && base.replace(/\/+$/, '') + '/chat/completions')
  const model = value('AI_MODEL') || (provider === 'deepseek' ? 'deepseek-chat' : provider === 'openai' ? 'gpt-4o-mini' : '')
  const go = (value('GO_API_URL') || 'http://127.0.0.1:8080').replace(/\/+$/, '')
  for (const raw of [go, url]) {
    if (!raw) continue
    const endpoint = new URL(raw)
    if (!['http:', 'https:'].includes(endpoint.protocol) || endpoint.username || endpoint.password || endpoint.hash) {
      throw new Error('Invalid service endpoint')
    }
  }
  const port = Number(value('AGENT_PORT') || '8090')
  const seconds = Number(value('AI_TIMEOUT_SECONDS') || '20')
  const maxChars = Number(value('AI_MAX_CONTEXT_CHARS') || '5000')
  if (!Number.isInteger(port) || port < 1 || port > 65535 || !(seconds > 0 && seconds <= 3600) ||
      !Number.isSafeInteger(maxChars) || maxChars < 1) throw new Error('Invalid agent limits')
  return {
    host: value('AGENT_HOST') || '127.0.0.1', port, go, token: value('AGENT_TOKEN'),
    provider, model, url, key: value('AI_API_KEY'), timeoutMs: Math.ceil(seconds * 1000), maxChars,
  }
}

export type Config = ReturnType<typeof loadConfig>
