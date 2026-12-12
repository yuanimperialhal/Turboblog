// Shared by the Windows and Linux launchers. No third-party module is needed
// until the locked dependencies of the selected apps have been installed.
import { spawn } from 'node:child_process'
import { createHash } from 'node:crypto'
import { existsSync, mkdirSync, readFileSync, readdirSync, statSync, writeFileSync } from 'node:fs'
import { dirname, join, resolve } from 'node:path'
import { createInterface } from 'node:readline/promises'
import { Writable } from 'node:stream'
import { isDeepStrictEqual } from 'node:util'

const root = resolve(import.meta.dirname, '..')
const backend = join(root, 'backend')
const windows = process.platform === 'win32'

// Runtime allowlist for Go only. The supervisor separately selects Pi settings.
export const settingsKeys = Object.freeze(`
  HOST PORT TRUST_PROXY PUBLIC_URL DATABASE_URL SQLITE_FILE SEED_DATA_FILE UPLOAD_DIR DIST_DIR
  ADMIN_PASSWORD ADMIN_TOKEN JSON_BODY_LIMIT IMAGE_UPLOAD_LIMIT COMMENT_RATE_LIMIT_WINDOW_MS
  COMMENT_RATE_LIMIT_MAX CAPTCHA_FAILURE_LIMIT SENSITIVE_WORDS
  AI_PROVIDER AI_API_KEY AI_API_BASE AI_API_URL AI_MODEL AI_TIMEOUT_SECONDS AI_MAX_CONTEXT_CHARS AI_MAX_CONCURRENT
  AGENT_URL AGENT_TOKEN EMBEDDING_API_URL EMBEDDING_API_KEY EMBEDDING_MODEL EMBEDDING_DIMENSIONS
  RERANK_API_URL RERANK_API_KEY RERANK_MODEL RAG_CHUNK_SIZE RAG_OVERLAP RAG_TOP_K RAG_TOP_N
  RAG_MIN_SIMILARITY RAG_TIMEOUT_SECONDS
`.trim().split(/\s+/))

// The example uses one assignment per line. Reject malformed assignments so a
// broken DATABASE_URL cannot silently cause a new SQLite installation.
function parseSettings(text) {
  const result = Object.create(null)
  if (text.includes('\0')) throw Error('Invalid configuration')
  for (const line of text.replace(/^\uFEFF/, '').split(/\r?\n/)) {
    const trimmed = line.trim()
    if (!trimmed || trimmed.startsWith('#')) continue
    const match = /^(?:export\s+)?([A-Za-z_]\w*)\s*=\s*(.*)$/.exec(trimmed)
    if (!match || Object.hasOwn(result, match[1])) throw Error('Invalid configuration')
    const [, key, raw] = match
    if (raw.startsWith('"') || raw.startsWith("'")) {
      const quoted = /^(?:"([^"]*)"|'([^']*)')\s*(?:#.*)?$/.exec(raw)
      if (!quoted) throw Error('Invalid configuration')
      result[key] = quoted[1] ?? quoted[2]
    } else {
      result[key] = raw.split('#', 1)[0].trim()
    }
  }
  return result
}

export function loadSettings(env = process.env) {
  if (env.ENV_FILE === '') return { ...env }
  try {
    const file = resolve(backend, env.ENV_FILE ?? '.env')
    if (env.ENV_FILE === undefined && !existsSync(file)) {
      try {
        writeFileSync(file, readFileSync(join(backend, '.env.example')), { flag: 'wx', mode: 0o600 })
      } catch (error) {
        if (error.code !== 'EEXIST') throw error
      }
    }
    const text = new TextDecoder('utf-8', { fatal: true }).decode(readFileSync(file))
    return { ...parseSettings(text), ...env }
  } catch {
    throw Error('无法读取配置。请检查 ENV_FILE 或 backend/.env 的路径、权限和格式，每行填写一个 KEY=value。')
  }
}

