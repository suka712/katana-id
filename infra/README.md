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

Merge to `main`, wait for the `server-image` job, then run `infra/deploy.sh`. To roll back, pass an older commit: `infra/deploy.sh <sha>`. Migrations run at start-up and are not rolled back.

## Check after the first deploy

`TRUSTED_PROXIES` is assumed to be 1. Confirm it before launch:

1. Send four requests to `/v1/normalize/datetime`, each with a different made-up `X-Forwarded-For`. The fourth must be a 429. If not, the value is too high.
2. Try from another network, such as a phone on mobile data. It must get its own three tries. If not, the value is too low.

## Removing it

```bash
aws lightsail delete-container-service --service-name katana-api   # stops billing
```
