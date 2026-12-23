#!/usr/bin/env bash
# Rehearses infra/box on this machine: a fresh Ubuntu runs setup.sh, then
# deploy.sh puts the API on it over SSH, three times: for the first time, then
# under load a good build and one that doesn't start. No request may fail, and
# the bad build may change nothing. The certificate comes from Pebble, Let's Encrypt's test server.
# A Prometheus watches all of it with ksx's configuration (ops/ksx).
#
# Pretend: AWS (a script that answers as its CLI would) and the database (a
# local Postgres). Needs Docker, and takes a few minutes.
#
#   MEMORY=240m scripts/test-box.sh    with what Ubuntu leaves free on the real one
set -euo pipefail
cd "$(dirname "$0")/.."
ID=katana-box-test
TMP=$(mktemp -d)
cleanup() {
  docker rm -fv $ID-prom $ID-runner $ID $ID-db $ID-pebble >/dev/null 2>&1 || true
  docker network rm $ID >/dev/null 2>&1 || true
  docker volume rm $ID >/dev/null 2>&1 || true
  rm -rf "$TMP"
}
trap cleanup EXIT
cleanup; mkdir -p "$TMP"
step() { echo "== $*"; }

GOOD1=$(printf 'a%.0s' {1..40}) GOOD2=$(printf 'b%.0s' {1..40}) BAD=$(printf 'c%.0s' {1..40})
IMAGE=registry.gitlab.com/nauri/katana-id/server

step "images"
docker build -q -t $IMAGE:$GOOD1 server >/dev/null
docker tag $IMAGE:$GOOD1 $IMAGE:$GOOD2
printf 'FROM redis:8-alpine\nENTRYPOINT ["sh","-c","echo I am broken; exit 1"]\n' | docker build -q -t $IMAGE:$BAD - >/dev/null
for i in ghcr.io/letsencrypt/pebble:latest ubuntu:24.04 alpine:3.24; do docker pull -q $i >/dev/null; done
docker save $IMAGE:$GOOD1 $IMAGE:$GOOD2 $IMAGE:$BAD -o "$TMP/images.tar"
docker rmi $IMAGE:$GOOD1 $IMAGE:$GOOD2 $IMAGE:$BAD >/dev/null

step "a database, a certificate authority and an empty Ubuntu"
docker network create $ID >/dev/null
docker run -d --name $ID-db --network $ID --network-alias db.test -e POSTGRES_PASSWORD=pw postgres:17 >/dev/null
cat > "$TMP/pebble.json" <<'JSON'
{"pebble": {"listenAddress": "0.0.0.0:14000", "managementListenAddress": "0.0.0.0:15000",
  "certificate": "test/certs/localhost/cert.pem", "privateKey": "test/certs/localhost/key.pem",
  "httpPort": 80, "tlsPort": 443, "ocspResponderURL": ""}}
JSON
docker run -d --name $ID-pebble --network $ID --network-alias pebble.test -v "$TMP/pebble.json:/pebble.json:ro" \
  ghcr.io/letsencrypt/pebble:latest -config /pebble.json >/dev/null
docker volume create $ID >/dev/null
docker run -d --privileged ${MEMORY:+--memory $MEMORY --memory-swap $((${MEMORY%m} + 1024))m --cpus 2} --name $ID --network $ID --network-alias api.katanaid.com -v $ID:/var/lib/docker \
  -v "$PWD/infra/box/setup.sh:/setup.sh:ro" -v "$TMP/images.tar:/images.tar:ro" ubuntu:24.04 sleep infinity >/dev/null

