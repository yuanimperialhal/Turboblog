import assert from 'node:assert/strict'
import { mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { createServer } from 'node:http'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { test } from 'node:test'
import { loadConfig } from '../dist/config.js'
import { Evidence } from '../dist/evidence.js'
import { createAgentServer } from '../dist/server.js'

const token = 'internal-test-token'
const source = { slug: 'plan', title: '复习计划', passages: [{ label: '正文', snippet: '每周复习一次' }] }
const input = { question: '如何复习？', slug: 'plan', sources: [source] }

test('reads a chosen .env with explicit empty overrides and provider defaults', t => {
  const dir = mkdtempSync(join(tmpdir(), 'turbo-agent-test-'))
  const path = join(dir, 'agent.env')
  t.after(() => rmSync(dir, { recursive: true, force: true }))
  writeFileSync(path, 'AI_MODEL=from-file\nAI_PROVIDER=deepseek\nAGENT_TOKEN="test-token"\n')
  const cfg = loadConfig({ ENV_FILE: path, AGENT_TOKEN: '', AI_TIMEOUT_SECONDS: '1.2' })
  assert.equal(cfg.token, '')
  assert.equal(cfg.model, 'from-file')
  assert.equal(cfg.timeoutMs, 1200)
  assert.equal(cfg.url, 'https://api.deepseek.com/chat/completions')
  assert.equal(loadConfig({ ENV_FILE: '', AI_PROVIDER: 'openai' }).model, 'gpt-4o-mini')
  assert.equal(loadConfig({ ENV_FILE: '', AI_API_BASE: 'https://example.test/v1/' }).url,
    'https://example.test/v1/chat/completions')
  assert.equal(loadConfig({ ENV_FILE: '', AI_API_BASE: 'ignored', AI_API_URL: 'https://example.test/exact' }).url,
    'https://example.test/exact')
  writeFileSync(path, "\ufeffAGENT_TOKEN='test #1 $token'\nAI_API_KEY=\"test'$KEY\"\n")
  const literal = loadConfig({ ENV_FILE: path })
  assert.equal(literal.token, 'test #1 $token')
  assert.equal(literal.key, "test'$KEY")
})

async function listen(t, server) {
  await new Promise(resolve => server.listen(0, '127.0.0.1', resolve))
  t.after(() => { server.closeAllConnections(); server.close() })
  return 'http://127.0.0.1:' + server.address().port
}

function stream(res, step) {
  const tools = typeof step !== 'string'
  const delta = tools ? {
    tool_calls: step.map(([name, args], index) => ({
      index, id: 'call_' + index, type: 'function',
      function: { name, arguments: JSON.stringify(args) },
    })),
  } : { content: step }
  res.writeHead(200, { 'content-type': 'text/event-stream' })
  for (const choice of [
    { index: 0, delta: { role: 'assistant', ...delta }, finish_reason: null },
    { index: 0, delta: {}, finish_reason: tools ? 'tool_calls' : 'stop' },
  ]) {
    res.write('data: ' + JSON.stringify({ id: 'm', model: 'test-model', choices: [choice] }) + '\n\n')
  }
  res.end('data: [DONE]\n\n')
}

async function fixture(t, steps, env = {}, result = { sources: [source] }) {
  const models = [], tools = []
  const upstream = await listen(t, createServer(async (req, res) => {
    let body = ''
    for await (const chunk of req) body += chunk
    const call = { url: req.url, auth: req.headers.authorization, payload: JSON.parse(body) }
    if (req.url === '/internal/tools') {
      tools.push(call)
      return res.end(JSON.stringify(result))
    }
    models.push(call)
    const step = steps[Math.min(models.length - 1, steps.length - 1)]
    if (step === null) return
    if (step === false) {
      res.writeHead(400)
      return res.end('provider-secret')
    }
    stream(res, step)
  }))
  const config = loadConfig({
    ENV_FILE: '', AI_API_URL: upstream + '/custom/chat/completions', AI_MODEL: 'test-model',
    AI_API_KEY: 'model-test-key', AGENT_TOKEN: token, GO_API_URL: upstream, AI_TIMEOUT_SECONDS: '5',
    ...env,
  })
  const base = await listen(t, createAgentServer(config))
  const ask = (body = input, key = token) => fetch(base + '/ask', {
    method: 'POST', headers: { authorization: 'Bearer ' + key, 'content-type': 'application/json' },
    body: JSON.stringify(body),
  })
  return { base, ask, models, tools }
}

test('authenticates requests, validates scope and refuses missing configuration before upstream access', async t => {
  const f = await fixture(t, ['ignored'])
  assert.equal((await fetch(f.base + '/health')).status, 200)
  assert.equal((await f.ask(input, 'wrong')).status, 401)
  assert.equal((await f.ask({ ...input, slug: 1 })).status, 400)
  assert.equal((await f.ask({ ...input, slug: '../other' })).status, 400)
  assert.equal((await f.ask({ ...input, question: '?' })).status, 400)
  assert.equal(f.models.length, 0)
  const disabled = await fixture(t, ['ignored'], { AGENT_TOKEN: '' })
  assert.notEqual((await disabled.ask(input, '')).status, 200)
  const noKey = await fixture(t, ['ignored'], { AI_API_KEY: '' })
  assert.equal((await noKey.ask()).status, 503)
  assert.equal(noKey.models.length, 0)
})

test('real Pi SDK streams a tool call, relays only scoped arguments and returns numbered trusted sources', async t => {
  const f = await fixture(t, [[['search_knowledge', { query: '复习' }]], '每周一次 [1]'])
  const res = await f.ask({ ...input, sources: [], history: [
    { role: 'user', content: '之前问题' }, { role: 'assistant', content: 'untrusted-answer' },
  ] })
  assert.equal(res.status, 200)
  assert.deepEqual(await res.json(), { answer: '每周一次 [1]', model: 'test-model', sources: [{ slug: 'plan' }] })
  assert.equal(f.models.length, 2)
  assert.equal(f.models[0].auth, 'Bearer model-test-key')
  assert.equal(f.models[0].url, '/custom/chat/completions')
  assert.equal(f.models[0].payload.stream, true)
  assert.deepEqual(f.models[0].payload.tools.map(tool => tool.function.name).sort(),
    ['get_article', 'get_article_categories', 'get_latest_posts', 'search_articles', 'search_knowledge'])
  assert.match(JSON.stringify(f.models[0].payload.messages), /之前问题/)
  assert.doesNotMatch(JSON.stringify(f.models), /internal-test-token|untrusted-answer/)
  assert.match(JSON.stringify(f.models[1].payload.messages), /每周复习一次/)
  assert.equal(f.tools.length, 1)
  assert.equal(f.tools[0].auth, 'Bearer ' + token)
  assert.deepEqual(f.tools[0].payload, { name: 'search_knowledge', slug: 'plan', arguments: { query: '复习' } })
})

test('filters tool and initial evidence by scope and rejects invented sources', async t => {
  const other = { slug: 'other', title: 'cross-scope-secret' }
  const f = await fixture(t, [[['get_article', { slug: 'other' }]], '猜测 [2]'])
  assert.equal((await f.ask({ ...input, sources: [source, other] })).status, 502)
  assert.equal(f.tools.length, 0)
  assert.doesNotMatch(JSON.stringify(f.models), /cross-scope-secret/)
  const bad = await fixture(t, [[['search_articles', { query: '复习' }]], '猜测 [1]'], {}, { sources: [other] })
  assert.equal((await bad.ask({ ...input, sources: [] })).status, 502)
  assert.doesNotMatch(JSON.stringify(bad.models), /cross-scope-secret/)
  const unsupported = await fixture(t, ['没有引用'])
  assert.equal((await unsupported.ask()).status, 502)
})

test('keeps only cited sources, remaps their numbers and caps context sent to the model', async t => {
  const f = await fixture(t, ['另见 [2]。'], { AI_MAX_CONTEXT_CHARS: '500' })
  const res = await f.ask({ ...input, slug: '', sources: [source, {
    slug: 'second', title: '第二篇', excerpt: '长'.repeat(2000) + 'hidden-tail',
  }] })
  assert.equal(res.status, 200)
  assert.deepEqual(await res.json(), { answer: '另见 [1]。', model: 'test-model', sources: [{ slug: 'second' }] })
  assert.doesNotMatch(JSON.stringify(f.models), /hidden-tail/)
})

test('limits repeating tool calls, redacts provider errors and aborts slow streams', async t => {
  const loop = await fixture(t, [[['get_latest_posts', { limit: 1 }]]])
  assert.equal((await loop.ask()).status, 502)
  assert.ok(loop.tools.length > 0 && loop.tools.length <= 5)
  assert.ok(loop.models.length <= 6)
  const failure = await fixture(t, [false])
  const failed = await failure.ask()
  assert.equal(failed.status, 502)
  assert.doesNotMatch(await failed.text(), /provider-secret|model-test-key|复习/)
  const slow = await fixture(t, [null], { AI_TIMEOUT_SECONDS: '0.1' })
  assert.equal((await slow.ask()).status, 504)
})

test('reuses Go knowledge results including no hits, without repeating the same embedding request', async t => {
  const f = await fixture(t, [
    [['search_knowledge', { query: input.question }]],
    [['search_knowledge', { query: '上轮问题\n' + input.question }]],
    '每周一次 [1]',
  ])
  const response = await f.ask({ ...input, history: [{ role: 'user', content: '上轮问题' }] })
  assert.equal(response.status, 200)
  assert.equal(f.tools.length, 0)
  const none = await fixture(t, [[['search_knowledge', { query: input.question }]], '猜测 [1]'])
  assert.equal((await none.ask({ ...input, sources: [] })).status, 502)
  assert.equal(none.tools.length, 0)
})

test('reads article text and categories through the same fixed scope and rejects unapproved tools', async t => {
  const f = await fixture(t, [
    [['write_article', { slug: 'plan' }]],
    [['get_article', { slug: 'plan' }]],
    [['get_article_categories', {}]],
    '记录学习 [1]',
  ], {}, { sources: [{ ...source, tags: ['学习'] }], article: { slug: 'plan', content: '正文详细内容' }, categories: ['汇总不可用'] })
  const response = await f.ask()
  assert.equal(response.status, 200)
  assert.deepEqual(f.tools.map(call => call.payload.name), ['get_article', 'get_article_categories'])
  assert.ok(f.tools.every(call => call.payload.slug === input.slug && call.auth === 'Bearer ' + token))
  assert.match(JSON.stringify(f.models.at(-1).payload.messages), /正文详细内容/)
  assert.match(JSON.stringify(f.models.at(-1).payload.messages), /分类：学习/)
  assert.doesNotMatch(JSON.stringify(f.models.at(-1).payload.messages), /汇总不可用/)
})

test('category labels stay with their cited article even when scope, budget or eight slots exclude other articles', () => {
  const plan = { slug: 'plan', title: '复习计划', tags: ['学习', '复习'] }
  const other = { slug: 'other', title: '另一篇文章', tags: ['无出处'] }
  const batch = { sources: [plan, other], categories: ['无出处', '学习'] }
  const config = loadConfig({ ENV_FILE: '', AI_MODEL: 'test', AI_API_KEY: 'model-key', AGENT_TOKEN: 'agent-token' })
  const full = new Evidence(config, '')
  full.collect({ sources: [plan, ...Array.from({ length: 7 }, (_, i) => ({ slug: 'item-' + i, title: '已引用' }))] })
  for (const evidence of [new Evidence(config, 'plan'), new Evidence({ ...config, maxChars: 38 }, ''), full]) {
    const text = evidence.collect(batch)
    assert.doesNotMatch(text, /无出处|另一篇文章/)
    assert.match(text, /\[1\] 复习计划 \(slug=plan\)\n分类：学习、复习/)
    assert.deepEqual(evidence.finish('学习 [1]').sources, [{ slug: 'plan' }])
  }
  const tiny = new Evidence({ ...config, maxChars: 25 }, '')
  assert.doesNotMatch(tiny.collect(batch), /分类|学习|复习、|无出处/)
})
