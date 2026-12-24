#!/usr/bin/env bash
# The half of install.sh that runs on ksx, as an ordinary user. Nothing changes
# until the new configuration has passed its checks.
set -euo pipefail
NEW=$1 HERE=~/.local/share/katana-monitoring GRAFANA=~/.local/share/retsu-monitoring

for service in katana-prometheus:9092 katana-alertmanager:9094; do
  if [[ -n $(ss -Hltn "sport = :${service#*:}") ]] && ! systemctl --user is-active -q "${service%:*}"; then
    echo "Another program has port ${service#*:}. Nothing was changed." >&2
    exit 1
  fi
done

mkdir -p $HERE/{bin,dashboards,prometheus-data,alertmanager-data} ~/.config/systemd/user

fetch() { # name, version, checksum, programs
  [[ -e $HERE/bin/.$1-$2 ]] && return
  curl -fsSL -o "$NEW/$1.tgz" "https://github.com/prometheus/$1/releases/download/v$2/$1-$2.linux-amd64.tar.gz"
  echo "$3  $NEW/$1.tgz" | sha256sum -c --quiet
  mkdir "$NEW/$1" && tar -xzf "$NEW/$1.tgz" -C "$NEW/$1" --strip-components 1
  for program in $4; do install -m 700 "$NEW/$1/$program" $HERE/bin/; done
  touch "$HERE/bin/.$1-$2"
}
fetch prometheus 3.17.0 9a73a05033c76ccec9dba2285eabdd897d347186908fa79417356f915fdb9427 "prometheus promtool"
fetch alertmanager 0.35.1 626bb9ae4486e14044705a6d6a0394f2ad8e3bf40df918f18f15b3d3775aa069 "alertmanager amtool"
$HERE/bin/promtool check config "$NEW/prometheus.yml" > "$NEW/check" 2>&1 || { cat "$NEW/check" >&2; exit 1; }
$HERE/bin/amtool check-config "$NEW/alertmanager.yml" > "$NEW/check" 2>&1 || { cat "$NEW/check" >&2; exit 1; }

install -m 600 "$NEW"/{prometheus.yml,alerts.yml,alertmanager.yml,metrics-token,resend-key} $HERE/
install -m 600 "$NEW/katana.json" $HERE/dashboards/ # Grafana looks for changes by itself
install -m 600 "$NEW"/katana-*.service ~/.config/systemd/user/
systemctl --user daemon-reload
systemctl --user enable -q katana-prometheus katana-alertmanager
systemctl --user restart katana-prometheus katana-alertmanager

# Two files beside those of the Grafana that is here; it reads them when it starts.
if [[ -d $GRAFANA/provisioning ]]; then
  echo "{apiVersion: 1, providers: [{name: katana, type: file, options: {path: $HERE/dashboards}}]}" > "$NEW/dashboards.yaml"
  if ! cmp -s "$NEW/dashboards.yaml" $GRAFANA/provisioning/dashboards/katana.yaml ||
     ! cmp -s "$NEW/grafana-datasource.yaml" $GRAFANA/provisioning/datasources/katana.yaml; then
    install -m 600 "$NEW/dashboards.yaml" $GRAFANA/provisioning/dashboards/katana.yaml
    install -m 600 "$NEW/grafana-datasource.yaml" $GRAFANA/provisioning/datasources/katana.yaml
    systemctl --user restart retsu-grafana
    echo "Grafana restarted, with Katana's dashboard"
  fi
else
  echo "No Grafana at $GRAFANA: no dashboard" >&2
fi

up() { curl -s 'http://127.0.0.1:9092/api/v1/query?query=sum(up)' | grep -o '"[0-9]*"\]' | tr -dc 0-9; }
for _ in $(seq 60); do [[ $(up) == 4 ]] && echo "Watching all four: three replicas and the server itself" && exit; sleep 2; done
echo "Prometheus runs, but after two minutes sees only $(up) of 4" >&2
exit 1
