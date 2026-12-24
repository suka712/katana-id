# KatanaID on AWS

The API runs on one Lightsail server in Singapore, for **$5 a month**. The
database is on Neon and isn't managed here, so no `terraform destroy` can reach
it.

> **Live** at `https://api.katanaid.com` since Dec 24, 2026, and katanaid.com uses
> it. One step of [moving over](#moving-over) is left: an older version still runs in
> a Lightsail container, for another $7 a month (6).

```
        api.katanaid.com
               │ https
  ┌────────────┴────────────┐
  │          nginx          │   gets and renews its own certificate
  │   ┌────────┼────────┐   │
  │ server   server   server│   three replicas
  │   └────────┼────────┘   │
  │          Redis          │   rate limits, revocations
  └────────────┬────────────┘
             Neon
```

| In [`box/`](box) | What |
|---|---|
| `main.tf` | The server, its address, its firewall, the pipeline's way in, and the token for reading metrics |
| `state.tf` | The bucket that holds Terraform's own state |
| `setup.sh` | Runs once on a new server: Docker, security updates, two secrets |
| `compose.yaml`, `nginx.conf` | What runs on it |
| `deploy.sh` | Puts a commit on it; `roll.sh` is the half that runs there |

A replica can crash or be replaced without a failed request, and so can Redis
([`ops/README.md`](../ops/README.md#replicas)). **The server itself is the weak
point:** if it goes down, so does the API until it is back, and there is no second
one to add under load. [`ecs/`](ecs) is the version without that problem, for
about $70 a month.

## Deploying

Merging to `main` builds the image. Deploying it is a decision: start the
pipeline's `deploy` job. Or, signed in to AWS (`aws login`):

```bash
infra/box/deploy.sh <full commit SHA>     # an older one rolls back
```

Each replica in turn is taken out of nginx, replaced, and put back once it passes
`/health`. If one never does, those already changed go back to the last version
and the deploy fails. Migrations run at start-up and are not rolled back: an older
build starts on the newer database as it is, so a migration may only make changes
the build before it can live with. (Builds from before Dec 24, 2026 don't start on
a newer database.)

If ksx is off, someone has to build the image:

```bash
SHA=$(git rev-parse origin/main); IMAGE=registry.gitlab.com/nauri/katana-id/server:$SHA
DIR=$(mktemp -d) && git archive $SHA server | tar -x -C $DIR && docker build --platform linux/amd64 -t $IMAGE $DIR/server
docker push $IMAGE     # after: docker login registry.gitlab.com
```

A deploy that changes nginx's or Redis's version, or `compose.yaml`'s settings for
them, restarts that one: about two seconds offline for nginx, nothing for Redis.

## CI runner

CI runs on ksx, a home server of ours: GitLab's free minutes ran out in December
2026, and its own runners are off. ksx has two runners for the whole `nauri` group:

- `ksx` runs the checks of any branch.
- `ksx-deploy` takes only jobs from `main`: building the image and deploying. The
  deploy job gets a short-lived AWS token there; no AWS keys are kept on ksx. Building
  needs a privileged Docker container, which only this runner allows.

Other jobs run in unprivileged containers. Two run at a time. They can reach the internet and
their own test databases, but not the machine itself or its network. The runner
asks GitLab for work, so ksx needs no open port. If checks sit at "pending", see
whether ksx is on: `sudo gitlab-runner verify` there says if it is connected.

## Moving over

Signed in to AWS as an administrator, with Terraform 1.11 or later.

```bash
# 1. Where Terraform keeps its state. From step 2 on, state.tf looks after it.
export AWS_REGION=ap-southeast-1
aws s3 mb s3://katana-terraform-387219500825
aws s3api put-bucket-versioning --bucket katana-terraform-387219500825 --versioning-configuration Status=Enabled

# 2. The server. Billing starts here. It prints the address.
cd infra/box && terraform init && terraform apply
```

3. At the DNS host, add an **A record** for `api.katanaid.com` with that address.
   nginx needs it to get the certificate. No AAAA record: the server has no IPv6.
   DNS is at PA Vietnam and changed by hand, but every `terraform plan` warns when
   the record is wrong.

```bash
# 4. The API, once DNS answers and the server has had a few minutes to set up
infra/box/deploy.sh --secrets
infra/box/deploy.sh "$(git rev-parse origin/main)"
curl https://api.katanaid.com/health     # the certificate can take a minute
```

5. Build the site with `VITE_API_URL=https://api.katanaid.com`.
6. When nothing calls the old container any more, remove it, which ends its $7:
   `aws lightsail delete-container-service --service-name katana-api`. Its role
   `katana-ci-deploy` in IAM can go too.

Both can run at once on the same database. But each has its own signing keys, so
it refuses the other's tokens and doesn't hear its revocations: move the site and
the agents together.

**After the first deploy**, check that rate limits see who is calling. Send four
requests to `/v1/normalize/datetime`, each with a different made-up
`X-Forwarded-For`: the fourth must be a 429. From another network, the first must
not be.

**Until then**, the old script still deploys to the container:
`git show 1c8a7c9:infra/deploy.sh > deploy.sh && bash deploy.sh <full commit SHA>`.

## Secrets

| | Where from | To change it |
|---|---|---|
| `DB_URL`, `RESEND_API_KEY` | SSM Parameter Store, under `/katana/`. A person puts them there. | Set it as below, then `deploy.sh --secrets` and deploy |
| `METRICS_TOKEN` | Made by Terraform, which keeps it in SSM and not in its state | Raise `value_wo_version` in `main.tf`, apply, `deploy.sh --secrets`, deploy, then [`ops/ksx/install.sh`](../ops/README.md#the-live-server) |
| `SIGNING_SECRET`, `REDIS_PASSWORD` | Made on the server when it is set up. They never leave it. | Make a new server |

```bash
read -rs "v?DB_URL: " && aws ssm put-parameter --name /katana/DB_URL --type SecureString --overwrite --value "$v"; unset v
```

None is in Terraform's state. On the server they are in `/etc/katana`, for root
only. `DB_URL` must be Neon's **direct** connection string (no `-pooler` in the
host), because migrations hold a session lock. Remove `channel_binding=require`
from it: the migration driver rejects it. Keep `sslmode=require`.

SSH uses keys Lightsail hands out for a few minutes to whoever AWS lets ask. The
pipeline may ask, from `main` only, and nothing else. Whoever gets in is root.

## Looking after it

- **Security updates** install themselves. One that needs a restart gets it at 3 in
  the morning, Vietnam time: about a minute offline.
- **A broken server** is replaced, not repaired. It keeps its address:
  `terraform apply -replace=aws_lightsail_instance.box`, then step 4. Live tokens
  end; agents ask for new ones.
- **Logs:** `docker compose logs` in `/opt/katana`. The Lightsail console has a
  terminal.
- **Watching it** is ksx's job: a dashboard, and an email when something is wrong
  ([`ops/README.md`](../ops/README.md#the-live-server)).
- **A bigger one:** AWS lets this account create only the smallest size (512 MB,
  $5) until AWS Support lifts that. Then set `bundle_id` in `box/main.tf` to
  `micro_3_0` (1 GB, $7) and apply: it makes a new server with the same address.
  Then step 4.

## Checked, and not

[`scripts/test-box.sh`](../scripts/test-box.sh) rehearses all of it on one machine,
with a pretend AWS: a bare Ubuntu runs `setup.sh`, and `deploy.sh` puts the API on
it over SSH with a certificate from Let's Encrypt's test server. Then it deploys a
good build and one that doesn't start, under load, watched by a Prometheus with
ksx's configuration. On a Mac (Dec 24, 2026), all 900,300 requests were answered:
510,650 checks of a token from before the deploy, and 389,650 POSTs that nginx may
not repeat. No alert fired.

**Memory is tight.** Of the server's 412 MB, Ubuntu takes about 170. The same
rehearsal with only the 240 MB left, and 1 GB of swap (`MEMORY=240m`), lost none of
1,417,000 requests either, but used up to 196 MiB of the swap.

On the real server, right after the first deploy: the certificate is from Let's
Encrypt, the fourth of four requests with made-up addresses got its 429, and one
from another network didn't. 40 health checks from a Mac took 39 ms at the median.
A real token went through its whole life there on Dec 24, 2026: issued, accepted,
refused to other tools and agents, and after its grant was revoked refused by all
of 30 checks. The replicas had each heard of the revocation within 25 ms.
**Not measured there:** speed under load.

## Kubernetes

`infra/helm` is a chart for a cluster you already have: the server, and optionally
a verifier beside a tool and the audit log's ingester. Production doesn't use it.
Postgres, Redis, NATS and ClickHouse are yours to bring, and so is whatever lets
traffic in: there is no Ingress in it.

```sh
kubectl create secret generic katana --from-literal=DB_URL=... --from-literal=RESEND_API_KEY=... \
  --from-literal=SIGNING_SECRET=... --from-literal=REDIS_PASSWORD=...
helm upgrade --install katana infra/helm --set image.tag=<full commit SHA> --set redisURL=redis://redis:6379/0
```

`scripts/test-helm.sh` installs it on a throwaway cluster on your own machine (it
needs Docker, kind, helm and kubectl) and checks that no request fails during a
rollout, a broken rollout and a drained node, and that the autoscaler reacts.
