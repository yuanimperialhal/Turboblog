import assert from 'node:assert/strict'
import { copyFileSync, existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { dirname, isAbsolute, join } from 'node:path'
import { DatabaseSync } from 'node:sqlite'
import { PassThrough, Writable } from 'node:stream'
import test from 'node:test'
import { pathToFileURL } from 'node:url'

// Import a fresh copy in a path containing spaces. No test reads the checkout's
// .env, SQLite database, dependency directories or build products.
async function fixture(t) {
  const root = mkdtempSync(join(tmpdir(), '博客 setup '))
  t.after(() => rmSync(root, { recursive: true, force: true, maxRetries: 3 }))
  const put = (path, data = 'test') => {
    mkdirSync(dirname(join(root, path)), { recursive: true })
    writeFileSync(join(root, path), data)
  }
  put('backend/.env.example', 'PORT=8080\nADMIN_PASSWORD=\n')
  mkdirSync(join(root, 'scripts'))
  const file = join(root, 'scripts/prepare.mjs')
  copyFileSync(join(import.meta.dirname, 'prepare.mjs'), file)
  return { root, put, ...await import(pathToFileURL(file).href) }
}

test('creates only a missing default .env, respects explicit paths, empty overrides and literal values', async t => {
  const { root, put, loadSettings, settingsKeys } = await fixture(t)
  const file = join(root, 'backend/.env')
  assert.equal(loadSettings({ ENV_FILE: '' }).PORT, undefined)
  assert.equal(existsSync(file), false)
  put('backend/my settings.env', '\ufeffADMIN_PASSWORD="a\'b# $VALUE"\r\nADMIN_TOKEN=test\r\nPORT=8091\r\nAGENT_PORT=8100\r\n')
  const settings = loadSettings({ ENV_FILE: 'my settings.env', ADMIN_TOKEN: '', PORT: '9000' })
  assert.equal(settings.ADMIN_PASSWORD, "a'b# $VALUE")
  assert.equal(settings.PORT, '9000')
  assert.equal(settings.AGENT_PORT, '8100')
  assert.equal(settings.ADMIN_TOKEN, '')
  assert.equal(existsSync(file), false)
  assert.equal(loadSettings({}).PORT, '8080')
  put('backend/.env', 'PORT=9901\n')
  assert.equal(loadSettings({}).PORT, '9901')
  assert.equal(readFileSync(file, 'utf8'), 'PORT=9901\n')
  const example = readFileSync(join(import.meta.dirname, '../backend/.env.example'), 'utf8')
  const keys = [...example.matchAll(/^([A-Z_]+)=/gm)].map(m => m[1])
    .filter(key => !['POSTGRES_PASSWORD', 'AGENT_HOST', 'AGENT_PORT', 'GO_API_URL'].includes(key))
  assert.deepEqual([...settingsKeys].sort(), keys.sort())
})

test('does not execute configuration, quietly ignore malformed assignments or print secrets', async t => {
  const { root, put, loadSettings } = await fixture(t)
  put('backend/injected.env', "AI_API_KEY='$(touch do-not-run) ; $PATH'\n")
  assert.equal(loadSettings({ ENV_FILE: 'injected.env' }).AI_API_KEY, '$(touch do-not-run) ; $PATH')
  assert.equal(existsSync(join(root, 'backend/do-not-run')), false)
  assert.throws(() => loadSettings({ ENV_FILE: 'not-here' }), /ENV_FILE/)
  for (const data of ['bad secret', "DATABASE_URL='secret\n", 'ADMIN_TOKEN=x\0secret', 'PORT=1\nPORT=secret']) {
    put('backend/bad.env', data)
    assert.throws(() => loadSettings({ ENV_FILE: 'bad.env' }), e => !e.message.includes('secret'))
  }
})

function terminal(answers = []) {
  const input = new PassThrough()
  input.isTTY = true
  input.setRawMode = on => { input.isRaw = on }
  let log = ''
  const output = new Writable({ write(chunk, _, done) {
    log += chunk
    if (answers.length && chunk.toString().includes('密码')) {
      const next = answers.shift()
      setImmediate(() => input.write(next))
    }
    done()
  } })
  return { input, output, log: () => log }
}

test('fresh local admin password is confirmed without echoing or persisting it', { timeout: 5000 }, async t => {
  const { root, ensureLocalAdmin } = await fixture(t)
  const pw = '安全 Password$42'
  const io = terminal([pw + '\r', pw + '\r'])
  const settings = { SQLITE_FILE: 'tmp/one.sqlite' }
  assert.deepEqual(await ensureLocalAdmin(settings, io), { ADMIN_PASSWORD: pw })
  assert.equal(settings.ADMIN_PASSWORD, undefined)
  assert.equal(io.input.isRaw, false)
  assert.ok(!io.log().includes(pw) && !io.log().includes('Password'))
  assert.equal(existsSync(join(root, 'backend/tmp')), false)
  assert.equal(existsSync(join(root, 'backend/.env')), false)
})

test('fresh admin setup fails safely without TTY or matching passwords', { timeout: 5000 }, async t => {
  const { ensureLocalAdmin } = await fixture(t)
  await assert.rejects(ensureLocalAdmin({}, { input: new PassThrough() }), /ADMIN_PASSWORD/)
  for (const answers of [['a\r', 'a\r'], ['long-enough\r', 'different\r'], ['\x03']]) {
    const io = terminal(answers)
    await assert.rejects(ensureLocalAdmin({}, io), e => !e.message.includes('long-enough'))
    assert.equal(io.input.isRaw, false)
  }
})

function makeDatabase(file, sql) {
  mkdirSync(dirname(file), { recursive: true })
  const db = new DatabaseSync(file)
  try { db.exec(sql) } finally { db.close() }
  return readFileSync(file)
}

test('a nonempty SQLite file without blog tables still needs credentials', { timeout: 5000 }, async t => {
  const { root, ensureLocalAdmin } = await fixture(t)
  for (const [name, sql] of [['empty', 'VACUUM'], ['other', 'CREATE TABLE notes(id INTEGER)']]) {
    const file = join(root, 'backend', name + '.sqlite')
    const before = makeDatabase(file, sql)
    assert.ok(before.length > 0)
    const settings = { SQLITE_FILE: file }
    await assert.rejects(ensureLocalAdmin(settings, { input: new PassThrough() }), /ADMIN_PASSWORD/)
    const io = terminal(['first-password\r', 'first-password\r'])
    assert.deepEqual(await ensureLocalAdmin(settings, io), { ADMIN_PASSWORD: 'first-password' })
    assert.deepEqual(readFileSync(file), before)
  }
})

test('invalid SQLite files are rejected without exposing paths or contents', async t => {
  const { root, put, ensureLocalAdmin } = await fixture(t)
  put('backend/private-secret.sqlite', 'sensitive text')
  await assert.rejects(ensureLocalAdmin({ SQLITE_FILE: 'private-secret.sqlite' }, terminal()),
    error => /SQLite.*格式/.test(error.message) && !/private-secret|sensitive/.test(error.message))
  assert.equal(readFileSync(join(root, 'backend/private-secret.sqlite'), 'utf8'), 'sensitive text')
})

test('existing databases and configured credentials are never replaced', async t => {
  const { root, ensureLocalAdmin } = await fixture(t)
  const file = join(root, 'backend/data/old.sqlite')
  const before = makeDatabase(file, "CREATE TABLE blog_bloguser(username TEXT); INSERT INTO blog_bloguser VALUES('admin')")
  for (const settings of [{ SQLITE_FILE: 'data/old.sqlite' }, { DATABASE_URL: 'postgres://secret' },
    { ADMIN_TOKEN: 'secret' }, { ADMIN_PASSWORD: 'secret' }]) {
    const io = terminal()
    io.input.isTTY = false
    assert.deepEqual(await ensureLocalAdmin(settings, io), {})
    assert.ok(!io.log().includes('secret'))
  }
  assert.deepEqual(readFileSync(file), before)
})

test('abort cancels hidden prompts and avoids starting any more build commands', { timeout: 5000 }, async t => {
  const { ensureLocalAdmin, prepare } = await fixture(t)
  const io = terminal()
  const controller = new AbortController()
  const pending = ensureLocalAdmin({}, { ...io, signal: controller.signal })
  controller.abort()
  const cancelled = await Promise.race([
    pending.then(() => false, () => true),
    new Promise(resolve => setTimeout(() => resolve(false), 100)),
  ])
  if (!cancelled) io.input.write('\x03')
  assert.equal(cancelled, true)
  assert.equal(io.input.isRaw, false)
  let calls = 0
  await assert.rejects(prepare({ signal: controller.signal }, async () => { calls++ }))
  assert.equal(calls, 0)
})

test('an intact locked install works offline, missing modules trigger a repair', async t => {
  const { root, put, prepare } = await fixture(t)
  const manifest = { devDependencies: { typescript: '1' } }
  const pkg = { version: '1', integrity: 'test' }
  put('frontend/package.json', JSON.stringify(manifest))
  put('frontend/package-lock.json', JSON.stringify({ packages: { '': manifest, 'node_modules/typescript': pkg } }))
  put('frontend/node_modules/.package-lock.json', JSON.stringify({ packages: { 'node_modules/typescript': pkg } }))
  put('frontend/node_modules/typescript/package.json', JSON.stringify(pkg))
  const calls = []
  const run = async (name, args) => {
    calls.push(args[0])
    if (name === 'go') writeFileSync(args[args.indexOf('-o') + 1], 'executable')
    else if (args[0] === 'ci') put('frontend/node_modules/typescript/package.json', JSON.stringify(pkg))
    else put('frontend/dist/index.html')
  }
  await prepare({}, run)
  assert.deepEqual(calls.splice(0), ['run', 'build'])
  rmSync(join(root, 'frontend/node_modules/typescript/package.json'))
  await prepare({}, run)
  assert.deepEqual(calls.splice(0), ['ci', 'run'])
})

test('builds locked dependencies, caches intact outputs, and invalidates individual targets', async t => {
  const { root, put, prepare } = await fixture(t)
  const manifest = { devDependencies: { typescript: '1' } }
  const modules = { 'node_modules/typescript': { version: '1' } }
  const packages = { '': manifest, ...modules }
  for (const name of ['agent', 'frontend']) {
    put(name + '/package.json', JSON.stringify(manifest))
    put(name + '/package-lock.json', JSON.stringify({ packages }))
    put(name + '/src/index.ts')
    put(name + '/tsconfig.json')
  }
  put('frontend/vite.config.ts')
  put('frontend/index.html')
  put('frontend/public/art/pic.png')
  put('backend/cmd/server/main.go')
  put('backend/internal/blog/schema.sql')
  put('backend/go.mod')
  put('backend/go.sum')
  const calls = []
  const run = async (name, args, { cwd, env }) => {
    const component = cwd.split(/[\\/]/).at(-1)
    calls.push(component + ' ' + name + ' ' + args[0])
    assert.equal(env.ADMIN_TOKEN, undefined)
    assert.equal(env.DATABASE_URL, undefined)
    assert.equal(env.NODE_OPTIONS, undefined)
    assert.equal(env.NPM_CONFIG_CACHE, 'local-cache')
    if (name === 'go') {
      assert.ok(args.includes('./cmd/server') && args.includes('-mod=readonly'))
      assert.equal(env.CGO_ENABLED, '0')
      writeFileSync(args[args.indexOf('-o') + 1], 'executable')
    } else if (args[0] === 'ci') {
      assert.ok(args.includes('--prefer-offline'))
      put(component + '/node_modules/.package-lock.json', JSON.stringify({ packages: modules }))
      put(component + '/node_modules/typescript/package.json', '{"version":"1"}')
    } else {
      assert.deepEqual(args, ['run', 'build'])
      put(component === 'frontend' ? 'frontend/dist/index.html' : 'agent/dist/index.js')
      if (component === 'frontend') put('frontend/dist/assets/app.js')
    }
  }
  const opts = { pi: false, env: { ADMIN_TOKEN: 'hidden', DATABASE_URL: 'hidden', NODE_OPTIONS: 'hidden', NPM_CONFIG_CACHE: 'local-cache' } }
  const executable = await prepare(opts, run)
  assert.ok(isAbsolute(executable) && existsSync(executable))
  assert.deepEqual(calls.splice(0), ['frontend npm ci', 'frontend npm run', 'backend go build'])
  await prepare(opts, run)
  assert.deepEqual(calls.splice(0), [])
  await prepare({ ...opts, pi: true }, run)
  assert.deepEqual(calls.splice(0), ['agent npm ci', 'agent npm run'])
  put('frontend/src/index.ts', 'edit')
  put('backend/internal/blog/schema.sql', 'changed')
  writeFileSync(executable, 'running server')
  await prepare({ ...opts, server: false }, run)
  assert.deepEqual(calls.splice(0), ['frontend npm run'])
  assert.equal(readFileSync(executable, 'utf8'), 'running server')
  await prepare(opts, run)
  assert.deepEqual(calls.splice(0), ['backend go build'])
  put('frontend/package-lock.json', JSON.stringify({ packages, version: 2 }))
  await prepare(opts, run)
  assert.deepEqual(calls.splice(0), ['frontend npm ci', 'frontend npm run'])
  rmSync(join(root, 'frontend/dist/assets/app.js'))
  await prepare(opts, run)
  assert.deepEqual(calls.splice(0), ['frontend npm run'])
  put('frontend/src/index.ts', 'fail once')
  await assert.rejects(prepare(opts, async () => { throw Error('secret') }), e => !e.message.includes('secret'))
  await prepare(opts, run)
  assert.deepEqual(calls.splice(0), ['frontend npm run'])
})
