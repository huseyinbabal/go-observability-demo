# Observability from scratch

A small shop API built with Go, PostgreSQL and Redis. It sends metrics, logs and traces to a Collector over OpenTelemetry. Prometheus, Loki and Tempo store them, Grafana shows them. The orders endpoint is slow on purpose. The goal is to find out why, using Grafana.

```mermaid
flowchart LR
    K([k6]) --> A[shop-api]
    A --> R[(Redis)]
    A --> P[(PostgreSQL)]
    A -->|OTLP| C[OTel Collector]
    R -.->|metrics| C
    P -.->|metrics| C
    C -->|metrics| PR[Prometheus]
    C -->|logs| L[Loki]
    C -->|traces| T[Tempo]
    T -->|service graph| PR
    PR --> G[Grafana]
    L --> G
    T --> G
```

## Requirements

- Docker and Docker Compose
- [k6](https://grafana.com/docs/k6/latest/set-up/install-k6/) for the load test
- PostgreSQL is limited to 4 cores. If Docker has fewer, put `POSTGRES_CPUS=2` in front of the commands.

## Run it

```bash
docker compose up -d --build --wait
```

The first start writes 30 million orders to the database, which can take a few minutes. The command returns when everything is ready.

| Address | What |
|---|---|
| <http://localhost:3000> | Grafana (`admin` / `admin`) |
| `localhost:8090/products/{id}` | A product, 1-1000 |
| `localhost:8090/customers/{id}/orders` | A customer's last 20 orders |

If a port is taken, change it with `GRAFANA_PORT=3300` or `API_PORT=8091`. The ports are open only on your machine. The passwords are for the demo, change them on a real server.

## 1. Add load

```bash
k6 run load/load.js
```

The test takes four minutes: 25 requests per second first, then 45. Without the index it ends with a `thresholds ... crossed` error, which is expected. If you changed `API_PORT`, add `-e URL=http://localhost:8091`.

## 2. Find the slow request

1. **Dashboards → Shop API**: look at the average response time of orders, then at p50 and p99.
2. **Explore → Tempo → Service Graph**: see which services a request goes to.
3. **Explore → Tempo → TraceQL**: list the slow requests.

   ```
   {resource.service.name="shop-api" && duration>250ms}
   ```

4. Open a trace. It shows which step took the time and the SQL that ran.
5. Go from that step to the logs. The log line with the same trace ID tells you which customer it was.
6. **Dashboards → Go, PostgreSQL, Redis**: look at the connection pool and the blocks PostgreSQL reads.

## 3. Fix it

The `orders` table has no index on `customer_id`, so PostgreSQL reads the whole table every time. Add the index while the load is running and watch the graphs:

```bash
docker compose exec postgres psql -U shop -c \
  'CREATE INDEX CONCURRENTLY orders_customer_created ON orders (customer_id, created_at DESC)'
```

Deploy the new version. "Version in production" changes in Grafana:

```bash
VERSION=1.4.3 docker compose up -d --build shop-api
```

To make it slow again: `docker compose exec postgres psql -U shop -c 'DROP INDEX orders_customer_created'`

## 4. Sampling

Instead of storing every trace, keep all the slow and failed ones and 10% of the rest:

```bash
COLLECTOR_CONFIG=collector-sampling.yaml docker compose up -d otel-collector
```

The Collector decides 10 seconds after a trace starts, so it has seen how long the request took. Metrics are not affected.

## Files

| File | What |
|---|---|
| [`app/telemetry.go`](app/telemetry.go) | Trace, metric and log exporters |
| [`app/main.go`](app/main.go) | The API; `otelhttp`, `otelpgx` and `redisotel` are wired here |
| [`otel/collector.yaml`](otel/collector.yaml) | Where the data comes from and where it goes |
| [`otel/collector-sampling.yaml`](otel/collector-sampling.yaml) | The same, with tail sampling |
| [`tempo/tempo.yaml`](tempo/tempo.yaml) | Tempo and the service graph |
| [`grafana/`](grafana) | Data sources and two dashboards |
| [`db/seed.sql`](db/seed.sql) | Tables and sample data |

Keep the `redisotel.WithDBStatement(false)` line. By default the values you write to the cache end up in the traces.

## Clean up

```bash
docker compose down -v
```

`-v` also deletes this project's data.
