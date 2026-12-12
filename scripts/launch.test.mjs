// Node >=22.19, npm, Go and (on Windows) Git Bash are required.
// Run from the repository root: node --test scripts/launch.test.mjs
import assert from 'node:assert/strict'
import { execFileSync, spawn } from 'node:child_process'
import { randomUUID } from 'node:crypto'
import { once } from 'node:events'
import { existsSync, statSync } from 'node:fs'
import { cp, link, mkdtemp, readFile, readdir, readlink, rm, writeFile } from 'node:fs/promises'
import { createServer } from 'node:net'
import { tmpdir } from 'node:os'
import { dirname, join, resolve } from 'node:path'
import test from 'node:test'
import { setTimeout as sleep } from 'node:timers/promises'
import { freePort, host, runtimeEnv } from './smoke-services.mjs'

const scripts = import.meta.dirname
const windows = process.platform === 'win32'
const entries = ['Windows/start.bat', 'Linux/start.sh', 'launch.mjs', 'prepare.mjs', 'bootstrap.sh', 'bootstrap.ps1']

test('both launchers, preparation and supervision are present', () => {
  assert.deepEqual(entries.filter(file => !existsSync(join(scripts, file))), [])
})

// Copy source inputs only. In particular, never read the checkout's .env,
// database, uploads, node_modules, installed tools or previous build outputs.
async function copyProject(root) {
  const files = [
    'scripts/Windows', 'scripts/Linux', 'scripts/launch.mjs', 'scripts/prepare.mjs',
    'scripts/bootstrap.sh', 'scripts/bootstrap.ps1',
    'backend/cmd', 'backend/internal', 'backend/go.mod', 'backend/go.sum',
    'backend/.env.example', 'backend/data/example.json',
    'frontend/public', 'frontend/vite.config.ts', 'frontend/index.html', 'frontend/tests',
    ...['frontend', 'agent'].flatMap(dir =>
      ['package-lock.json', 'package.json', 'src', 'tsconfig.json'].map(file => dir + '/' + file)),
  ]
  for (const file of files) {
    await cp(resolve(scripts, '..', file), join(root, file), { recursive: true })
  }
}

function environment(root) {
  const env = runtimeEnv(root)
  for (const key of ['PATH', 'PATHEXT', 'ComSpec', 'ProgramFiles', 'PROCESSOR_ARCHITECTURE',
    'GOPATH', 'GOCACHE', 'GOMODCACHE', 'NPM_CONFIG_CACHE', 'NPM_CONFIG_OFFLINE']) {
    if (process.env[key]) env[key] = process.env[key]
  }
  if (process.env.GOPROXY === 'off') env.GOPROXY = 'off'
  return env
}

// Windows can report a long path for a temporary directory named with an 8.3 alias.
function executablePids(file, candidates) {
  const target = statSync(file, { bigint: true })
  assert.ok(target.ino, 'temporary executable has no file ID')
  return candidates.filter(({ id, path }) => {
    if (!Number.isSafeInteger(id) || id <= 0 || !path) return false
    const actual = statSync(path, { bigint: true, throwIfNoEntry: false })
    return actual?.dev === target.dev && actual.ino === target.ino
  }).map(({ id }) => id)
}

test('matches an executable alias but ignores another copy and vanished candidates', async t => {
  const root = await mkdtemp(join(tmpdir(), 'Turbo 路径 '))
  t.after(() => rm(root, { recursive: true, force: true }))
  const file = join(root, 'turbo-blog.exe')
  const alias = join(root, 'alias.exe')
  const other = join(root, 'other.exe')
  await writeFile(file, 'demo')
  await link(file, alias)
  await cp(file, other)
  assert.deepEqual(executablePids(file, [
    { id: 11, path: other }, { id: 12, path: alias }, { id: 13, path: join(root, 'missing.exe') },
  ]), [12])
})

