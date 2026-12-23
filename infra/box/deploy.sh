#!/usr/bin/env bash
# Deploys a commit of main to the box, or rolls back to an older one. Needs an
# AWS login (`aws login`); GitLab's `deploy` job runs it too.
#
#   infra/box/deploy.sh <full commit SHA>
#   infra/box/deploy.sh --secrets     copies DB_URL, RESEND_API_KEY and
#                                     METRICS_TOKEN from SSM to the box; before
#                                     the first deploy, and when one changes
set -euo pipefail
cd "$(dirname "$0")"
export AWS_REGION="${AWS_REGION:-ap-southeast-1}"
BOX="${BOX:-katana-box}"
[[ ${1:-} == --secrets || ${1:-} =~ ^[0-9a-f]{40}$ ]] || { sed -n '2,9s/^# \{0,1\}//p' "$0" >&2; exit 2; }

# Lightsail hands out an SSH key that works for a few minutes, and the box's own
# keys, so there is no key to keep and nothing to trust on first use.
TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT
aws lightsail get-instance-access-details --instance-name "$BOX" --protocol ssh --output json > "$TMP/access.json"
TARGET=$(python3 - "$TMP" <<'PY'
import json, os, sys
tmp = sys.argv[1]
d = json.load(open(tmp + "/access.json"))["accessDetails"]
if not d.get("hostKeys"):
    sys.exit("Lightsail doesn't know the box's SSH keys yet. Is it new? Try again in a minute.")
def put(name, text):
    with open(os.open(f"{tmp}/{name}", os.O_WRONLY | os.O_CREAT, 0o600), "w") as f:
        f.write(text.rstrip("\n") + "\n")
put("key", d["privateKey"])
put("key-cert.pub", d["certKey"])
put("known_hosts", "\n".join(f'{d["ipAddress"]} {k["algorithm"]} {k["publicKey"]}' for k in d["hostKeys"]))
print(f'{d["username"]}@{d["ipAddress"]}')
PY
)
rm "$TMP/access.json"
box() {
  ssh -F /dev/null -i "$TMP/key" -o CertificateFile="$TMP/key-cert.pub" -o IdentitiesOnly=yes -o BatchMode=yes \
    -o UserKnownHostsFile="$TMP/known_hosts" -o StrictHostKeyChecking=yes -o ConnectTimeout=10 -o ServerAliveInterval=15 \
    "$TARGET" "$@"
}
box 'sudo test -e /etc/katana/ready' || { echo "The box isn't set up yet: a new one takes a few minutes. Its log: /var/log/cloud-init-output.log" >&2; exit 1; }

if [[ $1 == --secrets ]]; then
  for name in DB_URL RESEND_API_KEY; do
    value=$(aws ssm get-parameter --name "/katana/$name" --with-decryption --query Parameter.Value --output text)
    [[ -n $value && $value != *\'* ]] || { echo "$name is empty or has a ' in it" >&2; exit 1; }
    printf "%s='%s'\n" "$name" "$value"
  done > "$TMP/given.env"
  # In a file of its own: nginx needs it, the replicas don't.
  aws ssm get-parameter --name /katana/METRICS_TOKEN --with-decryption --query Parameter.Value --output text > "$TMP/metrics-token"
  box 'sudo install -m 600 /dev/stdin /etc/katana/given.env' < "$TMP/given.env"
  box 'sudo install -m 600 /dev/stdin /etc/katana/metrics-token' < "$TMP/metrics-token"
  echo "The box has them. They take effect with the next deploy."
  exit
fi

box 'sudo test -e /etc/katana/given.env' || { echo "Run infra/box/deploy.sh --secrets first" >&2; exit 1; }
mkdir -p "$TMP/katana/nginx"
cp compose.yaml roll.sh "$TMP/katana/"
cp nginx.conf ../../ops/nginx/locations.conf "$TMP/katana/nginx/"
COPYFILE_DISABLE=1 tar -C "$TMP/katana" -cf - . | box 'sudo tar -C /opt/katana --no-same-owner -xf -'
box "sudo bash /opt/katana/roll.sh $1"
echo "Deployed $1"
