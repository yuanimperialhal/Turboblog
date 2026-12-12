import assert from 'node:assert/strict'
import { spawnSync } from 'node:child_process'
import { copyFileSync, existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { dirname, join, resolve } from 'node:path'
import { test } from 'node:test'
import { fileURLToPath } from 'node:url'

const root = dirname(dirname(fileURLToPath(import.meta.url)))
const windows = process.platform === 'win32'
const bash = windows ? join(process.env.ProgramFiles, 'Git', 'bin', 'bash.exe') : 'bash'

function fixture(t, extension) {
  const path = mkdtempSync(join(tmpdir(), 'turbo tools '))
  t.after(() => {
    assert.equal(dirname(path), resolve(tmpdir()))
    rmSync(path, { recursive: true, force: true })
  })
  mkdirSync(join(path, 'scripts'))
  const file = `scripts/bootstrap.${extension}`
  copyFileSync(join(root, file), join(path, file))
  return path
}

function run(exe, args, cwd, expected = 0) {
  const { status, error, stdout, stderr } = spawnSync(exe, args, { cwd, encoding: 'utf8', timeout: 25000 })
  if (error) throw error
  assert.equal(status, expected, stdout + stderr)
  return stdout + stderr
}

test('official checksums are pinned for both architectures, with platform encodings', () => {
  for (const ext of ['sh', 'ps1']) {
    const text = readFileSync(join(root, `scripts/bootstrap.${ext}`), 'utf8')
    if (ext === 'sh') assert.doesNotMatch(text, /\r/)
    else assert.equal(text.charCodeAt(0), 0xfeff)
    assert.equal(new Set(text.match(/\b[a-f0-9]{64}\b/g)).size, 4)
    assert.match(text, /https:\/\/nodejs.org\/dist\//)
    assert.match(text, /https:\/\/dl.google.com\/go\//)
    assert.doesNotMatch(text, /(?:Invoke-Expression|\beval\b|\bsudo\b|\.env\b)/i)
  }
  assert.match(readFileSync(join(root, '.gitignore'), 'utf8'), /^\/\.turbo\/\r?$/m)
})

test('Bash reuses a compatible PATH and refuses corrupt downloads before extraction', {
  skip: windows && !existsSync(bash),
}, t => {
  const cwd = fixture(t, 'sh')
  const bin = join(cwd, 'mock')
  mkdirSync(bin)
  const mock = (name, body) => writeFileSync(join(bin, name), '#!/bin/bash\n' + body + '\n', { mode: 0o755 })
  mock('node', 'echo v22.19.0')
  mock('npm', 'echo 10.9.8')
  mock('go', 'echo "go version go1.25.0 linux/amd64"')
  mock('uname', 'if [[ $1 == -m ]]; then echo x86_64; else echo Linux; fi')
  mock('curl', 'exit 88')
  const command = code => ['--noprofile', '--norc', '-c', 'set -eu; export PATH="$PWD/mock:/usr/bin:/bin"; ' + code]
  run(bash, command('source ./scripts/bootstrap.sh; [[ ! -e .turbo ]]'), cwd)
  mock('go', 'echo "go version go1.24.9 linux/amd64"')
  mock('curl', 'while (( $# )); do if [[ $1 == -o ]]; then echo corrupt > "$2"; exit 0; fi; shift; done; exit 1')
  mock('tar', 'touch "$PWD/unpacked"; exit 2')
  const output = run(bash, command('source ./scripts/bootstrap.sh || exit 7'), cwd, 7)
  assert.match(output, /SHA-?256/i)
  assert.equal(existsSync(join(cwd, 'unpacked')), false)
})

const powershell = code => ['-NoProfile', '-NonInteractive', '-ExecutionPolicy', 'Bypass', '-Command', code]

test('Windows rejects a damaged Node archive without reading secrets or modifying user PATH', { skip: !windows }, t => {
  const cwd = fixture(t, 'ps1')
  run('powershell.exe', powershell(String.raw`
    $ErrorActionPreference = 'Stop'
    $env:Path = "$env:SystemRoot\System32"
    function Invoke-WebRequest { param($Uri, $OutFile) [IO.File]::WriteAllText($OutFile, 'invalid zip') }
    try { . .\scripts\bootstrap.ps1 } catch {
      if ($_.Exception.Message -match 'SHA-?256') { exit 0 }
      throw
    }
    exit 1
  `), cwd)
})

test('Windows reuses the repository Go toolchain and cache when absent from PATH', {
  skip: !windows || !existsSync(join(root, '.codex_tmp/go/bin/go.exe')),
}, () => {
  run('powershell.exe', powershell(String.raw`
    $ErrorActionPreference = 'Stop'
    $env:Path = (Split-Path (Get-Command node.exe).Source) + ";$env:SystemRoot\System32"
    $env:GOPATH = $null
    $env:GOCACHE = $null
    function Invoke-WebRequest { throw 'unexpected download' }
    . .\scripts\bootstrap.ps1
    if ((Get-Command go.exe).Source -ne "$PWD\.codex_tmp\go\bin\go.exe" -or
       $env:GOPATH -ne "$PWD\.codex_tmp\gopath" -or $env:GOCACHE -ne "$PWD\.codex_tmp\gocache") { exit 1 }
  `), root)
})