export async function ensureLocalAdmin(settings, { input = process.stdin, output = process.stdout, signal } = {}) {
  signal?.throwIfAborted()
  if (settings.DATABASE_URL) {
    output.write('PostgreSQL 已有账号请沿用原密码。首次启动前请先迁移旧库，或在新库配置 ADMIN_PASSWORD。\n')
    return {}
  }
  let hasBlogTables = false
  try {
    const path = resolve(backend, settings.SQLITE_FILE || 'data/turbo-blog-django.sqlite')
    const existing = statSync(path, { throwIfNoEntry: false })
    if (existing && !existing.isFile()) throw Error()
    if (existing?.size) {
      // Match initialize() in backend/internal/blog/db.go. Even an empty
      // SQLite database can occupy several pages after VACUUM.
      const { DatabaseSync } = await import('node:sqlite')
      const db = new DatabaseSync(path, { readOnly: true })
      try {
        hasBlogTables = Boolean(db.prepare(
          "SELECT 1 FROM sqlite_master WHERE type='table' AND name GLOB 'blog_*' LIMIT 1",
        ).get())
      } finally {
        db.close()
      }
    }
  } catch {
    throw Error('无法只读检查 SQLite 数据库，请核对 SQLITE_FILE 路径、文件格式和读取权限。')
  }
  signal?.throwIfAborted()
  if (hasBlogTables) {
    output.write('检测到已有 SQLite 数据库，请使用原账号登录。修改 ADMIN_PASSWORD 不会重设已有密码。\n')
    return {}
  }
  if (settings.ADMIN_PASSWORD || settings.ADMIN_TOKEN) return {}
  if (!input.isTTY || typeof input.setRawMode !== 'function') {
    throw Error('新 SQLite 数据库需要初始密码。请在终端交互启动，或先设置 ADMIN_PASSWORD。')
  }

  // readline controls raw mode and editing. Send every echo/redisplay to a
  // sink, including the characters pasted during confirmation.
  const muted = new Writable({ write(_chunk, _encoding, done) { done() } })
  const rl = createInterface({ input, output: muted, terminal: true, historySize: 0 })
  const controller = new AbortController()
  const promptSignal = signal ? AbortSignal.any([signal, controller.signal]) : controller.signal
  const abort = () => controller.abort()
  rl.once('SIGINT', abort)
  rl.once('close', abort)
  async function ask(label) {
    output.write(label)
    try {
      return await rl.question('', { signal: promptSignal })
    } catch {
      throw Error('已取消管理员设置。')
    } finally {
      output.write('\n')
    }
  }
  try {
    const password = await ask('首次启动，请为 admin 设置密码（至少 8 个字符，输入不显示） > ')
    if ([...password].length < 8 || !password.trim()) throw Error('密码至少需要 8 个字符，不能全为空格。')
    if (password !== await ask('请再次输入密码 > ')) throw Error('两次输入的密码不一致，请重新启动。')
    return { ADMIN_PASSWORD: password }
  } finally {
    rl.close()
    muted.end()
  }
}

function buildEnvironment(env) {
  // Do not pass process credentials, VITE_* overrides or the parsed .env to
  // dependency lifecycle scripts, Vite or Go.
  const allowed = new Set(`
    PATH PATHEXT SYSTEMROOT COMSPEC WINDIR USERPROFILE HOME HOMEDRIVE HOMEPATH APPDATA LOCALAPPDATA
    TEMP TMP TMPDIR LANG LC_ALL XDG_CACHE_HOME XDG_CONFIG_HOME
    NPM_CONFIG_CACHE NPM_CONFIG_OFFLINE NPM_CONFIG_REGISTRY
    GOCACHE GOPATH GOROOT GOMODCACHE GOPROXY GOTMPDIR
  `.trim().split(/\s+/))
  const safe = Object.fromEntries(Object.entries(env).filter(([key]) => allowed.has(key.toUpperCase())))
  return { ...safe, CGO_ENABLED: '0' }
}

function execute(name, args, options) {
  // Windows' npm.cmd is a shell wrapper. Invoke the npm CLI with the same
  // Node executable that runs this launcher, even in paths containing spaces.
  if (windows && name === 'npm') {
    const cli = join(dirname(process.execPath), 'node_modules/npm/bin/npm-cli.js')
    name = process.execPath
    args = [cli, ...args]
  }
  return new Promise((resolve, reject) => {
    const child = spawn(name, args, { ...options, stdio: ['ignore', 'inherit', 'inherit'], windowsHide: true })
    child.once('error', reject)
    child.once('close', code => code === 0 ? resolve() : reject(Error('Build failed')))
  })
}

// Hash the small source trees and generated files, excluding secrets, runtime
// data and dependency trees. A missing asset also invalidates the output.
function fingerprint(dir, paths) {
  const hash = createHash('sha256')
  function add(path) {
    const file = join(dir, path)
    const stat = statSync(file, { throwIfNoEntry: false })
    if (!stat) return
    if (stat.isDirectory()) {
      for (const entry of readdirSync(file, { withFileTypes: true }).sort((a, b) => a.name.localeCompare(b.name))) {
        if (!entry.isSymbolicLink() && !entry.name.startsWith('.env')) add(join(path, entry.name))
      }
    } else if (stat.isFile()) {
      hash.update(JSON.stringify([path, stat.size])).update(readFileSync(file))
    }
  }
  for (const path of paths) add(path)
  return hash.digest('hex')
}

