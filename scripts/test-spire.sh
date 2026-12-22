#!/usr/bin/env bash
# A grant that names a SPIFFE workload, against the real thing: SPIRE vouches
# for a process, and Katana takes its word. Whoever only has the grant's secret
# gets nothing. Needs Docker.
set -euo pipefail
cd "$(dirname "$0")/.."
ID=katana-spire SPIRE=1.17.0
TMP=$(mktemp -d)
cleanup() {
  docker rm -fv $ID-server $ID-agent $ID-katana $ID-db >/dev/null 2>&1 || true
  docker network rm $ID >/dev/null 2>&1 || true
  rm -rf "$TMP"
}
trap cleanup EXIT
cleanup; mkdir -p "$TMP"
step() { echo "== $*"; }
wait_for() { for _ in $(seq 60); do "$@" >/dev/null 2>&1 && return; sleep 1; done; echo "never worked: $*" >&2; return 1; }

step "a SPIRE server for the trust domain acme.com, which serves its public keys"
openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj /CN=spire -addext subjectAltName=DNS:spire \
  -keyout "$TMP/key.pem" -out "$TMP/cert.pem" 2>/dev/null
chmod 644 "$TMP/key.pem"
cat > "$TMP/server.conf" <<'CONF'
server {
  bind_address = "0.0.0.0"
  bind_port = "8081"
  trust_domain = "acme.com"
  data_dir = "/tmp/spire"
  default_jwt_svid_ttl = "5m"
  federation {
    bundle_endpoint {
      address = "0.0.0.0"
      port = 8443
      profile "https_web" {
        serving_cert_file { cert_file_path = "/conf/cert.pem" key_file_path = "/conf/key.pem" }
      }
    }
  }
}
plugins {
  DataStore "sql" { plugin_data { database_type = "sqlite3" connection_string = "/tmp/spire.sqlite3" } }
  NodeAttestor "join_token" { plugin_data {} }
  KeyManager "memory" { plugin_data {} }
}
CONF
docker network create $ID >/dev/null
docker run -d --name $ID-server --network $ID --network-alias spire --user 0 -v "$TMP:/conf:ro" \
  ghcr.io/spiffe/spire-server:$SPIRE -config /conf/server.conf >/dev/null
spire() { docker exec $ID-server /opt/spire/bin/spire-server "$@"; }
wait_for spire healthcheck

step "a SPIRE agent, which vouches for the processes beside it"
JOIN=$(spire token generate -spiffeID spiffe://acme.com/node | sed -n 's/^Token: //p')
spire bundle show > "$TMP/bundle.pem"
cat > "$TMP/agent.conf" <<CONF
agent {
  data_dir = "/tmp/spire"
  server_address = "spire"
  server_port = "8081"
  trust_domain = "acme.com"
  trust_bundle_path = "/conf/bundle.pem"
  join_token = "$JOIN"
  socket_path = "/tmp/spire-agent.sock"
}
plugins {
  NodeAttestor "join_token" { plugin_data {} }
  KeyManager "memory" { plugin_data {} }
  WorkloadAttestor "unix" { plugin_data {} }
}
CONF
docker run -d --name $ID-agent --network $ID --user 0 -v "$TMP:/conf:ro" ghcr.io/spiffe/spire-agent:$SPIRE -config /conf/agent.conf >/dev/null
# What a process is follows from what the agent sees of it, here its user id.
spire entry create -parentID spiffe://acme.com/node -spiffeID spiffe://acme.com/scheduler -selector unix:uid:1007 >/dev/null
spire entry create -parentID spiffe://acme.com/node -spiffeID spiffe://acme.com/mailer -selector unix:uid:1008 >/dev/null
svid() { # uid: the JWT-SVID a process with it gets, meant for Katana
  docker exec --user "$1" $ID-agent /opt/spire/bin/spire-agent api fetch jwt -audience https://katana.test \
    -socketPath /tmp/spire-agent.sock -output json | python3 -c 'import json,sys; print(json.load(sys.stdin)[0]["svids"][0]["svid"])'
}
wait_for svid 1007
wait_for svid 1008
! svid 1009 >/dev/null 2>&1 || { echo "SPIRE vouched for a stranger" >&2; exit 1; }

step "Katana, which trusts acme.com"
docker build -q -t $ID-katana server >/dev/null
docker run -d --name $ID-db --network $ID --network-alias db -e POSTGRES_HOST_AUTH_METHOD=trust postgres:17 >/dev/null
wait_for docker exec $ID-db pg_isready -h db
docker run -d --name $ID-katana --network $ID -p 127.0.0.1::8080 -v "$TMP/cert.pem:/spire.pem:ro" -e SSL_CERT_FILE=/spire.pem \
  -e DB_URL='postgres://postgres@db:5432/postgres?sslmode=disable' -e PORT=8080 -e RESEND_API_KEY=none -e ALLOWED_ORIGINS=http://localhost \
  -e ISSUER_URL=https://katana.test -e SPIFFE_BUNDLES=acme.com=https://spire:8443 $ID-katana >/dev/null
API=http://$(docker port $ID-katana 8080)
wait_for curl -sf "$API/health"
for _ in $(seq 20); do docker logs $ID-katana 2>&1 | grep '"SPIFFE bundle"' && break; sleep 1; done | cut -c1-200

sql() { docker exec $ID-db psql -qtAX -U postgres -c "$1"; }
sql "INSERT INTO users (username, email) VALUES ('demo', 'demo@example.com')"
SESSION=$(sql "INSERT INTO sessions (email, expires_at) VALUES ('demo@example.com', now() + interval '1 hour') RETURNING token")
SECRET=$(curl -sf -b "session=$SESSION" "$API/v1/grants" \
  -d '{"agent_id":"scheduler-7","scopes":["events:create"],"audiences":["calendar"],"workload":"spiffe://acme.com/scheduler"}' |
  python3 -c 'import json,sys; print(json.load(sys.stdin)["secret"])')
try() { # what, want, actor token, its type
  got=$(curl -s -o "$TMP/answer" -w '%{http_code}' "$API/v1/token" -d grant_type=urn:ietf:params:oauth:grant-type:token-exchange \
    -d subject_token="$SECRET" -d subject_token_type=urn:katana:token-type:grant -d audience=calendar -d scope=events:create \
    -d actor_token="$3" -d actor_token_type="$4")
  echo "   $1: $got $(python3 -c 'import json,sys; d=json.load(open(sys.argv[1])); print(d.get("error_description") or "a token for "+d["scope"])' "$TMP/answer")"
  [[ $got == "$2" ]] || { echo "   expected $2" >&2; exit 1; }
}
JWT=urn:ietf:params:oauth:token-type:jwt
step "a grant for spiffe://acme.com/scheduler, and who gets a token for it"
try "the scheduler" 200 "$(svid 1007)" $JWT
try "a thief with the secret" 400 scheduler-7 urn:katana:token-type:agent-id
try "the mailer, with the secret" 400 "$(svid 1008)" $JWT
echo "All good"
