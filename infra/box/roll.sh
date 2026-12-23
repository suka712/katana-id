#!/usr/bin/env bash
# On the box, as root: puts the replicas on a commit's image, one at a time. If
# one doesn't come up, those already changed go back and the rest never move.
#
#   roll.sh <full commit SHA>
set -euo pipefail
cd /opt/katana
NEW=$1
OLD=$(sed -n 's/^TAG=//p' .env 2>/dev/null || true)
export TAG=$NEW
exec 9> /run/katana-roll.lock
flock -n 9 || { echo "Another deploy is running" >&2; exit 1; }

compose() { docker compose --progress quiet "$@"; }
nginx() { compose exec -T lb nginx -c /etc/nginx/katana/nginx.conf "$@" 2>&1 | grep -E 'emerg|error' >&2 || true; }

# Has nginx send requests to every replica but the one given.
spare() {
  for i in 1 2 3; do
    echo "server server$i:8080 resolve max_fails=1 fail_timeout=2s$([[ $i != "$1" ]] || echo ' down');"
  done > nginx/replicas.conf
  nginx -s reload
  sleep 2 # until the old settings' last requests are done, and the new ones' addresses known
}
replace() { # which, with what: true if it is healthy within a minute
  spare "$1"
  TAG=$2 compose up -d --no-deps "server$1" || return 1
  for _ in $(seq 60); do
    compose exec -T lb wget -q -T 2 -O /dev/null "http://server$1:8080/health" 2>/dev/null && return
    sleep 1
  done
  return 1
}

# Whatever goes wrong before the loop leaves the replicas as they are.
compose pull --policy missing
[[ -e nginx/replicas.conf ]] || for i in 1 2 3; do echo "server server$i:8080 resolve;"; done > nginx/replicas.conf
# The file is only for nginx's configuration: without a token nobody may watch.
(umask 077; sed -n 's/^\([0-9A-Za-z]\{32,\}\)$/"Bearer \1" 1;/p' /etc/katana/metrics-token 2>/dev/null > nginx/metrics-token.conf || true)
compose up -d --no-deps redis host lb
compose exec -T lb nginx -c /etc/nginx/katana/nginx.conf -t -q
trap 'spare none' EXIT

for n in 1 2 3; do
  if ! replace $n "$NEW"; then
    echo "server$n didn't become healthy on $NEW. Its last words:" >&2
    compose logs --no-log-prefix --tail 20 "server$n" >&2 || true
    if [[ -n $OLD ]]; then
      for m in $(seq $n -1 1); do replace "$m" "$OLD" || echo "server$m isn't healthy on $OLD either" >&2; done
      echo "Back on $OLD" >&2
    fi
    exit 1
  fi
  echo "server$n is on $NEW"
done
echo "TAG=$NEW" > .env
docker image prune -af --filter until=720h >/dev/null
