# go-checkout

REST API for **purchase transactions** using **Gin**, **PostgreSQL** (sqlc), **Redis** (`Idempotency-Key`), **RabbitMQ** (async insert), and the **U.S. Treasury Fiscal Data** [Treasury Reporting Rates of Exchange](https://fiscaldata.treasury.gov/datasets/treasury-reporting-rates-exchange/) for historical FX on retrieval.

## Documentation (OpenAPI / Swagger)

| Resource | URL |
|----------|-----|
| Swagger UI | `http://localhost:8080/swagger/index.html` |
| OpenAPI JSON | `http://localhost:8080/swagger/doc.json` |

Regenerate static specs after changing handler comments:

```bash
make swagger   # writes docs/docs.go, docs/swagger.json, docs/swagger.yaml
```

## Run with Docker Compose

```bash
docker compose up --build
```

| Service | URL / notes |
|---------|-------------|
| API | `http://localhost:8080` |
| RabbitMQ management | `http://localhost:15672` (guest / guest) |
| Postgres / Redis / AMQP | See [`docker-compose.yml`](docker-compose.yml) |

The **api** and **worker** processes each run migrations on startup, then the API enqueues to queue `transactions.create` and the **worker** inserts rows as `completed`.

## API at a glance

| Method | Path | Purpose |
|--------|------|---------|
| `POST` | `/transactions` | Create purchase (requires `Idempotency-Key`; returns `202` + `pending`) |
| `GET` | `/transactions` | List stored transactions (pagination: `limit` default **100**, max **1000**; `offset`) |
| `GET` | `/transactions/:id` | Get one transaction with FX conversion (`?currency=` = Treasury `country_currency_desc`) |

`GET /transactions/:id` returns **404** until the worker has persisted the row. Listing does not perform conversion; it returns stored USD amounts and metadata.

## Examples

Create (same `Idempotency-Key` + same body replays the stored response without double-enqueue):

```bash
curl -sS -X POST http://localhost:8080/transactions \
  -H 'Content-Type: application/json' \
  -H 'Idempotency-Key: demo-key-1' \
  -d '{"description":"Office supplies","transaction_date":"2024-03-15","amount_usd":"100.00"}'
```

List (newest first):

```bash
curl -sS 'http://localhost:8080/transactions?limit=20&offset=0'
```

Retrieve with conversion (`currency` must match Treasury labels, e.g. `Canada-Dollar`):

```bash
curl -sS 'http://localhost:8080/transactions/<UUID>?currency=Canada-Dollar'
```

## Development

| Make target | Description |
|-------------|-------------|
| `make sqlc` | Regenerate [`internal/db`](internal/db) from [`db/queries`](db/queries) |
| `make swagger` | Regenerate OpenAPI under [`docs/`](docs/) |
| `make test` | Unit tests (`-short`) |
| `make test-integration` | Integration tests (Docker; `go test -tags=integration`) |
| `make docker-build` | `docker compose build` |

### Live reload ([Air](https://github.com/air-verse/air))

```bash
go install github.com/air-verse/air@latest
cp .env.example .env   # optional; Air loads `.env` via `env_files`
docker compose up -d postgres redis rabbitmq
make dev          # API — see [.air.toml](.air.toml)
# optional, second terminal:
make dev-worker   # worker — see [.air.worker.toml](.air.worker.toml)
```

**Common issues**

- `dial tcp ...:5432: connection refused` — start Postgres (`docker compose up -d postgres`) or fix `DATABASE_URL`.
- `listen tcp :8080: bind: address already in use` — free the port or set `HTTP_ADDR=:8081` in `.env`.

## Environment

| Variable | Purpose |
|----------|---------|
| `DATABASE_URL` | PostgreSQL DSN |
| `REDIS_URL` | Redis URL |
| `AMQP_URL` | RabbitMQ AMQP URL |
| `TREASURY_BASE_URL` | Treasury rates API base path (default points at production Fiscal Data API) |
| `MIGRATIONS_PATH` | Directory containing `*.up.sql` / `*.down.sql` (default: `db/migrations`; in Docker: `/app/db/migrations`) |
| `HTTP_ADDR` | API bind address (default `:8080`) |
| `GIN_MODE` | `release`, `debug`, or `test` (see Gin docs) |

Copy [.env.example](.env.example) to `.env` for local URLs that match published `docker compose` ports.
