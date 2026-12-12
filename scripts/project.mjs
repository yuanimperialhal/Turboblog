// Root npm commands share the desktop launcher's build cache and lockfiles.
import { spawnSync } from 'node:child_process'
import { existsSync, readdirSync } from 'node:fs'
import { delimiter, join, resolve } from 'node:path'
import { prepare } from './prepare.mjs'

const root = resolve(import.meta.dirname, '..')
const [action] = process.argv.splice(2, 1)
const allowed = new Set((
  'PATH PATHEXT SYSTEMROOT COMSPEC WINDIR PROGRAMFILES USERPROFILE HOME HOMEDRIVE HOMEPATH ' +
  'PROCESSOR_ARCHITECTURE PROCESSOR_ARCHITEW6432 ' +
  'APPDATA LOCALAPPDATA TEMP TMP TMPDIR LANG LC_ALL XDG_CACHE_HOME XDG_CONFIG_HOME ' +
  'NPM_CONFIG_CACHE NPM_CONFIG_OFFLINE NPM_CONFIG_REGISTRY GOCACHE GOPATH GOROOT GOMODCACHE GOPROXY GOTMPDIR'
).split(' '))

function environment() {
  return Object.fromEntries(Object.entries(process.env).filter(([key]) => allowed.has(key.toUpperCase())))
}

// Use tools installed by bootstrap.{ps1,sh} without downloading anything here.
function useGo() {
  const tools = join(root, '.turbo/tools')
  const cache = join(root, '.codex_tmp')
  const local = existsSync(tools)
    ? readdirSync(tools).filter(name => /^go\d/.test(name)).map(name => join(tools, name))
    : []
  const fallback = join(cache, 'go')
  for (const dir of ['', ...local, fallback]) {
    const bin = join(dir, 'bin')
    const probe = spawnSync(dir ? join(bin, 'go') : 'go', ['version'], {
      env: { ...environment(), GOTOOLCHAIN: 'local' }, encoding: 'utf8', windowsHide: true,
    })
    if (probe.status !== 0 || !/^go version go1\.(?:2[5-9]|[3-9]\d)\b/.test(probe.stdout)) continue
    if (dir) {
      process.env.PATH = bin + delimiter + process.env.PATH
      delete process.env.GOROOT
    }
    if (dir === fallback) {
      process.env.GOPATH ||= join(cache, 'gopath')
      process.env.GOCACHE ||= join(cache, 'gocache')
    }
    return
  }
  throw Error('找不到 Go 1.25+。请先运行 scripts/Windows/start.bat 或 scripts/Linux/start.sh 准备工具。')
}

function run(command, args, env = environment()) {
  const child = spawnSync(command, args, { cwd: root, env, stdio: 'inherit', windowsHide: true })
  if (child.error) throw Error('无法运行 ' + command + '，请检查工具安装和 PATH。')
  if (child.status !== 0) process.exit(child.status ?? 1)
}

try {
  useGo()
  if (action === 'start') {
    await import('./launch.mjs')
  } else if (action === 'reset-password') {
    if (process.argv.length > 2) throw Error('请在提示后输入密码，勿通过命令行传递。')
    const env = { ...environment(), CGO_ENABLED: '0' }
    for (const key of ['ENV_FILE', 'DATABASE_URL', 'SQLITE_FILE']) {
      if (process.env[key] !== undefined) env[key] = process.env[key]
    }
    run('go', ['-C', 'backend', 'run', '-mod=readonly', './cmd/reset-password'], env)
  } else if (['build', 'test', 'smoke'].includes(action)) {
    await prepare({ pi: true, server: action === 'build', env: environment() })
    if (action === 'test') {
      for (const dir of ['frontend', 'agent']) {
        run(process.execPath, [process.env.npm_execpath, '--prefix', dir, 'test'])
      }
      run('go', ['-C', 'backend', 'test', '-mod=readonly', './...'])
      run(process.execPath, ['--test', 'scripts/bootstrap.test.mjs', 'scripts/prepare.test.mjs'])
    } else if (action === 'smoke') {
      run(process.execPath, ['scripts/smoke.mjs'])
      run(process.execPath, ['scripts/smoke-agent.mjs'])
    }
  } else {
    throw Error('请使用 npm run 查看可用命令。')
  }
} catch (error) {
  console.error(error.message)
  process.exitCode = 1
}
