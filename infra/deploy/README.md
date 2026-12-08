# Deploying CityRace

One Docker image holds the Go API and the built Web Admin. It runs on Fly.io in `ewr`
(Newark, next to the NYC pilot), with Fly Managed Postgres (PostGIS) and Cloudflare R2
for files. There are two copies of everything: **staging** and **production**.

| | Staging | Production |
|---|---|---|
| Fly app | `cityrace-api-staging` | `cityrace-api` |
| Config | `fly.staging.toml` | `fly.production.toml` |
| Deploys | every push to `master` | by hand, after approval |
| When idle | stops, wakes on request | always on |
| Buckets | `cityrace-staging-{assets,media,clips}` | `cityrace-{assets,media,clips}` |

Nothing here is live yet. These files do nothing until the one-time setup below is done
and the repository variable `FLY_DEPLOY_ENABLED` is set to `true`.

## How a deploy works

1. `.github/workflows/deploy.yml` builds `infra/deploy/Dockerfile` on Fly's builders.
2. Fly runs the release command, `api migrate`, in a throwaway Machine. If a migration
   fails the deploy stops and the old version keeps serving.
3. The Machine is replaced, and Fly waits for `GET /healthz` (which pings the database).
4. The workflow checks that `/healthz` reports the commit it just deployed.

The API also applies pending migrations when it starts, so a Machine can never run
against an older schema than it expects. Migrations must stay backward compatible with
the previous release for the few seconds both exist.

## One Machine

Live pins, realtime tickets and the 15-minute replay log live in the API's memory
(B8), so **each environment must run exactly one Machine**. The configs and
`--ha=false` keep it that way; do not `fly scale count 2`. A deploy restarts that
Machine: REST calls fail for a few seconds and are retried by the apps' outbox;
WebSockets reconnect and reload state. Running more than one Machine needs the hub
moved to Postgres `LISTEN/NOTIFY` or Redis first.

Telemetry past `rules.telemetry.retain_days` is deleted by the API itself, at start and
every six hours, so there is no separate job to deploy. The same pass removes the
breadcrumbs, motion segments and race photos of deleted accounts.

Rate limits on sign-in, token refresh, sync and realtime tickets (CLAUDE.md §9) are
counted in the API's memory too, per account and per client address
(`server.DefaultRateLimits`). The address comes from the header named in
`CLIENT_IP_HEADER`, which the configs set to Fly's `Fly-Client-IP`; change it if another
proxy is put in front. A restart empties the counters.

## One-time setup

Do staging first, end to end, then repeat with the production names. Commands assume
`flyctl` is installed and you are signed in (`fly auth login`).

### 1. Fly apps

```sh
fly apps create cityrace-api-staging
fly apps create cityrace-api
```

Fly app names are global. If one is taken, pick another and change `app`, `PUBLIC_URL`
(both `fly.*.toml`) and `r2-cors.assets.json` to match.

### 2. Postgres with PostGIS

```sh
fly mpg create --name cityrace-staging-db --region ewr --enable-postgis-support
fly mpg attach <cluster-id> --app cityrace-api-staging   # sets the DATABASE_URL secret
```

The first migration runs `CREATE EXTENSION IF NOT EXISTS` for `postgis`, `pgcrypto` and
`citext`. PostGIS is switched on by the flag above. If the first release fails on
`pgcrypto` or `citext`, enable them on the cluster's Extensions page (or create them
once as the admin user with `fly mpg connect`) and deploy again. This has not been
tried against a real cluster yet.

### 3. Cloudflare R2

Create three buckets per environment (names in the table above), in a location near
the US East coast. Then:

* Create an **R2 API token** limited to "Object Read & Write" on that environment's
  buckets. It gives an access key id, a secret access key and the account's S3 endpoint
  (`https://<account-id>.r2.cloudflarestorage.com`).
* On the **assets** bucket only, set the CORS policy to `r2-cors.assets.json` (R2 >
  bucket > Settings > CORS policy). The Web Admin uploads audio and images from the
  browser straight to this bucket. The media bucket takes uploads from the phone apps
  only and needs no CORS.

Uploads are presigned with a required SHA-256 checksum header. Confirm in staging that
an upload from the Web Admin and one from a phone both succeed against R2; this was
developed against MinIO.

### 4. Signing key and secrets

Each environment gets its own Ed25519 key. Generate it on your own machine and never
commit it:

```sh
openssl genpkey -algorithm ed25519 -out jwt_staging.pem
fly secrets set --app cityrace-api-staging --stage \
  JWT_PRIVATE_KEY_PEM_B64="$(base64 < jwt_staging.pem | tr -d '\n')" \
  S3_ENDPOINT="https://<account-id>.r2.cloudflarestorage.com" \
  S3_ACCESS_KEY="<r2 access key id>" \
  S3_SECRET_KEY="<r2 secret access key>"
rm jwt_staging.pem   # or move it to the password manager
```

`--stage` stores the secrets without restarting anything; they take effect on the next
deploy. `DATABASE_URL` was set by `fly mpg attach`. Replacing the signing key signs
every player out.

Sign-in audiences are not secret and live in `fly.*.toml`: put the iOS bundle id and
web Services ID in `APPLE_BUNDLE_IDS`, and the iOS, Android and web OAuth client ids in
`GOOGLE_CLIENT_IDS`. Until `GOOGLE_CLIENT_IDS` is filled in, Google sign-in is refused.

### 5. GitHub

* Settings > Environments: create `staging` and `production`. On `production`, add
  required reviewers.
* In each environment add the secret `FLY_API_TOKEN`, a deploy token for that app only:
  `fly tokens create deploy --app cityrace-api-staging` (copy the whole output).
* Settings > Secrets and variables > Actions > Variables: `FLY_DEPLOY_ENABLED` = `true`.

From then on, a push to `master` deploys staging. To deploy production: Actions >
deploy > Run workflow, choose the branch or tag and `production`, then approve.

### 6. First editor

The dev sign-in is off outside local, so sign in to the Web Admin once with Apple or
Google, then grant yourself the editor role:

```sh
fly mpg connect <cluster-id>
UPDATE users SET roles = ARRAY['player','editor','admin'] WHERE id = '<your user id>';
```

`cmd/seed` can load the seed map through `fly mpg proxy`, but read what it does with
asset files first: locally it writes placeholder files, which is not what staging wants.

## Day to day

| Task | Command |
|---|---|
| Logs | `fly logs --app cityrace-api` |
| What is running | `fly status --app cityrace-api` |
| Roll back | `fly releases --app cityrace-api --image`, then `fly deploy --app cityrace-api --image <previous image> --ha=false` |
| Database shell | `fly mpg connect <cluster-id>` |
| Change a secret | `fly secrets set --app cityrace-api NAME=value` (restarts the Machine) |

Rolling back the image does not roll back migrations. Migrations are additive, so the
previous image keeps working against the newer schema.

## Not set up yet

* A custom domain. When there is one: `fly certs add api.<domain> --app cityrace-api`,
  then change `PUBLIC_URL` and the origins in `r2-cors.assets.json`.
* Database backups beyond Fly Managed Postgres defaults, alerting and an uptime check.
