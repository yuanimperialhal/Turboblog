// Start real Go + Pi services against local model stubs. Optional PostgreSQL
// mode requires psql and TEST_DATABASE_URL for a disposable loopback database.
import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { randomUUID } from 'node:crypto'
import { once } from 'node:events'
import { access, mkdtemp, rm } from 'node:fs/promises'
import { createServer } from 'node:http'
import { tmpdir } from 'node:os'
import { join, resolve } from 'node:path'
import { setTimeout as sleep } from 'node:timers/promises'
import { backend, buildServer, freePort, host, runtimeEnv, withService } from './smoke-services.mjs'

const agent = resolve(backend, '../agent')
await access(join(agent, 'dist/index.js'))
const root = await mkdtemp(join(tmpdir(), 'turbo-agent-'))
const token = randomUUID()
const slug = 'light-personal-blog'
const question = '把个人博客做轻一点'
const answer = '先从静态页面开始。[1]'
const calls = { chat: [], rerank: 0, embed: 0 }

function testSchema(connection) {
  if (!connection) return { dsn: '', close() {} }
  const db = URL.parse(connection)
  if (!db || !['postgres:', 'postgresql:'].includes(db.protocol) ||
      db.hostname !== host || !db.username || db.pathname.length < 2 ||
      [...db.searchParams.keys()].some(key => key !== 'sslmode')) {
    throw Error('TEST_DATABASE_URL must point to a disposable PostgreSQL database on 127.0.0.1')
  }
  const name = 'blog_smoke_' + randomUUID().replaceAll('-', '')
  function sql(command) {
    return execFileSync('psql', ['-X', '-w', '-qAt', '-v', 'ON_ERROR_STOP=1', '-c', command], {
      encoding: 'utf8', stdio: ['ignore', 'pipe', 'ignore'],
      env: {
        ...runtimeEnv(root), PATH: process.env.PATH, PGCONNECT_TIMEOUT: '5',
        PGHOST: host, PGPORT: db.port || '5432', PGDATABASE: decodeURIComponent(db.pathname.slice(1)),
        PGUSER: decodeURIComponent(db.username), PGPASSWORD: decodeURIComponent(db.password),
        PGSSLMODE: db.searchParams.get('sslmode') || 'prefer',
      },
    }).trim()
  }
  // Leave extensions and any objects in public untouched.
  assert.equal(sql("SELECT to_regtype('public.vector') IS NOT NULL"), 't', 'Install pgvector in public first')
  sql('CREATE SCHEMA ' + name)
  db.searchParams.set('search_path', name + ',public')
  return { dsn: db.href, close: () => sql('DROP SCHEMA ' + name + ' CASCADE') }
}

// Only the OpenAI-compatible stream, embedding and rerank providers are fake.
const models = createServer(async (req, res) => {
  let raw = ''
  for await (const chunk of req) raw += chunk
  const body = JSON.parse(raw)
  if (req.url === '/embeddings') {
    calls.embed++
    return res.end(JSON.stringify({
      data: body.input.map((_, index) => ({ index, embedding: [1, 0, 0] })),
    }))
  }
  if (req.url === '/rerank') {
    if (body.documents?.length) calls.rerank++
    return res.end(JSON.stringify({
      results: body.documents.map((_, index) => ({ index, relevance_score: 1 / (index + 1) })),
    }))
  }
  if (req.url !== '/v1/chat/completions' || req.headers.authorization !== 'Bearer smoke-model-key') {
    return res.writeHead(403).end()
  }
  calls.chat.push(body)
  const first = calls.chat.length === 1
  const delta = first ? {
    tool_calls: [{
      index: 0, id: 'call_one', type: 'function',
      function: { name: 'get_article', arguments: JSON.stringify({ slug }) },
    }],
  } : { content: answer }
  res.writeHead(200, { 'Content-Type': 'text/event-stream' })
  for (const choice of [
    { index: 0, delta: { role: 'assistant', ...delta }, finish_reason: null },
    { index: 0, delta: {}, finish_reason: first ? 'tool_calls' : 'stop' },
  ]) {
    res.write('data: ' + JSON.stringify({ id: 'reply', model: 'smoke-model', choices: [choice] }) + '\n\n')
  }
  res.end('data: [DONE]\n\n')
})

