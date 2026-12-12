#!/usr/bin/env bash
if [[ -t 0 ]]; then
  trap 'read -r -p "请查看上方结果。按回车键关闭窗口。" || true' EXIT
fi

CDPATH='' cd -P -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." || exit 1
source ./scripts/bootstrap.sh || exit 1
CDPATH='' cd -- ./backend || exit 1
CGO_ENABLED=0 go run -mod=readonly ./cmd/reset-password
