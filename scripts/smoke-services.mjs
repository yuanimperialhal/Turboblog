import { execFileSync, spawn } from 'node:child_process'
import { once } from 'node:events'
import { createServer } from 'node:net'
import { join, resolve } from 'node:path'
import { setTimeout as sleep } from 'node:timers/promises'

export const backend = resolve(import.meta.dirname, '../backend')
export const host = '127.0.0.1'

// Never inherit an ambient database URL, provider credentials or Pi config.
export function runtimeEnv(root) {
  return {
    SystemRoot: process.env.SystemRoot, WINDIR: process.env.WINDIR,
    TEMP: root, TMP: root, TMPDIR: root, HOME: root, USERPROFILE: root,
    APPDATA: root, LOCALAPPDATA: root, XDG_CONFIG_HOME: root,
  }
}

export function buildServer(root) {
  const executable = join(root, process.platform === 'win32' ? 'smoke.exe' : 'smoke')
  execFileSync('go', ['build', '-mod=readonly', '-o', executable, './cmd/server'], {
    cwd: backend, stdio: 'inherit', env: { ...process.env, CGO_ENABLED: '0' },
  })
  return executable
}

export async function freePort() {
  const reservation = createServer().listen(0, host)
  await once(reservation, 'listening')
  const port = String(reservation.address().port)
  reservation.close()
  await once(reservation, 'close')
  return port
}

export async function withService({ executable, args = [], cwd, env, health }, check) {
  const server = spawn(executable, args, { cwd, env, stdio: 'inherit', windowsHide: true })
  await once(server, 'spawn')
  const closed = once(server, 'close')
  try {
    for (let attempt = 0; attempt < 150; attempt++) {
      if (server.exitCode !== null) throw Error('Process exited before startup: ' + health)
      const response = await fetch(health, { signal: AbortSignal.timeout(1500) }).catch(() => null)
      if (response?.ok) {
        await response.body?.cancel()
        return await check()
      }
      await sleep(100)
    }
    throw Error('Health check timed out: ' + health)
  } finally {
    server.kill()
    await closed
  }
}