// npm ci replaces node_modules. Reuse a matching existing installation when
// adopting a checkout that has already been built, even with no network.
function installed(cwd) {
  const read = path => JSON.parse(readFileSync(join(cwd, path), 'utf8'))
  try {
    const manifest = read('package.json')
    const lock = read('package-lock.json').packages
    const actual = read('node_modules/.package-lock.json').packages
    for (const key of ['dependencies', 'devDependencies']) {
      if (!isDeepStrictEqual(manifest[key], lock[''][key])) return false
    }
    for (const [path, pkg] of Object.entries(lock)) {
      if (!path || pkg.optional) continue
      if (!path.startsWith('node_modules/') || path.includes('..') || path.includes('\\')) return false
      if (actual[path]?.version !== pkg.version || actual[path]?.integrity !== pkg.integrity ||
          !existsSync(join(cwd, path, 'package.json'))) return false
    }
    return true
  } catch {
    return false
  }
}

export async function prepare({ pi = false, server = true, env = process.env, signal } = {}, run = execute) {
  signal?.throwIfAborted()
  const cacheDir = join(root, '.turbo')
  const stateFile = join(cacheDir, 'build.json')
  const binary = windows ? 'turbo-blog.exe' : 'turbo-blog'
  const executable = join(backend, 'bin', binary)
  const tools = buildEnvironment(env)
  const platform = [process.platform, process.arch, process.version].join('-')
  let state = {}
  try {
    const cached = JSON.parse(readFileSync(stateFile, 'utf8'))
    if (cached && typeof cached === 'object' && !Array.isArray(cached)) state = cached
  } catch { /* A missing or interrupted cache is safe to rebuild. */ }

  async function command(dir, name, args) {
    signal?.throwIfAborted()
    try {
      await run(name, args, { cwd: join(root, dir), env: tools, signal })
    } catch {
      signal?.throwIfAborted()
      throw Error(dir + ' 构建失败，请检查工具、依赖缓存和网络后重试（' + name + ' ' + args[0] + '）。')
    }
    signal?.throwIfAborted()
  }
  async function buildJS(dir, inputs, entry) {
    const cwd = join(root, dir)
    const previous = state[dir] ?? {}
    const deps = platform + fingerprint(cwd, ['package.json', 'package-lock.json'])
    const modules = 'node_modules/.package-lock.json'
    const install = !installed(cwd) || (previous.deps !== undefined &&
      (previous.deps !== deps || previous.modules !== fingerprint(cwd, [modules])))
    if (install) {
      await command(dir, 'npm', ['ci', '--prefer-offline', '--no-audit', '--no-fund'])
    }
    const source = fingerprint(cwd, ['src', 'tsconfig.json', ...inputs])
    if (install || previous.source !== source || !existsSync(join(cwd, entry)) ||
        previous.dist !== fingerprint(cwd, ['dist'])) {
      await command(dir, 'npm', ['run', 'build'])
      if (!existsSync(join(cwd, entry))) throw Error(dir + ' 构建未生成入口文件。')
      state[dir] = { deps, modules: fingerprint(cwd, [modules]), source, dist: fingerprint(cwd, ['dist']) }
    }
  }

  try {
    mkdirSync(cacheDir, { recursive: true })
    await buildJS('frontend', ['index.html', 'vite.config.ts', 'public'], 'dist/index.html')
    if (pi) await buildJS('agent', [], 'dist/index.js')
    if (server) {
      mkdirSync(dirname(executable), { recursive: true })
      const source = platform + fingerprint(backend, ['cmd/server', 'internal', 'go.mod', 'go.sum'])
      if (state.backend?.source !== source || !existsSync(executable) ||
          state.backend.binary !== fingerprint(dirname(executable), [binary])) {
        await command('backend', 'go', ['build', '-mod=readonly', '-o', executable, './cmd/server'])
        if (!existsSync(executable)) throw Error('Go 构建未生成服务文件。')
        state.backend = { source, binary: fingerprint(dirname(executable), [binary]) }
      }
    }
    writeFileSync(stateFile, JSON.stringify(state), { mode: 0o600 })
    return server ? executable : undefined
  } catch (error) {
    signal?.throwIfAborted()
    if (error.code || !(error instanceof Error)) throw Error('无法准备项目，请检查目录及文件权限。')
    throw error
  }
}
