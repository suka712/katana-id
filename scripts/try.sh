#!/usr/bin/env bash
# Walks one agent through the compose stack (docker compose up --build -d):
# a grant, a token, checks by a verifier with a policy, and a revocation. Then
# finds the trace of one check, from the HTTP call to its row in ClickHouse.
set -euo pipefail
cd "$(dirname "$0")/.."
API=${API:-http://localhost:8080} VERIFIER=${VERIFIER:-http://localhost:8090} JAEGER=${JAEGER:-http://localhost:16686}
json() { python3 -c "import json,sys; d=json.load(sys.stdin); print($1)"; }
sql() { docker compose exec -T postgres psql -qtAX -U katana -d katana -c "$1"; }

echo "1. Someone signs in (the session is made in the database: no email goes out)"
sql "INSERT INTO users (username, email) VALUES ('demo', 'demo@example.com') ON CONFLICT DO NOTHING" >/dev/null
SESSION=$(sql "INSERT INTO sessions (email, expires_at) VALUES ('demo@example.com', now() + interval '1 hour') RETURNING token")

echo "2. They let scheduler-7 write events on their calendar"
GRANT=$(curl -sf -b "session=$SESSION" "$API/v1/grants" -d '{"agent_id":"scheduler-7","scopes":["events:write"],"audiences":["calendar"],"days":1}')
trap 'curl -sf -o /dev/null -X DELETE -b "session=$SESSION" "$API/v1/grants/$(json "d[\"id\"]" <<<"$GRANT")"' EXIT

echo "3. The agent trades the grant for a five-minute token"
TOKEN=$(curl -sf "$API/v1/token" -d grant_type=urn:ietf:params:oauth:grant-type:token-exchange \
  -d "subject_token=$(json 'd["secret"]' <<<"$GRANT")" -d subject_token_type=urn:katana:token-type:grant \
  -d actor_token=scheduler-7 -d actor_token_type=urn:katana:token-type:agent-id \
  -d audience=calendar -d scope=events:write -d task_id=book-standup | json 'd["access_token"]')
ME=$(sql "SELECT id FROM users WHERE email = 'demo@example.com'")

check() { # action calendar
  curl -s -o /dev/null -w '%{http_code}' -X POST "$VERIFIER/v1/verify" -H "Authorization: Bearer $TOKEN" \
    -H "Katana-Action: $1" -H "Katana-Resource: {\"calendar\":\"$2\"}" ${3:+-H "traceparent: $3"}
}
expect() { # what want got
  echo "   $1: $3"
  [[ "$3" == "$2" ]] || { echo "   expected $2" >&2; exit 1; }
}
echo "4. The calendar's verifier checks it"
TRACE=$(python3 -c 'import secrets; print(secrets.token_hex(16))')
expect "create an event on their calendar" 200 "$(check events.create "$ME" "00-$TRACE-$(python3 -c 'import secrets; print(secrets.token_hex(8))')-01")"
expect "create one on someone else's" 403 "$(check events.create someone-else)"
for _ in $(seq "${CHECKS:-200}"); do check events.create "$ME" >/dev/null; done

echo "5. The agent is done, and revokes its token"
curl -sf "$API/v1/revoke" -d "token=$TOKEN"
for _ in $(seq 50); do code=$(check events.create "$ME"); [[ $code == 401 ]] && break; sleep 0.02; done
expect "the same check, now" 401 "$code"

echo "6. One check, traced from the call to the audit log"
for _ in $(seq 40); do
  SPANS=$(curl -s "$JAEGER/api/traces/$TRACE" | json '"\n".join(sorted("   %9.3f ms  %-15s %s" % ((s["startTime"]-min(x["startTime"] for x in d["data"][0]["spans"]))/1000, d["data"][0]["processes"][s["processID"]]["serviceName"], s["operationName"]) for s in d["data"][0]["spans"]))' 2>/dev/null || true)
  grep -q INSERT <<<"$SPANS" && break
  sleep 0.5
done
echo "$SPANS"
grep -q INSERT <<<"$SPANS" || { echo "   the trace is not whole" >&2; exit 1; }
echo "   $JAEGER/trace/$TRACE"
