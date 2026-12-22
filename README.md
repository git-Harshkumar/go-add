# go-add

A deliberately small HTTP service: it takes two numbers, writes them and their
sum to Postgres, and only then answers. It exists to prove that a deployment
carries a real request all the way through the edge, the app and the database.

If the database write fails, the request fails. There is no path that returns a
sum without a stored row.

## API

### `POST /add`

```bash
curl -s -X POST http://localhost:8080/add \
  -H 'content-type: application/json' \
  -d '{"a": 12.5, "b": 7}'
```

```json
{"id":2,"a":12.5,"b":7,"result":19.5,"created_at":"2026-12-23T01:04:55.505476+05:30"}
```

`201 Created` with the stored row. `400` when `a` or `b` is missing, not a
number, or larger than 1e12 in magnitude. `500` when the insert fails; the body
is then `{"error": "..."}` and carries no `result`.

### `GET /healthz`

`200 {"status":"ok"}` when a `SELECT`-level ping to Postgres succeeds,
`503 {"status":"unavailable"}` when it does not. The check hits the database, so
a healthy answer means the database is reachable, not just that the process is
up.

## Configuration

| Variable | Default | Meaning |
| --- | --- | --- |
| `PORT` | `8080` | Port to listen on. |
| `DATABASE_URL` | unset | Full connection string, e.g. `postgres://user:pass@host:5432/db?sslmode=disable`. |
| `PGHOST`, `PGPORT`, `PGUSER`, `PGPASSWORD`, `PGDATABASE`, `PGSSLMODE` | driver defaults | Used when `DATABASE_URL` is not set. |

## Schema

`migrations/0001_create_additions.sql` creates the one table the service
writes. It is idempotent (`CREATE TABLE IF NOT EXISTS`), so running it twice is
safe.

```sql
CREATE TABLE IF NOT EXISTS additions (
    id         bigserial      PRIMARY KEY,
    a          numeric(30,10) NOT NULL,
    b          numeric(30,10) NOT NULL,
    result     numeric(30,10) NOT NULL,
    created_at timestamptz    NOT NULL DEFAULT now()
);
```

Values are stored to 10 decimal places and the sum is computed by Postgres in
`numeric`, so `0.1 + 0.2` comes back as `0.3`.

## Run locally

```bash
# 1. a database
createdb addapp

# 2. schema
psql -d addapp -f migrations/0001_create_additions.sql

# 3. the service
DATABASE_URL='postgres://localhost:5432/addapp?sslmode=disable' PORT=8080 go run .

# 4. check it
curl -s http://localhost:8080/healthz
curl -s -X POST http://localhost:8080/add -H 'content-type: application/json' -d '{"a": 2, "b": 3}'
```

## Tests

```bash
go test ./...                       # handler tests, no database needed
TEST_DATABASE_URL='postgres://localhost:5432/addapp?sslmode=disable' go test ./...
```

The handler tests cover the rule that matters: when the insert fails the
response is an error and never carries a result. With `TEST_DATABASE_URL` set,
`TestPgStoreInsertAdd` also applies the migration, writes a row, reads it back
and checks the stored values.

## Docker

```bash
docker build -t go-add .
docker run --rm -p 8080:8080 \
  -e DATABASE_URL='postgres://user:pass@host:5432/addapp?sslmode=disable' \
  go-add
```

Multi-stage build: a static binary on `golang:1.26-alpine`, then a minimal
`alpine` runtime running as uid 10001 (non-root). No shell tools are needed at
runtime beyond the healthcheck's `wget`.
