#!/usr/bin/env bash
on_exit() {
  local status=$?
  if [[ $status != 0 && $status != 130 ]]; then
    read -r -p '启动失败，请查看上方提示。按回车键关闭窗口。' || true
  fi
}
if [[ -t 0 && " $* " != *" --no-browser "* ]]; then
  trap on_exit EXIT
fi

CDPATH='' cd -P -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." || exit 1
source ./scripts/bootstrap.sh || exit 1
if [[ ! -t 0 || " $* " == *" --no-browser "* ]]; then
  exec node scripts/launch.mjs "$@"
fi
node scripts/launch.mjs "$@"
