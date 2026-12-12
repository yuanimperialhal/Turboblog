#!/usr/bin/env bash
set -euo pipefail

sha=${GITHUB_SHA:-$(git rev-parse HEAD)}
source_url="https://github.com/${GITHUB_REPOSITORY:-yuanimperialhal/Turboblog}"
labels=(--label "org.opencontainers.image.source=$source_url" --label "org.opencontainers.image.revision=$sha")
web="turboblog:$sha"
pi="turboblog-agent:$sha"
docker build "${labels[@]}" --tag "$web" .
docker build "${labels[@]}" --tag "$pi" ./agent

containers=()
cleanup() {
  local status=$? id
  for id in "${containers[@]}"; do
    if (( status != 0 )); then docker logs --tail 30 "$id" >&2 || true; fi
    docker rm --force "$id" >/dev/null
  done
}
trap cleanup EXIT

password=$(openssl rand -hex 24)
web_id=$(docker run --detach --publish 127.0.0.1::8080 --env "ADMIN_PASSWORD=$password" "$web")
containers+=("$web_id")
pi_id=$(docker run --detach --publish 127.0.0.1::8090 "$pi")
containers+=("$pi_id")
web_addr=$(docker port "$web_id" 8080/tcp)
pi_addr=$(docker port "$pi_id" 8090/tcp)

check() {
  echo "Checking $1"
  curl --noproxy '*' -fsS --max-time 4 --retry 15 --retry-delay 1 --retry-all-errors "$1" | grep -F "$2" >/dev/null
}
check "http://$web_addr/api/health" '"ok":true'
check "http://$web_addr/" '<div id="app">'
check "http://$pi_addr/health" '"ok":true'

if [[ ${GITHUB_EVENT_NAME:-} == push && ${GITHUB_REF:-} == refs/tags/v* ]]; then
  docker save --output "$RUNNER_TEMP/turboblog-images.tar" "$web" "$pi"
fi
