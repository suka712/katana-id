#!/usr/bin/env bash
# headline.sh runs the headline benchmarks (bench/README.md) on AWS, on the
# reference machines the numbers are quoted for, then destroys everything.
#
#   infra/bench/headline.sh             plan: reads only; says what a run would make and cost
#   infra/bench/headline.sh run --yes   make it all, run every benchmark, copy the results, destroy it all
#   infra/bench/headline.sh destroy     destroy whatever a run left behind, found by its tags
#
# A run makes, all tagged Project=katana-bench and Run=<run id>:
#   - three instances of $KATANA_BENCH_TYPE (default c7g.2xlarge, 8 vCPU) in
#     one cluster placement group: "server" runs the code under test, "load"
#     the load generator, "clickhouse" the audit store
#   - a security group: SSH from this machine's public address only, and any
#     traffic between the three
#   - a key pair for this run; the private key stays in a temp directory
#     that is deleted on exit
#
# Nothing is left billing: each instance powers itself off after
# $KATANA_BENCH_MAX_MINUTES (default 150) whatever happens to this script,
# and powering off terminates it. On exit, success or not, the script
# terminates the instances, deletes the rest and checks that nothing is left.
#
# The instances build and run the commit checked out here (the tree must be
# clean), with Go at the version server/go.mod asks for. Results are labelled
# "headline" and record the instance type, region and on-demand price, from
# which `katana-bench report` works out the cost per billion checks.
set -euo pipefail

REGION="${AWS_REGION:-ap-southeast-1}"
TYPE="${KATANA_BENCH_TYPE:-c7g.2xlarge}"
MAX_MINUTES="${KATANA_BENCH_MAX_MINUTES:-150}"
TYPICAL_MINUTES=75
VERIFY_RATE="${KATANA_BENCH_VERIFY_RATE:-150000}" # the headline targets
ISSUE_RATE="${KATANA_BENCH_ISSUE_RATE:-20000}"
AUDIT_RATE="${KATANA_BENCH_AUDIT_RATE:-500000}"
LONG="${KATANA_BENCH_LONG:-10m}" # the long runs: verify over HTTP and audit ingest
ROLES=(server load clickhouse)
TAG=katana-bench

ROOT="$(git -C "$(dirname "$0")" rev-parse --show-toplevel)"
say() { printf '%s\n' "$*" >&2; }
die() { say "headline: $*"; exit 1; }
aws_() { aws --region "$REGION" "$@"; }
text() { aws_ "$@" --output text; }

# ---- plan: read-only checks and the bill ---------------------------------

# price is the on-demand Linux price of an instance type here, in USD an hour.
price() {
  if [ -n "${KATANA_BENCH_PRICE_HOUR:-}" ]; then echo "$KATANA_BENCH_PRICE_HOUR"; return; fi
  aws pricing get-products --region us-east-1 --service-code AmazonEC2 --output json --filters \
    "Type=TERM_MATCH,Field=instanceType,Value=$1" "Type=TERM_MATCH,Field=regionCode,Value=$REGION" \
    "Type=TERM_MATCH,Field=operatingSystem,Value=Linux" "Type=TERM_MATCH,Field=tenancy,Value=Shared" \
    "Type=TERM_MATCH,Field=preInstalledSw,Value=NA" "Type=TERM_MATCH,Field=capacitystatus,Value=Used" \
    "Type=TERM_MATCH,Field=licenseModel,Value=No License required" |
  python3 -c '
import json, sys
for item in json.load(sys.stdin)["PriceList"]:
    for term in json.loads(item)["terms"]["OnDemand"].values():
        for d in term["priceDimensions"].values():
            usd = float(d["pricePerUnit"]["USD"])
            if usd > 0:
                print(usd); sys.exit(0)
sys.exit(1)' || die "no on-demand price for $TYPE in $REGION from the Pricing API: set KATANA_BENCH_PRICE_HOUR"
}