# What Lightsail's Ubuntu has and this one doesn't: sudo, and an SSH server that
# takes Lightsail's temporary keys.
ssh-keygen -q -t ed25519 -N '' -f "$TMP/ca"
ssh-keygen -q -t ed25519 -N '' -f "$TMP/key"
ssh-keygen -q -s "$TMP/ca" -I test -n ubuntu -V +1h "$TMP/key.pub"
docker cp -q "$TMP/ca.pub" $ID:/etc/ssh-ca.pub
docker exec $ID sh -euc '
  apt-get update -qq && DEBIAN_FRONTEND=noninteractive apt-get install -yqq openssh-server sudo openssl iptables >/dev/null 2>&1
  echo "ubuntu ALL=(ALL) NOPASSWD:ALL" > /etc/sudoers.d/ubuntu
  echo "TrustedUserCAKeys /etc/ssh-ca.pub" >> /etc/ssh/sshd_config
  mkdir -p /run/sshd && /usr/sbin/sshd
  ln -s /bin/true /usr/local/bin/swapon' # no swap in a container

step "setup.sh"
docker exec $ID sh /setup.sh > "$TMP/setup.log" 2>&1 || { tail -20 "$TMP/setup.log"; exit 1; }
# systemd would start it, and give it control groups of its own and 1024 open files.
docker exec -d $ID sh -c '
  mkdir -p /sys/fs/cgroup/init
  while ! { xargs -rn1 < /sys/fs/cgroup/cgroup.procs > /sys/fs/cgroup/init/cgroup.procs || :
            sed -e "s/ / +/g" -e "s/^/+/" < /sys/fs/cgroup/cgroup.controllers > /sys/fs/cgroup/cgroup.subtree_control; }; do :; done
  ulimit -Sn 1024; dockerd > /var/log/dockerd.log 2>&1'
for _ in $(seq 60); do docker exec $ID docker info >/dev/null 2>&1 && break; sleep 1; done
docker exec $ID docker load -q -i /images.tar >/dev/null
docker exec $ID sh -c 'docker --version; docker compose version'

# deploy.sh runs where the pipeline runs it, with a pretend AWS.
mkdir -p "$TMP/repo/infra" "$TMP/repo/ops" "$TMP/bin"
cp -R infra/box "$TMP/repo/infra/" && cp -R ops/nginx "$TMP/repo/ops/"
sed -i.bak 's#uri https://.*#uri https://pebble.test:14000/dir; ssl_verify off;#' "$TMP/repo/infra/box/nginx.conf"
grep -q pebble "$TMP/repo/infra/box/nginx.conf"
IP=$(docker inspect -f "{{(index .NetworkSettings.Networks \"$ID\").IPAddress}}" $ID)
docker exec $ID cat /etc/ssh/ssh_host_ed25519_key.pub > "$TMP/host.pub"
python3 - "$TMP" "$IP" <<'PY'
import json, sys
tmp, ip = sys.argv[1:]
algorithm, key = open(tmp + "/host.pub").read().split()[:2]
json.dump({"accessDetails": {"username": "ubuntu", "ipAddress": ip, "privateKey": open(tmp + "/key").read(),
  "certKey": open(tmp + "/key-cert.pub").read(), "hostKeys": [{"algorithm": algorithm, "publicKey": key}]}},
  open(tmp + "/access.json", "w"))
PY
mkdir "$TMP/prom" && openssl rand -hex 24 > "$TMP/prom/metrics-token"
cat > "$TMP/bin/aws" <<'SH'
#!/bin/sh
case "$*" in
  "lightsail get-instance-access-details --instance-name katana-box "*) cat /test/access.json ;;
  "ssm get-parameter --name /katana/DB_URL "*) echo 'postgres://postgres:pw@db.test:5432/postgres?sslmode=disable' ;;
  "ssm get-parameter --name /katana/RESEND_API_KEY "*) echo none ;;
  "ssm get-parameter --name /katana/METRICS_TOKEN "*) cat /test/prom/metrics-token ;;
  *) echo "unexpected: aws $*" >&2; exit 1 ;;
esac
SH
chmod +x "$TMP/bin/aws"
docker run -d --name $ID-runner --network $ID -v "$TMP:/test:ro" -e PATH=/test/bin:/usr/sbin:/usr/bin:/sbin:/bin alpine:3.24 sleep infinity >/dev/null
docker exec $ID-runner apk add -q bash openssh-client python3 curl
deploy() { docker exec $ID-runner /test/repo/infra/box/deploy.sh "$1"; }
running() { docker exec $ID docker ps --filter name=server --format '{{.Image}}' | sed 's/.*://' | sort | uniq -c | awk '{print $1, substr($2, 1, 7)}'; }

