#!/usr/bin/env bash
# Source from the repository root. Keep PATH changes in the launch process.
turbo_has_node() {
  local version
  version=$(node --version 2>/dev/null) || return 1
  [[ $version =~ ^v([0-9]+)\.([0-9]+)\.[0-9]+$ ]] &&
    (( BASH_REMATCH[1] > 22 || (BASH_REMATCH[1] == 22 && BASH_REMATCH[2] >= 19) )) &&
    npm --version >/dev/null 2>&1
}

turbo_has_go() {
  local version
  version=$(GOTOOLCHAIN=local go version 2>/dev/null) || return 1
  [[ $version =~ ^go\ version\ go([0-9]+)\.([0-9]+)(\.[0-9]+)?[[:space:]] ]] &&
    (( BASH_REMATCH[1] > 1 || (BASH_REMATCH[1] == 1 && BASH_REMATCH[2] >= 25) ))
}

turbo_download() {
  if command -v curl >/dev/null; then
    curl --disable -fsS --proto '=https' --max-time 300 --retry 2 -o "$2" "$1"
  elif command -v wget >/dev/null; then
    wget -q --max-redirect=0 --timeout=60 --tries=2 -O "$2" "$1"
  elif turbo_has_node; then
    node --input-type=module -e '
      import {createWriteStream} from "node:fs"
      import {pipeline} from "node:stream/promises"
      const response = await fetch(process.argv[1], {redirect:"error", signal:AbortSignal.timeout(300000)})
      if (!response.ok) process.exit(1)
      await pipeline(response.body, createWriteStream(process.argv[2]))
    ' "$1" "$2" 2>/dev/null
  else
    echo "缺少下载工具，请安装 curl 或 wget。" >&2
    return 1
  fi
}

# A verified archive is unpacked in a temporary directory on the same volume.
turbo_install() (
  local url=$1 hash=$2 dest=$3 work actual
  [[ ! -d $dest ]] || return 0
  umask 077
  mkdir -p -- "$PWD/.turbo/tools" || return 1
  work=$(mktemp -d "$PWD/.turbo/tools/.prepare-XXXXXXXX") || return 1
  trap 'rm -rf -- "$work"' EXIT
  echo "正在准备 ${dest##*/}…" >&2
  turbo_download "$url" "$work/package.tar.gz" || return 1
  actual=$(sha256sum < "$work/package.tar.gz") || return 1
  if [[ ${actual%% *} != "$hash" ]]; then
    echo "SHA-256 校验失败，已停止安装。" >&2
    return 1
  fi
  mkdir "$work/unpack" &&
    tar -xzf "$work/package.tar.gz" --strip-components=1 -C "$work/unpack" &&
    mv -T -- "$work/unpack" "$dest"
)

turbo_bootstrap() {
  local os arch node_arch go_arch node_sha go_sha node_name go_name tools="$PWD/.turbo/tools"
  local cache="$PWD/.codex_tmp"
  os=$(uname -s) || return 1
  if ! turbo_has_go && [[ -x "$cache/go/bin/go" || ( $os == MINGW* && -x "$cache/go/bin/go.exe" ) ]]; then
    export PATH="$cache/go/bin:$PATH"
    if turbo_has_go; then
      if [[ $os == MINGW* ]]; then cache=$(cygpath -w "$cache") || return 1; fi
      export GOCACHE="${GOCACHE:-$cache/gocache}" GOPATH="${GOPATH:-$cache/gopath}"
    fi
  fi
  turbo_has_node && turbo_has_go && return 0
  [[ $os == Linux ]] || return 1

  # SHA-256 from nodejs.org/dist/v24.24.0/SHASUMS256.txt and go.dev/dl/.
  arch=$(uname -m) || return 1
  case "$arch" in
    x86_64|amd64)
      node_arch=x64; go_arch=amd64
      node_sha=dde10a3a9dc4b3a942ecd0aef322dd9ed3ad869eebe7988cfba8101efd6ea937
      go_sha=625e6b3f7170876645a980a9c5813c1bba8b3182ba2d06f002b8dcbb599b9f1f ;;
    arm64|aarch64)
      node_arch=arm64; go_arch=arm64
      node_sha=b6f6681e3560e4d61ffbcd6686e25640624276f4b6b28015647bbeee0fb9a5a8
      go_sha=f9d17b1a3568a74cf5ff519f43de64dd6b90460fb0fc875324b3df8aba991428 ;;
    *) return 1 ;;
  esac
  if ! turbo_has_node; then
    node_name="node-v24.24.0-linux-$node_arch"
    turbo_install "https://nodejs.org/dist/v24.24.0/$node_name.tar.gz" "$node_sha" "$tools/$node_name" || return 1
    export PATH="$tools/$node_name/bin:$PATH"
    turbo_has_node || return 1
  fi
  if ! turbo_has_go; then
    go_name="go1.26.12-linux-$go_arch"
    turbo_install "https://dl.google.com/go/go1.26.12.linux-$go_arch.tar.gz" "$go_sha" "$tools/$go_name" || return 1
    export PATH="$tools/$go_name/bin:$PATH"
    unset GOROOT
    turbo_has_go || return 1
  fi
}

turbo_bootstrap || {
  echo "工具准备失败，请检查网络或手动安装 Node.js 22.19+（含 npm）和 Go 1.25+ 后重试。" >&2
  return 1
}
