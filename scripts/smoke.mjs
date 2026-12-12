// Run from a checkout with frontend/dist already built. Requires Node 22.12+ and Go.
import assert from 'node:assert/strict'
import { randomUUID } from 'node:crypto'
import { cp, mkdtemp, readFile, rm } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import { join, resolve } from 'node:path'
import { backend, buildServer, freePort, host, runtimeEnv, withService } from './smoke-services.mjs'

const root = await mkdtemp(join(tmpdir(), 'turbo-blog-'))
const dist = join(root, 'dist')
const password = randomUUID()

async function runServer(executable, check) {
  const port = await freePort()
  const env = {
    ...runtimeEnv(root), ENV_FILE: '', DATABASE_URL: '', HOST: host, PORT: port, DIST_DIR: dist,
    SQLITE_FILE: join(root, 'test.sqlite'), UPLOAD_DIR: join(root, 'uploads'),
    SEED_DATA_FILE: join(backend, 'data/example.json'),
    ADMIN_PASSWORD: password, AI_PROVIDER: 'local',
  }
  const request = (path, options = {}) => fetch('http://' + host + ':' + port + path, {
    signal: AbortSignal.timeout(10000), redirect: 'error', ...options,
  })
  async function api(path, body, expected = 200, token) {
    const headers = { 'Content-Type': 'application/json' }
    if (token) headers.Authorization = 'Bearer ' + token
    const response = await request('/api/' + path, {
      method: body ? 'POST' : 'GET', headers, body: JSON.stringify(body),
    })
    assert.equal(response.status, expected, path + ' returned ' + response.status)
    return response.json()
  }
  const health = 'http://' + host + ':' + port + '/api/health'
  return withService({ executable, cwd: backend, env, health }, async () => {
    assert.equal((await api('health')).ok, true)
    return check(api, request)
  })
}

try {
  // Freeze the build while Go compiles, even if Vite rebuilds in parallel.
  await cp(resolve(backend, '../frontend/dist'), dist, { recursive: true })
  const index = await readFile(join(dist, 'index.html'), 'utf8')
  const executable = buildServer(root)
  const slug = encodeURIComponent('重启测试')
  const png = 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII='
  const imageUrl = await runServer(executable, async (api, request) => {
    for (const path of ['/', '/post/slow-weekend', '/ask', '/editor/light-personal-blog']) {
      assert.equal(await (await request(path)).text(), index, path)
    }
    const entry = index.match(/src="(\/assets\/[^"]+\.js)"/)?.[1]
    assert.ok(entry, 'Vite entry module missing')
    assert.match((await request(entry)).headers.get('content-type'), /javascript/)
    assert.match((await request('/art/train.webp')).headers.get('content-type'), /image\/webp/)
    assert.ok((await api('missing', undefined, 404)).error)
    assert.equal((await api('posts')).posts.length, 3)
    await api('posts', { title: 'unauthorized' }, 401)
    const { token } = await api('auth/login', { username: 'admin', password })
    assert.ok(token)
    await api('posts', { title: '重启测试', slug: '重启测试', content: '持久化验证', status: 'published' }, 201, token)
    const { image } = await api('uploads', { type: 'image/png', name: 'pixel.png', data: png }, 201, token)
    assert.ok(image.url.startsWith('/assets/uploads/'))
    const answer = await api('ai/ask', { question: '把个人博客做轻一点' })
    assert.equal(answer.mode, 'local-search')
    assert.ok(answer.sources.length && answer.answer)
    return image.url
  })
  await runServer(executable, async (api, request) => {
    assert.equal((await api('posts')).posts.length, 4)
    assert.equal((await api('posts/' + slug)).post.content, '持久化验证')
    assert.deepEqual(Buffer.from(await (await request(imageUrl)).arrayBuffer()), Buffer.from(png, 'base64'))
  })
  console.log('PASS: SPA, assets, API, auth, local search, SQLite and upload persistence')
} finally {
  await rm(root, { recursive: true, force: true, maxRetries: 3 })
}
