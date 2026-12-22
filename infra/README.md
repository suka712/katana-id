# KatanaID on AWS

Terraform for the API: ECS Fargate behind a load balancer, in Singapore. The
database is on Neon and isn't managed here, so no `terraform destroy` can reach
it.

> **Not applied yet.** What serves today is one Lightsail container, last
> deployed by the script this replaces. [Moving over](#moving-over) has the steps.
> They start billing: about **$70 a month** instead of about $7.

| Directory | What | Who applies it |
|---|---|---|
| [`foundation/`](foundation) | Network, load balancer and certificate, Redis, secrets, roles, alarms | A person, rarely |
| [`service/`](service) | The API itself: which commit runs, how many replicas | The pipeline's `deploy` job |

They are apart so that CI needs few rights: its role can put a new version into
the one service, and can't touch the network, the secrets or itself.

```
           api.katanaid.com
                  │ https
          load balancer            public subnets, two zones
            ┌─────┴─────┐
         server       server       2 to 4 tasks; only the load balancer gets in
            ├───────────┤
          Redis       Neon         Redis: private subnets, TLS and a password
```

[`ops/README.md`](../ops/README.md#replicas) has how the replicas work together.

## Deploying

Merging to `main` builds the image. Deploying it is a decision: start the
pipeline's `deploy` job. It applies `service/` with that commit, and waits. New
tasks have to pass `/health` before old ones stop; if they never do, ECS goes back
to the last version and the job fails.

To roll back, or without CI, signed in to AWS:

```bash
cd infra/service && terraform init
terraform apply -var image_tag=<full commit SHA>
```

Migrations run at start-up and are not rolled back.

## Moving over

Signed in to AWS as an administrator, with Terraform 1.11 or later.

```bash
export AWS_REGION=ap-southeast-1

# 1. Where Terraform keeps its state
aws s3 mb s3://katana-terraform-387219500825
aws s3api put-bucket-versioning --bucket katana-terraform-387219500825 --versioning-configuration Status=Enabled

# 2. Two secrets come from outside. Both are there if Lightsail works; to set one:
read -rs "v?DB_URL: " && aws ssm put-parameter --name /katana/DB_URL --type SecureString --overwrite --value "$v"; unset v

# 3. The certificate. Add the CNAME it prints at the DNS host; it must stay there for renewals.
cd infra/foundation && terraform init
terraform apply -target=aws_acm_certificate.api

# 4. Everything else: billing starts here
terraform apply                      # -var alert_email=you@example.com for alarms

# 5. The API: the deploy job on main, or
cd ../service && terraform init
terraform apply -var image_tag="$(git rev-parse origin/main)"

# 6. Try it before anyone is sent there
LB=$(terraform -chdir=../foundation output -raw load_balancer)
curl --connect-to "api.katanaid.com:443:$LB:443" https://api.katanaid.com/health
```

7. At the DNS host, point `api.katanaid.com` (CNAME) at the load balancer.
8. Build the site with `VITE_API_URL=https://api.katanaid.com`.
9. When nothing calls Lightsail any more, remove it and its role:
   `aws lightsail delete-container-service --service-name katana-api`, and
   `katana-ci-deploy` in IAM.

Both can run at once on the same database. But Lightsail makes its own signing
keys, so each refuses the other's tokens and doesn't hear its revocations: move
the site and the agents together.

`DB_URL` must be Neon's **direct** connection string (no `-pooler` in the host),
because migrations hold a session lock. Remove `channel_binding=require` from it:
the migration driver rejects it. Keep `sslmode=require`.

**Until then**, the script still works for Lightsail:
`git show 1c8a7c9:infra/deploy.sh > deploy.sh && bash deploy.sh <full commit SHA>`.

**After the first deploy**, check `TRUSTED_PROXIES` (1, the load balancer). Send
four requests to `/v1/normalize/datetime`, each with a different made-up
`X-Forwarded-For`: the fourth must be a 429. From another network, the first must
not be.

## Secrets

They are in SSM Parameter Store under `/katana/`, and ECS reads them when it
starts a task. Terraform writes `SIGNING_SECRET` and `REDIS_PASSWORD` itself,
through write-only arguments, so they are in no state file or plan. To change
one, raise its `value_wo_version` in `foundation/secrets.tf`, apply, and deploy.
A new signing secret ends all live tokens.

## What it costs

List prices for Singapore on Dec 22, 2026, 730 hours a month, before traffic:

| | $ a month |
|---|---|
| Two tasks, 0.25 vCPU and 0.5 GB each | 22.49 |
| Load balancer | 18.40 |
| Four public IPv4 addresses | 14.60 |
| Redis (Valkey), one `cache.t4g.micro` | 14.02 |
| **Together** | **about 70** |

Scaling up to four tasks adds at most $30. A NAT gateway would let the tasks do
without public addresses, for over $40.

## Checked, and not

`terraform test` in each directory runs without an AWS account. It checks what
the configuration asks for: who can reach what, no secrets in the clear, CI's
rights. CI runs it with `fmt` and `validate`.

Nothing here has met AWS yet: there has been no `plan` against the account. Most
likely to need a fix on first use is the CI role, whose permissions are written
from the provider's source and AWS's documentation.

Left out on purpose: a second Redis node (losing Redis is survivable, and
tested), VPC flow logs, a firewall in front of the load balancer. Not there yet:
something to collect the metrics in `ops/`, and the audit log with its NATS and
ClickHouse.
