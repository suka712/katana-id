#!/usr/bin/env bash
# Deploys a server image to the Lightsail container service.
# Usage: infra/deploy.sh [commit-sha]   (default: origin/main)
# GitLab CI runs it on every merge to main (the deploy job); run it by hand to redeploy or roll back.
# Secrets come from SSM Parameter Store. See infra/README.md for the one-time setup.
set -euo pipefail

export AWS_REGION="${AWS_REGION:-ap-southeast-1}"
SERVICE="${SERVICE:-katana-api}"
# A full SHA needs no git: the CI image has none.
if [[ "${1:-}" =~ ^[0-9a-f]{40}$ ]]; then
  SHA="$1"
else
  SHA="$(git rev-parse "${1:-origin/main}")"
fi
IMAGE="registry.gitlab.com/nauri/katana-id/server:$SHA"

secret() {
  aws ssm get-parameter --name "/katana/$1" --with-decryption --query Parameter.Value --output text
}
DB_URL="$(secret DB_URL)"
RESEND_API_KEY="$(secret RESEND_API_KEY)"
export SERVICE IMAGE DB_URL RESEND_API_KEY
export ALLOWED_ORIGINS="${ALLOWED_ORIGINS:-https://katanaid.com,https://www.katanaid.com}"
export TRUSTED_PROXIES="${TRUSTED_PROXIES:-1}"

echo "Deploying $IMAGE to $SERVICE ($AWS_REGION)"
# A private file keeps secrets out of the process list (the AWS CLI can't read JSON from a pipe).
# --query keeps them out of the output.
INPUT="$(mktemp)"
trap 'rm -f "$INPUT"' EXIT
python3 -c '
import json, os
env = {k: os.environ[k] for k in ("DB_URL", "RESEND_API_KEY", "ALLOWED_ORIGINS", "TRUSTED_PROXIES")}
env["PORT"] = "8080"
print(json.dumps({
    "serviceName": os.environ["SERVICE"],
    "containers": {"server": {"image": os.environ["IMAGE"], "environment": env, "ports": {"8080": "HTTP"}}},
    "publicEndpoint": {"containerName": "server", "containerPort": 8080, "healthCheck": {"path": "/health"}},
}))' > "$INPUT"
VERSION="$(aws lightsail create-container-service-deployment --cli-input-json "file://$INPUT" \
  --query containerService.nextDeployment.version --output text)"
rm -f "$INPUT"

echo "Deployment $VERSION started"
for _ in $(seq 60); do
  STATE="$(aws lightsail get-container-service-deployments --service-name "$SERVICE" \
    --query "deployments[?version==\`$VERSION\`].state | [0]" --output text)"
  case "$STATE" in
    ACTIVE) echo "Live: $(aws lightsail get-container-services --service-name "$SERVICE" --query 'containerServices[0].url' --output text)"; exit 0 ;;
    FAILED) echo "Failed. Lightsail keeps the previous version running. Logs:" >&2
      aws lightsail get-container-log --service-name "$SERVICE" --container-name server --query 'logEvents[-20:].message' --output text >&2
      exit 1 ;;
  esac
  sleep 10
done
echo "Still $STATE after 10 minutes" >&2
exit 1