// Resolve the unique temporary executable, never a process name or port alone.
async function stopGo(root) {
  const file = join(root, 'backend/bin', windows ? 'turbo-blog.exe' : 'turbo-blog')
  let ids = []
  if (windows) {
    const result = execFileSync('powershell.exe', ['-NoProfile', '-NonInteractive', '-Command', `
      [Console]::OutputEncoding = [Text.UTF8Encoding]::new($false)
      $candidates = @(Get-Process -Name turbo-blog -ErrorAction SilentlyContinue | ForEach-Object {
        [pscustomobject]@{ id = $_.Id; path = $_.MainModule.FileName }
      })
      ConvertTo-Json -InputObject $candidates -Compress
    `], { windowsHide: true, encoding: 'utf8', env: environment(root) })
    const candidates = JSON.parse(result)
    ids = executablePids(file, candidates)
    if (ids.length !== 1) {
      console.error('Go process candidates:', candidates.length, 'with executable paths:', candidates.filter(p => p.path).length)
    }
  } else {
    for (const pid of await readdir('/proc')) {
      if (/^\d+$/.test(pid) && await readlink('/proc/' + pid + '/exe').catch(() => '') === file) ids.push(pid)
    }
  }
  assert.equal(ids.length, 1, 'expected one Go service from the temporary project')
  process.kill(Number(ids[0]))
}

function run(root, entry, overrides, secrets) {
  const env = { ...environment(root), ...overrides }
  const options = { cwd: tmpdir(), env, windowsHide: true }
  const script = join(root, 'scripts', entry)
  let child
  if (entry.endsWith('.bat')) {
    env.TEST_BAT = script
    child = spawn(env.ComSpec, ['/d', '/s', '/c', '""%TEST_BAT%" --no-browser"'],
      { ...options, windowsVerbatimArguments: true })
  } else if (entry.endsWith('.sh')) {
    const bash = windows ? process.env.GIT_BASH || join(env.ProgramFiles, 'Git/bin/bash.exe') : 'bash'
    child = spawn(bash, [script.replaceAll('\\', '/'), '--no-browser'], options)
  } else {
    child = spawn(process.execPath, [script, '--no-browser'], options)
  }
  let output = ''
  for (const stream of [child.stdout, child.stderr]) {
    stream.setEncoding('utf8').on('data', chunk => { output += chunk })
  }
  const closed = once(child, 'close')
  const diagnostics = () => secrets.reduce((log, key) => log.replaceAll(key, '[redacted]'), output).slice(-2000)
  return {
    async ready(url) {
      const deadline = Date.now() + 300_000
      while (!output.includes(url)) {
        if (child.exitCode !== null || Date.now() > deadline) throw Error(entry + ' failed to start: ' + diagnostics())
        await sleep(150)
      }
    },
    async exit(code, pattern) {
      const [actual] = await Promise.race([closed, sleep(30000, [null], { ref: false })])
      assert.equal(actual, code, diagnostics())
      if (pattern) assert.match(diagnostics(), pattern)
      assert.ok(!secrets.some(secret => output.includes(secret)), 'a credential appeared in launcher output')
    },
    stop() {
      if (windows) child.stdin.write('stop\n')
      else child.kill('SIGINT')
    },
    async cleanup() {
      if (child.exitCode !== null || child.signalCode) return
      child.stdin.end('stop\n')
      await Promise.race([closed, sleep(5000, null, { ref: false })])
      if (child.exitCode !== null || child.signalCode) return
      if (windows) execFileSync('taskkill.exe', ['/pid', String(child.pid), '/T', '/F'], { windowsHide: true })
      else child.kill()
      await closed
    },
  }
}

const request = (url, options) => fetch(url, { redirect: 'error', signal: AbortSignal.timeout(4000), ...options })