plan() {
  for tool in aws ssh scp git go python3 curl ssh-keygen; do
    command -v "$tool" >/dev/null || die "needs $tool"
  done
  ACCOUNT="$(text sts get-caller-identity --query Account 2>/dev/null)" || die "not signed in to AWS: run aws login"
  ARCH="$(text ec2 describe-instance-types --instance-types "$TYPE" --query 'InstanceTypes[0].ProcessorInfo.SupportedArchitectures[0]')"
  VCPUS="$(text ec2 describe-instance-types --instance-types "$TYPE" --query 'InstanceTypes[0].VCpuInfo.DefaultVCpus')"
  case "$ARCH" in arm64) GOARCH=arm64 ;; x86_64) GOARCH=amd64 ;; *) die "unexpected architecture $ARCH" ;; esac
  AMI="$(text ssm get-parameter --name "/aws/service/ami-amazon-linux-latest/al2023-ami-kernel-default-$ARCH" --query Parameter.Value)"
  AZ="$(text ec2 describe-instance-type-offerings --location-type availability-zone \
    --filters "Name=instance-type,Values=$TYPE" --query 'InstanceTypeOfferings[0].Location')"
  [ "$AZ" != None ] || die "$TYPE isn't offered in $REGION"
  QUOTA="$(text service-quotas get-service-quota --service-code ec2 --quota-code L-1216C47A --query 'Quota.Value' 2>/dev/null || echo unknown)"
  PRICE="$(price "$TYPE")"
  GOVERSION="$(cd "$ROOT/server" && go env GOVERSION)"
  NEED=$((VCPUS * ${#ROLES[@]}))
  cost() { python3 -c "print('%.2f' % ($PRICE * ${#ROLES[@]} * $1 / 60))"; }
  say "Account $ACCOUNT, $REGION ($AZ)"
  say "Would make ${#ROLES[@]} x $TYPE ($VCPUS vCPU $ARCH, \$$PRICE an hour each) in one cluster placement group: ${ROLES[*]}"
  say "  vCPU quota for on-demand standard instances: $QUOTA; a run needs $NEED"
  say "  about \$$(cost $TYPICAL_MINUTES) for a typical run ($TYPICAL_MINUTES min), \$$(cost "$MAX_MINUTES") at most: each instance powers off after $MAX_MINUTES min"
  say "  plus disks (3 x 100 GB gp3 at 500 MB/s) and 3 public addresses: about \$0.15 an hour; traffic stays inside the zone"
  say "Benchmarks: micro (cached and cold checks, signing), policy against OPA, revocation reach to 50 verifiers,"
  say "  verify over HTTP at $VERIFY_RATE/s for $LONG, token issue at $ISSUE_RATE/s, audit ingest at $AUDIT_RATE/s for $LONG"
  say "Code: $(git -C "$ROOT" rev-parse --short=12 HEAD) built with $GOVERSION on $AMI"
  if [ "$QUOTA" != unknown ] && ! python3 -c "import sys; sys.exit(0 if float('$QUOTA') >= $NEED else 1)"; then
    die "the vCPU quota ($QUOTA) is under $NEED: ask AWS for more in Service Quotas, or set KATANA_BENCH_TYPE to a smaller type"
  fi
}

# ---- run -------------------------------------------------------------------

# Per-role values live in ID_<role>, PUB_<role> and PRIV_<role> (macOS's bash
# 3.2 has no associative arrays): set with set_, read with val.
set_() { printf -v "$1_$2" '%s' "$3"; }
val() { local v="$1_$2"; printf '%s' "${!v}"; }

SSH_OPTS=()
ssh_() { local role=$1; shift; ssh "${SSH_OPTS[@]}" -o ConnectTimeout=10 -o ServerAliveInterval=20 -o ServerAliveCountMax=6 \
  "ec2-user@$(val PUB "$role")" "$@"; }
# on runs a script, read from stdin, on one instance, in the checkout, with
# the run's settings.
on() { { printf 'set -euo pipefail\n[ -f ~/bench.env ] && . ~/bench.env\n'; cat; } | ssh_ "$1" 'bash -s'; }
# put and get copy files; remote paths are relative to the home directory.
put() { scp -q -r "${SSH_OPTS[@]}" "$2" "ec2-user@$(val PUB "$1"):$3"; }
get() { scp -q "${SSH_OPTS[@]}" "ec2-user@$(val PUB "$1"):$2" "$3"; }

FAILED=()
# step runs one benchmark; a failure is reported at the end, and the rest go on.
step() {
  local name=$1; shift
  say ""; say "== $name ($(date -u +%H:%M:%S) UTC)"
  if "$@" 2>&1 | tee -a "$LOGS/$name.log" >&2; then :; else FAILED+=("$name"); say "!! $name failed: $LOGS/$name.log"; fi
}

run() {
  [ "${1:-}" = --yes ] || die "a run makes instances that cost money: run it as '$0 run --yes' (see '$0' for the bill)"
  [ -z "$(git -C "$ROOT" status --porcelain --untracked-files=no)" ] || die "commit first: the instances build HEAD, and results record that commit"
  plan
  RUN="katana-bench-$(date -u +%Y%m%dT%H%MZ)"
  WORK="$(mktemp -d)"
  LOGS="${TMPDIR:-/tmp}/$RUN"
  mkdir -p "$LOGS"
  trap 'destroy "$RUN" || true; rm -rf "$WORK"' EXIT
  trap 'exit 130' INT TERM
  say ""; say "Run $RUN; logs in $LOGS"

  local tags="{Key=Project,Value=$TAG},{Key=Run,Value=$RUN}"
  ssh-keygen -q -t ed25519 -N '' -C "$RUN" -f "$WORK/key"
  SSH_OPTS=(-i "$WORK/key" -o "UserKnownHostsFile=$WORK/known_hosts" -o StrictHostKeyChecking=accept-new -o LogLevel=ERROR)
  aws_ ec2 import-key-pair --key-name "$RUN" --public-key-material "fileb://$WORK/key.pub" \
    --tag-specifications "ResourceType=key-pair,Tags=[$tags]" >/dev/null
  local vpc subnet sg myip
  vpc="$(text ec2 describe-vpcs --filters Name=is-default,Values=true --query 'Vpcs[0].VpcId')"
  [ "$vpc" != None ] || die "no default VPC in $REGION"
  subnet="$(text ec2 describe-subnets --filters "Name=vpc-id,Values=$vpc" "Name=availability-zone,Values=$AZ" \
    Name=default-for-az,Values=true --query 'Subnets[0].SubnetId')"
  [ "$subnet" != None ] || die "no default subnet in $AZ"
  sg="$(text ec2 create-security-group --group-name "$RUN" --description "katana bench $RUN" --vpc-id "$vpc" \
    --tag-specifications "ResourceType=security-group,Tags=[$tags]" --query GroupId)"
  myip="$(curl -fsS https://checkip.amazonaws.com)"
  aws_ ec2 authorize-security-group-ingress --group-id "$sg" --protocol tcp --port 22 --cidr "$myip/32" >/dev/null
  aws_ ec2 authorize-security-group-ingress --group-id "$sg" --ip-permissions "IpProtocol=-1,UserIdGroupPairs=[{GroupId=$sg}]" >/dev/null
  aws_ ec2 create-placement-group --group-name "$RUN" --strategy cluster \
    --tag-specifications "ResourceType=placement-group,Tags=[$tags]" >/dev/null

  printf '#!/bin/bash\nsystemd-run --on-active=%sm /usr/sbin/poweroff\nshutdown -P +%s "katana bench: time is up"\n' \
    "$MAX_MINUTES" "$MAX_MINUTES" > "$WORK/user-data"
  local ids
  ids="$(text ec2 run-instances --count ${#ROLES[@]} --image-id "$AMI" --instance-type "$TYPE" --key-name "$RUN" \
    --network-interfaces "DeviceIndex=0,SubnetId=$subnet,Groups=$sg,AssociatePublicIpAddress=true" --placement "GroupName=$RUN" \
    --instance-initiated-shutdown-behavior terminate --user-data "file://$WORK/user-data" \
    --metadata-options HttpTokens=required \
    --block-device-mappings 'DeviceName=/dev/xvda,Ebs={VolumeSize=100,VolumeType=gp3,Throughput=500,DeleteOnTermination=true}' \
    --tag-specifications "ResourceType=instance,Tags=[$tags]" "ResourceType=volume,Tags=[$tags]" \
    --query 'Instances[].InstanceId')"
  local idlist i=0
  read -r -a idlist <<< "$ids"
  for role in "${ROLES[@]}"; do
    set_ ID "$role" "${idlist[$i]}"; i=$((i + 1))
    aws_ ec2 create-tags --resources "$(val ID "$role")" --tags "Key=Role,Value=$role" "Key=Name,Value=$RUN-$role"
  done
  say "Instances: $(for r in "${ROLES[@]}"; do printf '%s=%s ' "$r" "$(val ID "$r")"; done)"
  aws_ ec2 wait instance-running --instance-ids "${idlist[@]}"
  for role in "${ROLES[@]}"; do
    set_ PUB "$role" "$(text ec2 describe-instances --instance-ids "$(val ID "$role")" --query 'Reservations[0].Instances[0].PublicIpAddress')"
    set_ PRIV "$role" "$(text ec2 describe-instances --instance-ids "$(val ID "$role")" --query 'Reservations[0].Instances[0].PrivateIpAddress')"
  done
  for role in "${ROLES[@]}"; do
    for _ in $(seq 60); do ssh_ "$role" true 2>/dev/null && break; sleep 5; done
    ssh_ "$role" true || die "no SSH to $role"
  done

  # Every instance: Go, Docker, the commit, the binaries, network limits raised.
  local sha
  sha="$(git -C "$ROOT" rev-parse HEAD)"
  git -C "$ROOT" bundle create "$WORK/repo.bundle" HEAD 2>/dev/null
  (cd "$ROOT/server" && go run ./cmd/katana-bench keys -dir "$WORK/keys" >/dev/null)
  local pids=()
  for role in "${ROLES[@]}"; do
    put "$role" "$WORK/repo.bundle" repo.bundle
    put "$role" "$WORK/keys" keys
    on "$role" > "$LOGS/setup-$role.log" 2>&1 <<EOF &
sudo dnf install -y -q git docker tar >/dev/null
sudo systemctl start docker
curl -fsSL "https://go.dev/dl/$GOVERSION.linux-$GOARCH.tar.gz" | sudo tar -C /usr/local -xz
cat > ~/bench.env <<'ENV'
export PATH=/usr/local/go/bin:\$PATH
export KATANA_BENCH_INSTANCE=$TYPE KATANA_BENCH_REGION=$REGION KATANA_BENCH_PRICE_HOUR=$PRICE
ulimit -n 65536
cd ~/katana-id/server
ENV
git clone -q ~/repo.bundle ~/katana-id && git -C ~/katana-id checkout -q --detach $sha
export PATH=/usr/local/go/bin:\$PATH
cd ~/katana-id/server && go build -o ~/kb/ ./cmd/server ./cmd/katana-bench ./cmd/katana-verifier
(cd ~/katana-id/bench/policy && go build -o /dev/null .)
sudo sysctl -q -w net.core.somaxconn=65535 net.ipv4.tcp_max_syn_backlog=65535 \
  net.ipv4.ip_local_port_range="1024 65535" net.ipv4.tcp_tw_reuse=1
touch ~/started
EOF
    pids+=($!)
  done
  for p in "${pids[@]}"; do wait "$p" || die "setup failed: see $LOGS/setup-*.log"; done
  say "Set up: $(git -C "$ROOT" rev-parse --short=12 HEAD) built with $GOVERSION on all three"

  local S C note
  S="$(val PRIV server)" C="$(val PRIV clickhouse)" note="reference machines: $TYPE x3 in one cluster placement group, $AZ"
  step micro on server <<EOF
~/kb/katana-bench micro -label headline
EOF
  step policy on server <<EOF
cd ../bench/policy && go run . -label headline -note "$note"
EOF
  step revocation on server <<EOF
~/kb/katana-bench revoke -verifiers 50 -revocations 1000 -rate 100 -label headline -note "$note; the 50 verifiers and NATS on the server instance"
EOF

  # Verify over HTTP: katana-verifier on the server, the load generator on its own instance.
  on server <<'EOF'
nohup ~/kb/katana-verifier -addr :8090 -issuer https://bench.katana.local -jwks ~/keys/jwks.json -audience bench \
  > ~/verifier.log 2>&1 < /dev/null & echo $! > ~/verifier.pid
EOF
  wait_http load "http://$S:8090/health" 200
  for rate in 50000 100000 200000; do
    step "verify-$rate" on load <<EOF
~/kb/katana-bench http -keys ~/keys -url http://$S:8090/v1/verify -rate $rate -duration 1m -label headline -note "$note; a step up to the long run"
EOF
  done
  step verify on load <<EOF
~/kb/katana-bench http -keys ~/keys -url http://$S:8090/v1/verify -rate $VERIFY_RATE -duration $LONG -label headline -note "$note"
EOF
  # shellcheck disable=SC2016 # expanded on the instance
  on server <<<'kill "$(cat ~/verifier.pid)"' || true

  # Token issue: the API server and Postgres on the server, the load generator on its own.
  on server <<'EOF'
sudo docker run -d -q --name pg --network host -e POSTGRES_HOST_AUTH_METHOD=trust postgres:17 >/dev/null
for _ in $(seq 60); do sudo docker exec pg pg_isready -q && break; sleep 1; done
DB_URL='postgres://postgres@127.0.0.1:5432/postgres?sslmode=disable' PORT=18080 TRUSTED_PROXIES=1 RESEND_API_KEY=unused \
  ALLOWED_ORIGINS=http://localhost ISSUER_URL=https://bench.katana.local \
  nohup ~/kb/server > ~/server.log 2>&1 < /dev/null & echo $! > ~/server.pid
EOF
  wait_http load "http://$S:18080/health" 200
  local db="postgres://postgres@$S:5432/postgres?sslmode=disable"
  step issue on load <<EOF
~/kb/katana-bench issue -db '$db' -url http://$S:18080/v1/token -grants 5000 -rate $ISSUE_RATE -duration 5m -label headline -note "$note; Postgres 17 in Docker on the server instance"
EOF
  step "issue-$((ISSUE_RATE * 2))" on load <<EOF
~/kb/katana-bench issue -db '$db' -url http://$S:18080/v1/token -grants 5000 -rate $((ISSUE_RATE * 2)) -duration 1m -label headline -note "$note; Postgres 17 in Docker on the server instance; looking for the ceiling"
EOF
  # shellcheck disable=SC2016 # expanded on the instance
  on server <<<'kill "$(cat ~/server.pid)"; sudo docker rm -f pg >/dev/null' || true

  # Audit ingest: ClickHouse on its own instance; emitters, NATS and the ingester on the server.
  local chpw
  chpw="$(python3 -c 'import secrets; print(secrets.token_hex(16))')"
  on clickhouse <<EOF
sudo docker run -d -q --name ch --network host --ulimit nofile=262144:262144 -e CLICKHOUSE_USER=katana \
  -e CLICKHOUSE_PASSWORD=$chpw -e CLICKHOUSE_DB=katana_bench clickhouse/clickhouse-server:26.11 >/dev/null
for _ in \$(seq 60); do curl -fs http://localhost:8123/ping >/dev/null && break; sleep 1; done
EOF
  wait_http server "http://$C:8123/ping" 200
  # The password goes in the environment, not the command line a result records.
  step audit on server <<EOF
KATANA_BENCH_CLICKHOUSE='http://katana:$chpw@$C:8123/katana_bench' ~/kb/katana-bench audit -rate $AUDIT_RATE -duration $LONG \
  -clickhouse-where "its own $TYPE in the placement group" -label headline -note "$note"
EOF
  step audit-drain on server <<EOF
KATANA_BENCH_CLICKHOUSE='http://katana:$chpw@$C:8123/katana_bench' ~/kb/katana-bench audit -rate $AUDIT_RATE -duration 30s -ingest-after \
  -clickhouse-where "its own $TYPE in the placement group" -label headline -note "$note"
EOF

  # The results, into this checkout.
  local n=0
  for role in server load; do
    for f in $(ssh_ "$role" 'find ~/katana-id/bench/results -name "*.json" -newer ~/started'); do
      get "$role" "$f" "$ROOT/bench/results/" && n=$((n + 1))
    done
  done
  say ""; say "$n result files in bench/results; rebuild the table with: (cd server && go run ./cmd/katana-bench report)"
  if [ ${#FAILED[@]} -gt 0 ]; then say "Failed: ${FAILED[*]} (logs in $LOGS)"; exit 1; fi
}

# wait_http waits, from one instance, until a URL answers with this status.
wait_http() {
  ssh_ "$1" "for _ in \$(seq 120); do [ \"\$(curl -s -o /dev/null -w '%{http_code}' $2)\" = $3 ] && exit 0; sleep 1; done; exit 1" ||
    die "$2 never answered $3"
}

# ---- destroy ---------------------------------------------------------------

# destroy removes everything tagged with this run (or every run), and says
# whether anything is left.
destroy() {
  local run="${1:-}" filter
  if [ -n "$run" ]; then filter="Name=tag:Run,Values=$run"; else filter="Name=tag:Project,Values=$TAG"; fi
  say ""; say "Destroying ${run:-every katana-bench run}"
  local ids
  ids="$(text ec2 describe-instances --filters "$filter" Name=instance-state-name,Values=pending,running,stopping,stopped,shutting-down \
    --query 'Reservations[].Instances[].InstanceId')"
  if [ -n "$ids" ]; then
    # shellcheck disable=SC2086
    aws_ ec2 terminate-instances --instance-ids $ids >/dev/null
    # shellcheck disable=SC2086
    aws_ ec2 wait instance-terminated --instance-ids $ids
  fi
  for sg in $(text ec2 describe-security-groups --filters "$filter" --query 'SecurityGroups[].GroupId'); do
    aws_ ec2 delete-security-group --group-id "$sg"
  done
  for pg in $(text ec2 describe-placement-groups --filters "$filter" --query 'PlacementGroups[].GroupName'); do
    aws_ ec2 delete-placement-group --group-name "$pg"
  done
  for kp in $(text ec2 describe-key-pairs --filters "$filter" --query 'KeyPairs[].KeyName'); do
    aws_ ec2 delete-key-pair --key-name "$kp"
  done
  local left
  left="$(text ec2 describe-instances --filters "$filter" Name=instance-state-name,Values=pending,running,stopping,stopped,shutting-down \
    --query 'length(Reservations[].Instances[])') $(text ec2 describe-volumes --filters "$filter" \
    Name=status,Values=creating,available,in-use,error --query 'length(Volumes)')"
  if [ "$left" = "0 0" ]; then say "Nothing left."; else say "STILL THERE (instances, volumes): $left. Rerun '$0 destroy'."; return 1; fi
}

case "${1:-plan}" in
  plan) plan ;;
  run) shift; run "$@" ;;
  destroy) shift; destroy "${1:-}" ;;
  *) die "usage: $0 [plan | run --yes | destroy [run id]]" ;;
esac
