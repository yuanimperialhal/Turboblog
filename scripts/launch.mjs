import { spawn } from 'node:child_process'
import { once } from 'node:events'
import { createServer, isIP } from 'node:net'
import { join, resolve } from 'node:path'
import { createInterface } from 'node:readline'
import { setTimeout as delay } from 'node:timers/promises'
import { ensureLocalAdmin, loadSettings, prepare, settingsKeys } from './prepare.mjs'

const root = resolve(import.meta.dirname, '..')
const windows = process.platform === 'win32'
const controller = new AbortController()
const { signal } = controller
const services = []
const reservations = []

function pick(source, keys) {
  return Object.fromEntries(keys.filter(key => source[key] !== undefined).map(key => [key, source[key]]))
}

// Only inherit OS settings from the launcher. Each service gets its own
// configuration allowlist and never re-reads the shared file.
const system = pick(process.env, [
  'PATH', 'HOME', 'USERPROFILE', 'SystemRoot', 'WINDIR', 'APPDATA', 'LOCALAPPDATA',
  'TEMP', 'TMP', 'TMPDIR', 'LANG', 'LC_ALL', 'TZ', 'SSL_CERT_FILE', 'SSL_CERT_DIR',
  'NODE_EXTRA_CA_CERTS',
])
const piKeys = [
  'AGENT_TOKEN', 'AI_PROVIDER', 'AI_API_KEY', 'AI_API_BASE', 'AI_API_URL',
  'AI_MODEL', 'AI_TIMEOUT_SECONDS', 'AI_MAX_CONTEXT_CHARS',
]

function endpoint(host, port) {
  if (host === 'localhost') host = '127.0.0.1'
  if (!isIP(host)) throw Error('HOST 或 AGENT_HOST 请填写本机 IP 地址或 localhost。')
  if (!/^\d+$/.test(port) || Number(port) < 1 || Number(port) > 65535) {
    throw Error('端口必须为 1 到 65535 的整数。')
  }
  const ip = host === '0.0.0.0' ? '127.0.0.1' : host === '::' ? '::1' : host
  const address = isIP(ip) === 6 ? '[' + ip + ']' : ip
  return { host, port: Number(port), base: 'http://' + address + ':' + Number(port) }
}

function localPi(settings) {
  if (!settings.AGENT_URL || !settings.AGENT_TOKEN?.trim()) return null
  const url = URL.parse(settings.AGENT_URL)
  if (!url || !['http:', 'https:'].includes(url.protocol) || url.username || url.password) {
    throw Error('AGENT_URL 应为完整的 HTTP 或 HTTPS 地址。')
  }
  if (!['127.0.0.1', 'localhost', '[::1]'].includes(url.hostname)) return null
  const ip = url.hostname === '[::1]' ? '::1' : '127.0.0.1'
  const pi = endpoint(settings.AGENT_HOST || ip, settings.AGENT_PORT || url.port || '80')
  if (url.protocol !== 'http:' || url.pathname !== '/ask' || url.search || url.hash ||
      pi.base !== endpoint(ip, url.port || '80').base) {
    throw Error('本机 AGENT_URL 应为 http://本机地址:端口/ask，请检查 AGENT_HOST 和 AGENT_PORT。')
  }
  return pi
}

// Hold the sockets while preparing dependencies so a second click cannot
// race the first build. Never probe or stop a process already using a port.
async function reserve({ host, port }) {
  const socket = createServer(client => client.destroy())
  try {
    socket.listen({ host, port, exclusive: true })
    await once(socket, 'listening')
  } catch {
    throw Error('端口 ' + port + ' 已被占用或无法绑定。请检查已打开的启动窗口和端口设置。')
  }
  reservations.push(socket)
  return socket
}

async function start(name, socket, command, args, cwd, env) {
  await new Promise(resolve => socket.close(resolve))
  signal.throwIfAborted()
  const child = spawn(command, args, {
    cwd, env: { ...system, ...env, ENV_FILE: '' },
    stdio: ['ignore', 'inherit', 'inherit'], windowsHide: true,
  })
  const exited = once(child, 'close').catch(() => {})
  services.push({ child, exited })
  child.once('error', () => controller.abort(Error(name + ' 无法启动，请检查运行环境。')))
  child.once('exit', () => controller.abort(Error(name + ' 已退出，请检查上方错误及后端配置。')))
}

async function ready(name, url) {
  const deadline = Date.now() + 45_000
  while (Date.now() < deadline) {
    signal.throwIfAborted()
    try {
      const res = await fetch(url, {
        redirect: 'error', signal: AbortSignal.any([signal, AbortSignal.timeout(1500)]),
      })
      const status = await res.json()
      if (res.ok && status.ok === true && (name === 'Pi' || status.service === 'study-blog-api')) return
    } catch { /* Retry while the child is still initializing the database. */ }
    await delay(200)
  }
  throw Error(name + ' 就绪检查超时，请检查端口和服务日志。')
}

