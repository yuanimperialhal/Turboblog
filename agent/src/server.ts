import { timingSafeEqual } from 'node:crypto'
import { createServer, type IncomingMessage } from 'node:http'
import type { Config } from './config.js'
import { ask, parseQuestion } from './ask.js'

async function readBody(req: IncomingMessage) {
  const chunks: Buffer[] = []
  let size = 0
  for await (const part of req.iterator({ destroyOnReturn: false })) {
    size += part.length
    if (size > 256 * 1024) throw new RangeError('Body too large')
    chunks.push(part)
  }
  return parseQuestion(JSON.parse(Buffer.concat(chunks).toString('utf8')))
}

export function createAgentServer(cfg: Config) {
  const expected = Buffer.from('Bearer ' + cfg.token)
  return createServer({ requestTimeout: 15_000, headersTimeout: 10_000 }, async (req, res) => {
    const send = (status: number, result: object) => {
      if (!res.destroyed) {
        res.writeHead(status, { 'Content-Type': 'application/json; charset=utf-8', 'Cache-Control': 'no-store' })
        res.end(JSON.stringify(result))
      }
    }
    if (req.method === 'GET' && req.url === '/health') return send(200, { ok: true })
    if (req.method !== 'POST' || req.url !== '/ask') return send(404, { error: 'Not found' })
    const auth = Buffer.from(req.headers.authorization || '')
    if (!cfg.token || auth.length !== expected.length || !timingSafeEqual(auth, expected)) {
      return send(401, { error: 'Unauthorized' })
    }
    if (!cfg.key || !cfg.url || !cfg.model) return send(503, { error: 'Agent unavailable' })
    let input
    try {
      input = await readBody(req)
    } catch (error) {
      req.resume()
      return send(error instanceof RangeError ? 413 : 400, { error: 'Invalid request' })
    }
    const controller = new AbortController()
    const timer = setTimeout(() => controller.abort(), cfg.timeoutMs)
    res.on('close', () => controller.abort())
    try {
      const result = await ask(cfg, input, controller.signal)
      controller.signal.throwIfAborted()
      send(200, result)
    } catch {
      send(controller.signal.aborted ? 504 : 502, { error: 'Agent unavailable' })
    } finally {
      clearTimeout(timer)
    }
  })
}