let db
try {
  const executable = buildServer(root)
  db = testSchema(process.env.TEST_DATABASE_URL)
  models.listen(0, host)
  await once(models, 'listening')
  const stub = 'http://' + host + ':' + models.address().port
  const port = await freePort()
  let piPort = await freePort()
  while (piPort === port) piPort = await freePort()
  const api = 'http://' + host + ':' + port
  const pi = 'http://' + host + ':' + piPort
  const common = { ...runtimeEnv(root), ENV_FILE: '', AGENT_TOKEN: token }
  const goEnv = {
    ...common, HOST: host, PORT: port, AGENT_URL: pi + '/ask',
    DATABASE_URL: db.dsn, SQLITE_FILE: join(root, 'test.sqlite'), UPLOAD_DIR: join(root, 'uploads'),
    SEED_DATA_FILE: join(backend, 'data/example.json'), DIST_DIR: join(root, 'dist'),
    ...(db.dsn && {
      EMBEDDING_API_URL: stub + '/embeddings', EMBEDDING_MODEL: 'mock', EMBEDDING_DIMENSIONS: '3',
      RERANK_API_URL: stub + '/rerank', RERANK_MODEL: 'mock',
    }),
  }
  const piEnv = {
    ...common, AGENT_HOST: host, AGENT_PORT: piPort, GO_API_URL: api,
    AI_API_URL: stub + '/v1/chat/completions', AI_MODEL: 'smoke-model', AI_API_KEY: 'smoke-model-key',
  }
  const post = (url, body, auth = '') => fetch(url, {
    method: 'POST', redirect: 'error', signal: AbortSignal.timeout(25000),
    headers: { 'Content-Type': 'application/json', Authorization: 'Bearer ' + auth },
    body: JSON.stringify(body),
  })
  await withService({ executable, cwd: backend, env: goEnv, health: api + '/api/health' }, async () => {
    const tools = api + '/internal/tools'
    assert.equal((await post(tools, {})).status, 401)
    if (db.dsn) {
      for (let i = 0; i < 50 && !calls.rerank; i++) {
        await sleep(300)
        await (await post(tools, { name: 'search_knowledge', slug, arguments: { query: question } }, token)).json()
      }
      assert.ok(calls.embed && calls.rerank, 'No vector retrieval and reranking observed')
    }
    await withService({
      executable: process.execPath, args: ['dist/index.js'], cwd: agent, env: piEnv, health: pi + '/health',
    }, async () => {
      assert.equal((await post(pi + '/ask', { question })).status, 401)
      const response = await post(api + '/api/ai/ask', { slug, question })
      assert.equal(response.status, 200)
      const result = await response.json()
      assert.equal(result.mode, 'pi-agent')
      assert.equal(result.answer, answer)
      assert.deepEqual(result.sources.map(item => item.slug), [slug])
      assert.equal(calls.chat.length, 2)
      const tool = calls.chat[1].messages.find(message => message.role === 'tool')
      assert.ok(tool && JSON.stringify(tool).includes(question), 'Missing published Go article in tool output')
      assert.ok(!JSON.stringify(calls.chat).includes(token))
      console.log('PASS: Go -> Pi SDK -> Go article tool -> cited answer (' +
        (db.dsn ? 'PostgreSQL + pgvector + rerank' : 'SQLite') + ')')
    })
  })
} finally {
  models.closeAllConnections()
  models.close()
  try { db?.close() } finally { await rm(root, { recursive: true, force: true, maxRetries: 3 }) }
}