async function checkEditor(login) {
  const options = { redirect: 'error', signal: AbortSignal.any([signal, AbortSignal.timeout(5000)]) }
  try {
    const response = await fetch(login, options)
    const html = await response.text()
    const entry = html.match(/<script type="module"[^>]+src="(\/assets\/[\w.-]+\.js)"/)?.[1]
    if (response.ok && html.includes('id="app"') && entry) {
      const script = await fetch(new URL(entry, login), { ...options, method: 'HEAD' })
      if (script.ok && script.headers.get('content-type')?.includes('javascript')) return
    }
  } catch { /* Give the same actionable message for missing or unreachable files. */ }
  throw Error('编辑器页面未就绪，请检查 DIST_DIR 和 Vue 构建产物。')
}

function openBrowser(url) {
  const desktop = pick(process.env, [
    'DISPLAY', 'WAYLAND_DISPLAY', 'XAUTHORITY', 'XDG_RUNTIME_DIR', 'XDG_CURRENT_DESKTOP',
    'DBUS_SESSION_BUS_ADDRESS', 'XDG_DATA_DIRS', 'XDG_CONFIG_HOME',
  ])
  if (!windows && !desktop.DISPLAY && !desktop.WAYLAND_DISPLAY) return
  const command = windows ? join(system.SystemRoot, 'System32', 'rundll32.exe') : 'xdg-open'
  const args = windows ? ['url.dll,FileProtocolHandler', url] : [url]
  const browser = spawn(command, args, {
    env: { ...system, ...desktop }, detached: true, stdio: 'ignore', windowsHide: true,
  })
  browser.on('error', () => console.warn('未能自动打开浏览器，请手动访问上面的登录地址。'))
  browser.unref()
}

async function launch() {
  if (process.argv.slice(2).some(arg => arg !== '--no-browser')) {
    throw Error('用法：node scripts/launch.mjs [--no-browser]')
  }
  const settings = loadSettings()
  const go = endpoint(settings.HOST || '127.0.0.1', settings.PORT || '8080')
  const pi = localPi(settings)
  const goSocket = await reserve(go)
  const piSocket = pi && await reserve(pi)
  signal.throwIfAborted()
  const admin = await ensureLocalAdmin(settings, { signal })
  signal.throwIfAborted()
  const executable = await prepare({ pi: Boolean(pi), signal })
  signal.throwIfAborted()
  const goEnv = { ...pick(settings, settingsKeys), ...admin, HOST: go.host, PORT: String(go.port) }
  if (pi) {
    // The local agent must call this Go child, even if the template still
    // contains the default callback port after the user has changed PORT.
    await start('Pi', piSocket, process.execPath, ['dist/index.js'], join(root, 'agent'), {
      ...pick(settings, piKeys), AGENT_HOST: pi.host, AGENT_PORT: String(pi.port), GO_API_URL: go.base,
    })
    await ready('Pi', pi.base + '/health')
    goEnv.AGENT_URL = pi.base + '/ask'
  }
  const storage = settings.DATABASE_URL ? 'PostgreSQL' : 'SQLite'
  await start('Go（' + storage + '）', goSocket, executable, [], join(root, 'backend'), goEnv)
  await ready('Go', go.base + '/api/health')
  const login = go.base + '/editor'
  await checkEditor(login)
  signal.throwIfAborted()
  console.log('登录地址 ' + login + '\n请保持窗口打开，按 Ctrl+C 停止本次启动的服务。')
  if (!process.argv.includes('--no-browser')) openBrowser(login)
  await once(signal, 'abort')
  throw signal.reason
}

const stop = () => controller.abort()
for (const event of ['SIGINT', 'SIGTERM', 'SIGHUP', ...(windows ? ['SIGBREAK'] : [])]) {
  process.on(event, stop)
}
const input = !process.stdin.isTTY && createInterface({ input: process.stdin, terminal: false })
if (input) input.on('line', line => { if (line.trim() === 'stop') stop() })

try {
  await launch()
} catch (error) {
  const reason = signal.aborted ? signal.reason : error
  if (reason.name !== 'AbortError') {
    console.error('启动失败：' + reason.message)
    process.exitCode = 1
  }
} finally {
  if (input) input.close()
  for (const socket of reservations) if (socket.listening) socket.close()
  await Promise.all(services.map(async ({ child, exited }) => {
    if (child.exitCode !== null || child.signalCode !== null) return
    child.kill()
    const force = setTimeout(() => child.kill('SIGKILL'), 3000)
    await exited
    clearTimeout(force)
  }))
}
