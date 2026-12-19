# Backend on AWS

One Lightsail container (`katana-api`, Singapore) runs the image that GitLab CI builds from `main`. The database is on Neon. Lightsail provides HTTPS. Keep the scale at 1: rate limits are counted in memory.

## One-time setup

**Step 2 starts billing** (nano, about $7 a month until the service is deleted).

```bash
export AWS_REGION=ap-southeast-1

# 1. Secrets. Reads each value without showing it or saving it in shell history.
for k in DB_URL RESEND_API_KEY; do
  read -rs "v?$k: " && echo
  aws ssm put-parameter --name "/katana/$k" --type SecureString --overwrite --value "$v"; unset v
done

# 2. The service
aws lightsail create-container-service --service-name katana-api --power nano --scale 1

# 3. The certificate. Prints a CNAME to add at the DNS host; it must stay there for renewals.
aws lightsail create-certificate --certificate-name api-katanaid-com --domain-name api.katanaid.com
aws lightsail get-certificates --certificate-name api-katanaid-com --include-certificate-details \
  --query 'certificates[0].certificateDetail.domainValidationRecords[].resourceRecord'

# 4. First deploy
infra/deploy.sh

# 5. Once the certificate is ISSUED, attach it and point api.katanaid.com (CNAME) at the service's host name
aws lightsail update-container-service --service-name katana-api \
  --public-domain-names '{"api-katanaid-com":["api.katanaid.com"]}'
```

`DB_URL` must be Neon's **direct** connection string (no `-pooler` in the host), because migrations hold a session lock. Remove `channel_binding=require` from it: the migration driver rejects it. Keep `sslmode=require`.

## Deploying

Merging to `main` deploys: the pipeline builds the image (`server-image`), then the `deploy` job runs `infra/deploy.sh` for that commit. Deploys run one at a time, oldest first. Lightsail keeps the old version serving until the new one passes `/health`, so a bad build fails the job instead of taking the site down.

The job gets into AWS with GitLab's OIDC token, no stored keys. The role `katana-ci-deploy` trusts only this project's `main` branch and may only read `/katana/DB_URL` and `/katana/RESEND_API_KEY` and deploy Lightsail containers in `ap-southeast-1`. Anyone who can merge to `main` can therefore deploy.

To redeploy or roll back by hand (signed in to AWS), pass a commit: `infra/deploy.sh <sha>`. Migrations run at start-up and are not rolled back.

## CI runner

The checks (`server`, `bench`, `policy`, `client`) run on a runner of our own, on ksx, a home server on the tailnet; GitLab's free minutes ran out in December 2026. Building the image and deploying stay on GitLab's runners, so the deploy job's AWS token never reaches ksx. While GitLab's minutes are used up, those two can't run: deploy by hand (build and push the image, then `infra/deploy.sh <sha>`).

The runner takes only jobs tagged `ksx`, runs them in unprivileged Docker containers, and only for this project. It polls GitLab over HTTPS: ksx needs no open port. To set it up on ksx (Debian, Docker installed, signed in as a sudoer):

1. In GitLab, *nauri/katana-id → Settings → CI/CD → Runners → New project runner*: tag `ksx`, leave *Run untagged jobs* off, and copy the `glrt-` token it shows (once).
2. On ksx:

   ```bash
   curl -L https://packages.gitlab.com/install/repositories/runner/gitlab-runner/script.deb.sh | sudo bash
   sudo apt-get install -y gitlab-runner
   read -rs RUNNER_TOKEN   # paste the token: it stays out of the shell history
   sudo gitlab-runner register --non-interactive --url https://gitlab.com --token "$RUNNER_TOKEN" \
     --executor docker --docker-image alpine:3.22 --docker-pull-policy if-not-present --description ksx
   sudo sed -i 's/^concurrent = .*/concurrent = 2/' /etc/gitlab-runner/config.toml
   sudo gitlab-runner verify
   ```

`if-not-present` keeps images (Go, Node, Postgres, ClickHouse) between jobs instead of pulling them each time, which also stays under Docker Hub's pull limits. `concurrent = 2` runs two jobs at once; lower it to 1 if ClickHouse and the Go tests crowd the machine. `docker system prune` now and then reclaims disk.

## Check after the first deploy

`TRUSTED_PROXIES` is assumed to be 1. Confirm it before launch:

1. Send four requests to `/v1/normalize/datetime`, each with a different made-up `X-Forwarded-For`. The fourth must be a 429. If not, the value is too high.
2. Try from another network, such as a phone on mobile data. It must get its own three tries. If not, the value is too low.

## Removing it

```bash
aws lightsail delete-container-service --service-name katana-api   # stops billing
```