test('cold start, login, port protection, restart, Pi and database failure', async t => {
  const root = await mkdtemp(join(tmpdir(), 'Turbo 启动 '))
  t.after(() => {
    assert.equal(dirname(resolve(root)), resolve(tmpdir()))
    return rm(root, { recursive: true, force: true, maxRetries: 5 })
  })
  await copyProject(root)
  const port = await freePort()
  let piPort = await freePort()
  while (piPort === port) piPort = await freePort()
  const api = 'http://' + host + ':' + port
  const pi = 'http://' + host + ':' + piPort
  const editor = api + '/editor'
  const config = join(root, 'backend/.env')
  const db = join(root, 'test.sqlite')
  const password = randomUUID()
  const token = randomUUID()
  const nextPassword = randomUUID()
  const settings = [
    'HOST=' + host, 'PORT=' + port, 'ADMIN_PASSWORD=' + password, 'DATABASE_URL=',
    'SQLITE_FILE=../test.sqlite', 'SEED_DATA_FILE=data/example.json',
    'AGENT_HOST=' + host, 'AGENT_PORT=' + piPort, 'AGENT_TOKEN=' + token,
    'GO_API_URL=' + api, 'AI_PROVIDER=local', 'AI_API_KEY=', 'AI_API_URL=', '',
  ].join('\n')
  await writeFile(config, settings)
  const start = (entry, overrides) => run(root, entry, overrides, [password, token, nextPassword])
  const assertClosed = async base => {
    await assert.rejects(request(base + '/health'), error => error.cause?.code === 'ECONNREFUSED')
  }
  async function failure(overrides, pattern) {
    const attempt = start('launch.mjs', overrides)
    try { await attempt.exit(1, pattern) } finally { await attempt.cleanup() }
  }
  async function checkLogin() {
    assert.deepEqual(await (await request(api + '/api/health')).json(), { ok: true, service: 'study-blog-api' })
    const html = await (await request(editor)).text()
    assert.match(html, /id="app"/)
    const module = html.match(/src="(\/assets\/[^"]+\.js)"/)?.[1]
    assert.ok(module)
    assert.match((await request(api + module)).headers.get('content-type'), /javascript/)
    const login = await request(api + '/api/auth/login', {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ username: 'admin', password }),
    })
    assert.equal(login.status, 200)
    assert.ok((await login.json()).token)
  }

  const busy = createServer(socket => socket.destroy()).listen(0, host)
  await once(busy, 'listening')
  try {
    await failure({ PORT: String(busy.address().port) }, /端口/)
    assert.ok(busy.listening && !existsSync(db))
  } finally { busy.close() }

  const first = start(windows ? 'Windows/start.bat' : 'Linux/start.sh')
  try {
    await first.ready(editor)
    await checkLogin()
    assert.ok(existsSync(db))
    await assertClosed(pi)
    await failure({}, /端口/)
    await checkLogin()
    first.stop()
    await first.exit(0)
  } finally { await first.cleanup() }
  await assertClosed(api)

  const agent = { AGENT_URL: pi + '/ask', ADMIN_PASSWORD: nextPassword }
  const second = start('Linux/start.sh', agent)
  try {
    await second.ready(editor)
    await checkLogin()
    assert.equal((await (await request(pi + '/health')).json()).ok, true)
    assert.equal((await request(pi + '/ask', { method: 'POST' })).status, 401)
    await stopGo(root)
    await second.exit(1)
  } finally { await second.cleanup() }
  await assertClosed(api)
  await assertClosed(pi)

  const unused = join(root, 'should-not-exist.sqlite')
  await failure({ ...agent, DATABASE_URL: 'postgres://test:' + token + '@' + host + ':' + port + '/test?sslmode=disable', SQLITE_FILE: unused }, /PostgreSQL/)
  assert.ok(!existsSync(unused), 'PostgreSQL failure silently selected SQLite')
  await assertClosed(api)
  await assertClosed(pi)
  assert.ok(await readFile(config, 'utf8') === settings, 'launcher overwrote existing settings')
})