step "deploying before the box has its secrets"
! deploy $GOOD1 || { echo "should have failed"; exit 1; }
deploy --secrets

step "first deploy"
deploy $GOOD1
docker exec $ID-runner sh -euc '
  curl -sk https://pebble.test:15000/roots/0 > /root.pem
  for i in $(seq 60); do curl -sf --cacert /root.pem https://api.katanaid.com/health >/dev/null && break; sleep 1; done
  curl -sf -o /dev/null -w "https, certificate checked: %{http_code}\n" --cacert /root.pem https://api.katanaid.com/health
  curl -s -o /dev/null -w "http: %{http_code} to %{redirect_url}\n" http://api.katanaid.com/health
  ! curl -sk https://'"$IP"'/health || exit 1
  ! curl -s http://'"$IP"':8080/health || exit 1
  echo "by IP address: nothing"
  curl -sN -m 2 --cacert /root.pem https://api.katanaid.com/v1/revocations | grep -q "event: ready"
  echo "revocation feed: open"'
! docker exec $ID sh -c 'cd /opt/katana && docker compose logs lb 2>&1' | grep 'open file resource limit' || { echo "nginx may open too few files" >&2; exit 1; }

step "metrics, for those with the token"
docker exec $ID-runner sh -euc '
  code() { curl -s -o /dev/null -w "%{http_code}" --cacert /root.pem "$@"; }
  at=https://api.katanaid.com/internal/metrics token=$(cat /test/prom/metrics-token)
  for who in server1 server2 server3 host; do
    [ "$(code -H "Authorization: Bearer $token" $at/$who)" = 200 ]
    [ "$(code $at/$who) $(code -H "Authorization: Bearer x$token" $at/$who) $(code -H "Authorization: Bearer" $at/$who)" = "404 404 404" ]
  done
  [ "$(code -H "Authorization: Bearer $token" $at/redis) $(code https://api.katanaid.com/metrics)" = "404 404" ]
  echo "with the token: 200, without: 404"'
docker cp -q $ID-runner:/root.pem "$TMP/prom/root.pem"
cp ops/prometheus/alerts.yml "$TMP/prom/"
sed 's/_interval: 30s/_interval: 2s/g' ops/ksx/prometheus.yml > "$TMP/prom/prometheus.yml"
chmod -R a+rX "$TMP/prom"
docker run -d --name $ID-prom --network $ID -v "$TMP/prom:/prom:ro" -e SSL_CERT_FILE=/prom/root.pem prom/prometheus:v3.17.0 \
  --config.file=/prom/prometheus.yml --storage.tsdb.path=/tmp/data >/dev/null
ask() { docker exec $ID-runner curl -sG "http://$ID-prom:9090/api/v1/query" --data-urlencode "query=$1" |
  python3 -c 'import json,sys; print(" ".join(sorted(r["metric"].get(sys.argv[1],"") + "=" + r["value"][1] for r in json.load(sys.stdin)["data"]["result"])))' "${2:-instance}"; }
for _ in $(seq 30); do docker exec $ID-runner curl -sf http://$ID-prom:9090/-/ready >/dev/null && break; sleep 1; done
for _ in $(seq 30); do [[ $(ask 'sum(up)') == "=4" ]] && break; sleep 1; done
ask up
[[ $(ask 'sum(up)') == "=4" ]]

