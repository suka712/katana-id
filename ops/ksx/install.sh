#!/usr/bin/env bash
# Sets up ksx, a home server, to watch the live API: Prometheus and Alertmanager
# as services of their own, and a dashboard in the Grafana that is there already.
# Run it again after changing anything here, in ops/prometheus or the dashboard.
#
#   ops/ksx/install.sh <who gets the alerts> [ssh host, default ksx]
#
# Needs an AWS login: METRICS_TOKEN and RESEND_API_KEY come from SSM.
set -euo pipefail
cd "$(dirname "$0")/../.."
[[ ${1:-} == *@*.* ]] || { sed -n '2,9s/^# \{0,1\}//p' "$0" >&2; exit 2; }
HOST=${2:-ksx}
export AWS_REGION="${AWS_REGION:-ap-southeast-1}"
TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT
umask 077
secret() { aws ssm get-parameter --name "/katana/$1" --with-decryption --query Parameter.Value --output text; }
secret METRICS_TOKEN > "$TMP/metrics-token"
secret RESEND_API_KEY > "$TMP/resend-key"
python3 - "$1" ops/ksx/alertmanager.yml > "$TMP/alertmanager.yml" <<'PY'
import sys
print(open(sys.argv[2]).read().replace("ALERT_EMAIL", sys.argv[1]), end="")
PY
cp ops/ksx/{prometheus.yml,katana-prometheus.service,katana-alertmanager.service,grafana-datasource.yaml,setup.sh} \
  ops/prometheus/alerts.yml "$TMP/"
# Others share that Grafana, so the data source has a name of its own there.
sed 's/"uid": "prometheus"/"uid": "katana-prometheus"/' ops/grafana/dashboards/katana.json > "$TMP/katana.json"
COPYFILE_DISABLE=1 tar -C "$TMP" -cf - . |
  ssh "$HOST" 'set -e; umask 077; new=$(mktemp -d); trap "rm -rf $new" EXIT; tar -C "$new" -xf -; bash "$new/setup.sh" "$new"'
