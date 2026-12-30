# Monitoring example: Prometheus and Grafana

An example monitoring stack for a TwoPlacePaste relay running on the same
machine: Prometheus scrapes the relay's metrics endpoint, evaluates a few alert
rules, and Grafana shows a ready-made dashboard. It is an example to start
from, not part of the relay: copy it, change it, or use your own Prometheus.

The metrics themselves (what each one means, the privacy rules they follow) are
described on the docs site's
[Monitoring](https://mark7888.github.io/two-place-paste/self-hosting/monitoring/)
page.

| File | What it is |
|---|---|
| `docker-compose.yml` | Prometheus (`127.0.0.1:9095`) and Grafana (`127.0.0.1:3000`), a compose project of its own. |
| `prometheus/prometheus.yml` | Scrapes the relay at `172.17.0.1:9090` with the metrics token. |
| `prometheus/tpp-alerts.yml` | Alert rules (below). |
| `grafana/provisioning/` | The Prometheus data source and the dashboard folder, set up on start. |
| `grafana/dashboards/tpp-relay.json` | The dashboard. Generated: edit `grafana/gen_dashboard.py` and run it again. |
| `.env.example` | Grafana's admin account and public address. |

## How it reaches the relay

The relay publishes its metrics port on `172.17.0.1`, the address of Docker's
default bridge (`docker0`) on the host. Every container on the machine can
reach that address, including Prometheus in this separate project, while
nothing outside the machine can. That is why the relay needs a token: any
container on the host could otherwise read its metrics.

Check the address on your host with `ip -4 addr show docker0`; if it is not
`172.17.0.1`, use yours in the relay's `.env` and in `prometheus/prometheus.yml`.

## Setup

**1. The relay.** Make a token in this folder. Prometheus runs as an
unprivileged user inside its container, so the file must be world-readable:

```sh
cd deploy/monitoring
openssl rand -hex 32 > metrics-token
chmod 644 metrics-token
cat metrics-token
```

Add to the relay's `deploy/.env`, then restart it with `docker compose up -d`
in `deploy/`:

```sh
TPP_METRICS_ENABLED=true
TPP_METRICS_TOKEN=<the token>
TPP_METRICS_BIND_ADDR=172.17.0.1
```

Leave `TPP_METRICS_HOST` and `TPP_METRICS_PORT` alone: the relay's compose file
already sets them inside the container. The relay's log should now say
`metrics listening` with `"token_required":true`.

**2. This stack.**

```sh
cp .env.example .env        # set GRAFANA_ADMIN_PASSWORD (and the user, if you like)
docker compose up -d
```

## What to check

1. The relay answers, and only with the token:

   ```sh
   curl -i http://172.17.0.1:9090/metrics                                                    # 401
   curl -s -H "Authorization: Bearer $(cat metrics-token)" http://172.17.0.1:9090/metrics | grep ^tpp_redis_up
   ```

2. Prometheus scrapes it. On http://127.0.0.1:9095/targets the `tpp` target is
   **UP**; from a shell:

   ```sh
   curl -s http://127.0.0.1:9095/api/v1/targets | python3 -c 'import json,sys
   for t in json.load(sys.stdin)["data"]["activeTargets"]:
       print(t["labels"]["job"], t["health"], t["scrapeUrl"]); print("  ", t["lastError"])'
   ```

   `unknown` just after a start means it has not scraped yet; wait 15 seconds.

3. The alert rules are loaded: http://127.0.0.1:9095/alerts lists eight, all
   inactive. To see one fire, stop the relay's Redis (`docker compose stop redis`
   in `deploy/`): **TppRedisDown** fires within a minute. Start it again after.

4. Grafana, at http://127.0.0.1:3000: **Dashboards → TwoPlacePaste →
   TwoPlacePaste relay**. **Metrics** and **Redis** read **UP**. The traffic
   panels move when devices use the relay: copy something, pair a device, open
   the admin page. Rate panels need two scrapes (30 seconds) to draw a line,
   and panels about errors or limits stay empty until there is something to show.

## Troubleshooting