step "second deploy, under load"
sql() { docker exec $ID-db psql -qtAX -U postgres -c "$1"; }
sql "INSERT INTO users (username, email) VALUES ('demo', 'demo@example.com')"
SESSION=$(sql "INSERT INTO sessions (email, expires_at) VALUES ('demo@example.com', now() + interval '1 hour') RETURNING token")
docker exec -i $ID-runner sh -euc 'cat > /token.sh; sh /token.sh > /token; test -s /token' <<SH
json() { python3 -c "import json,sys; print(json.load(sys.stdin)['\$1'])"; }
api="curl -sf --cacert /root.pem https://api.katanaid.com/v1"
secret=\$(\$api/grants -b session=$SESSION -d '{"agent_id":"scheduler-7","scopes":["events:write"],"audiences":["calendar"],"days":1}' | json secret)
\$api/token -d grant_type=urn:ietf:params:oauth:grant-type:token-exchange -d subject_token="\$secret" \
  -d subject_token_type=urn:katana:token-type:grant -d actor_token=scheduler-7 -d actor_token_type=urn:katana:token-type:agent-id \
  -d audience=calendar -d scope=events:write -d task_id=book-standup | json access_token
SH
# Checks of a token issued before the deploy, which nginx may send twice; and
# POSTs it may not, from nobody, so they are refused.
docker exec -i $ID-runner sh -c 'cat > /load.sh' <<'SH'
while [ ! -e /stop ]; do
  case $1 in
    verify) curl -s -o /dev/null -w "%{http_code}\n" --cacert /root.pem -X POST -H "Authorization: Bearer $(cat /token)" "https://api.katanaid.com/v1/verify?aud=calendar&n=[1-50]" ;;
    grants) curl -s -o /dev/null -w "%{http_code}\n" --cacert /root.pem -X POST -d '{}' "https://api.katanaid.com/v1/grants?n=[1-50]" ;;
  esac
done
SH
for i in 1 2 3; do for kind in verify grants; do docker exec -d $ID-runner sh -c "sh /load.sh $kind > /codes.$kind.$i"; done; done
sleep 3
deploy $GOOD2
running
[[ $(running) == "3 bbb"* ]]

step "a build that doesn't start, still under load"
! deploy $BAD || { echo "should have failed"; exit 1; }
running
[[ $(running) == "3 bbb"* ]]
sleep 3
docker exec $ID-runner sh -euc '
  touch /stop; sleep 2; cat /codes.verify.* > /verify; cat /codes.grants.* > /grants
  echo "checks during both, by status (want 200):"; sort /verify | uniq -c
  echo "POSTs to /v1/grants without a session (want 401, or 429 for so many):"; sort /grants | uniq -c
  [ "$(sort -u /verify)" = 200 ] && ! grep -qv -e 401 -e 429 /grants'

step "after a restart of Docker"
docker exec $ID sh -c 'pkill dockerd; sleep 3; docker ps -q 2>/dev/null; ulimit -Sn 1024; dockerd > /var/log/dockerd2.log 2>&1 &' >/dev/null
sleep 8
docker exec $ID-runner curl -sf -o /dev/null -w 'https: %{http_code}\n' --cacert /root.pem https://api.katanaid.com/health
docker exec $ID docker stats --no-stream --format '{{.Name}} {{.MemUsage}}'
echo "watched: $(ask up)"
echo "checks counted at its busiest: $(ask 'floor(max_over_time(sum(rate(katana_verifications_total[10s]))[10m:2s]))') a second"
echo "alerts: $(ask 'ALERTS{alertstate="firing"}' alertname)"
[[ $(ask 'sum(up)') == "=4" && -z $(ask 'ALERTS{alertstate="firing"}' alertname) ]]
[[ -n $(ask 'node_vmstat_oom_kill') && -n $(ask 'node_filesystem_size_bytes{mountpoint="/disk"}') && -n $(ask 'node_memory_SwapFree_bytes') ]]
[[ -z ${MEMORY:-} ]] || docker exec $ID sh -c 'cd /sys/fs/cgroup; echo "memory: $(($(cat memory.max)>>20)) MiB; swap used: $(($(cat memory.swap.current)>>20)) MiB, at most $(($(cat memory.swap.peak)>>20)); killed for memory: $(sed -n "s/^oom_kill //p" memory.events)"'
echo "All good"