`lastError` on the targets page, or from the command in step 2, says what is
wrong:

| Error | Cause and fix |
|---|---|
| `permission denied` on the token file | Prometheus cannot read `metrics-token`: `chmod 644 metrics-token`. Prometheus reads it on every scrape, so no restart is needed. |
| `401 Unauthorized` | `metrics-token` and the relay's `TPP_METRICS_TOKEN` differ. Fix either, and restart the relay if you changed its `.env`. |
| `connection refused` | Nothing listens on `172.17.0.1:9090`: check `TPP_METRICS_ENABLED` and `TPP_METRICS_BIND_ADDR` in the relay's `.env`, and that the relay was restarted. |
| A timeout | A host firewall blocks this project's network from the bridge address. With ufw: `sudo ufw allow from <subnet> to 172.17.0.1 port 9090 proto tcp`, where the subnet comes from `docker network inspect monitoring_default -f '{{(index .IPAM.Config 0).Subnet}}'`. |
| The target URL is not the one in `prometheus.yml` | Prometheus still runs an older copy: each config file is mounted on its own, and editors that save by replacing the file leave the container with the old one. `docker compose restart prometheus`. |

**Cannot log in to Grafana after changing the password or user in `.env`.**
Grafana reads them only when it first creates its database, so the account
from that first start is still the one that exists. Either reset Grafana (the
dashboard and data source come back from the files; only changes made in the
UI are lost):

```sh
docker compose down
docker volume rm monitoring_grafana-data
docker compose up -d
```

or change the existing account in place, then log in as that user:

```sh
docker compose exec grafana grafana cli admin reset-admin-password 'new-password'
```

The volume name starts with this project's name, which is the folder name
unless you set one; `docker volume ls | grep grafana-data` shows it.

## Alerts

| Alert | Fires when |
|---|---|
| `TppMetricsDown` | Prometheus cannot scrape the relay for 2 minutes (relay down, or a wrong token). |
| `TppRedisDown` | The relay cannot reach Redis for 1 minute. |
| `TppSweepFailing` | The blob sweep has failed for 30 minutes. |
| `TppSweepStale` | No sweep has finished in 30 minutes (three default intervals). |
| `TppBlobStorageNearlyFull` | Blob storage is over 90% of `TPP_BLOB_MAX_TOTAL_BYTES` (only with a limit set). |
| `TppStoreNearlyFull` | The store is over 90% of `TPP_STORE_MAX_TOTAL_BYTES` (only with a limit set). |
| `TppEntriesRefused` | The relay refused an entry in the last 15 minutes. |
| `TppScrapeErrors` | The relay could not read one of its sources while being scraped. |

The stack has no Alertmanager, so alerts show on Prometheus's Alerts page and
nowhere else. To be notified, add an Alertmanager service and an `alerting:`
block to `prometheus.yml`, or use Grafana's own alerting.

## Exposing it

Both UIs are published on `127.0.0.1` only. To reach Grafana from elsewhere,
put it behind the reverse proxy you use for the relay, with HTTPS, set
`GRAFANA_ROOT_URL` to its public address, and use a strong admin password.

Keep Prometheus on loopback. It has no accounts: anyone who reaches it can
read every metric. Grafana already queries it inside Docker, and for its own
pages an SSH tunnel is enough:

```sh
ssh -L 9095:127.0.0.1:9095 you@your-server     # then open http://127.0.0.1:9095
```

If Prometheus must be reachable directly, it supports basic auth and HTTPS
through a [web configuration file](https://prometheus.io/docs/prometheus/latest/configuration/https/)
(`--web.config.file`); Grafana's data source then needs the same login.

## Other ways to connect

- **A relay outside Docker**, or one whose metrics port is published
  elsewhere: put that address in `prometheus/prometheus.yml`.
- **Joining the relay's compose network** instead of using the bridge address:
  add the relay's network (usually `deploy_default`) to the `prometheus`
  service as an external network, and scrape `server:9090`. The relay's
  metrics port then needs no publishing at all, and no host firewall is
  involved.
