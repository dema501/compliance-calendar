# Participant Compliance Calendar API

Go REST API (`chi` + `samber/do/v2` + `go-chi/render`) serving participant smartwatch wear and sync compliance data day by day for a Sunday–Saturday calendar month grid.

---

## Quick Start

### 1. Full Stack with PostgreSQL (Compose / Apple `container-compose`)

```bash
# Default mode (PostgreSQL compliance schema + auto-migrations + Reproxy SPA, no login required)
make dev
```

- **UI**: `http://localhost:3000` (redirects `/` → `/participants/A1001`)
- **API**: `http://localhost:8080/api/studies/alpha/participants/A1001/calendar?month=2026-10`
- On startup, the backend connects to `db` (`DATABASE_URL`), runs embedded `golang-migrate` SQL migrations from [`migrations/`](./migrations/) inside the isolated `compliance` schema (`000001_init_compliance_schema` + `000002_seed_study_alpha`), and verifies the schema is not dirty.

### 2. Full Stack with Auth Enabled (ZITADEL + Go BFF + OpenFGA gRPC)

```bash
make dev-auth
```

Starts the `auth` profile (`db`, `zitadel` on `:8085`, `openfga` gRPC internal on `:8081`, `backend`, `frontend`). Configure `AUTH_*` and `OPENFGA_*` in `.env` (both are required together — enabling `AUTH_ISSUER` without `OPENFGA_GRPC_ADDR` fails closed at startup).

### 3. Run Locally Without Docker (Zero-DB Seed Mode)

```bash
cd backend
AS_OF=2026-10-21 go run ./cmd/rest --listen=:8080 --seed-dir=../seed --dbg
```

When `DATABASE_URL` is unset, the server loads `../seed/participants.json` and `../seed/daily.json` into memory (`SeedStore`).

### 4. Run Locally Against PostgreSQL

```bash
cd backend
AS_OF=2026-10-21 \
DATABASE_URL="postgres://postgres:postgres-dev-password@localhost:5432/compliance?sslmode=disable" \
go run ./cmd/rest --listen=:8080 --dbg
```

---

## Endpoints

### Compliance Calendar

```bash
curl "http://localhost:8080/api/studies/alpha/participants/A1001/calendar?month=2026-10"
```

### List Study Participants

```bash
curl "http://localhost:8080/api/studies/alpha/participants"
```

### Go BFF Auth Routes (Mounted When `AUTH_ISSUER` Is Set)

- `GET /auth/login?return_to=/participants/A1001` — starts OIDC PKCE (S256) login flow with ZITADEL
- `GET /auth/callback` — verifies `state`, `nonce`, PKCE, and `id_token`; sets AEAD-encrypted `HttpOnly; SameSite=Lax` `cc_session` cookie
- `GET /auth/me` — local AEAD cookie check (~50µs, 0 DB/ZITADEL hits)
- `POST /auth/logout` — CSRF-checked logout clearing `cc_session`

### Health Check

```bash
curl "http://localhost:8080/ping"
```

---

## Key Environment Variables

| Variable                                 | Default      | Purpose                                                                                               |
| :--------------------------------------- | :----------- | :---------------------------------------------------------------------------------------------------- |
| `LISTEN`                                 | `:8080`      | Bind address (`--listen`)                                                                             |
| `AS_OF`                                  | `2026-10-21` | Reproducible "today" date (`YYYY-MM-DD`)                                                              |
| `SEED_DIR`                               | `../seed`    | Seed JSON directory (used when `DATABASE_URL` is empty)                                               |
| `DATABASE_URL`                           | _(empty)_    | PostgreSQL DSN; enables `PostgresStore` + `golang-migrate` in `compliance` schema                     |
| `TRUSTED_PROXIES`                        | _(empty)_    | Comma-separated proxy CIDRs (e.g. `10.0.0.0/8`) trusted for `X-Forwarded-For` rate limiting & logging |
| `LIMITS_MAX_REQUESTS_PER_USER`           | `100`        | Per-client-IP sustained req/s (`0` disables)                                                          |
| `LIMITS_MAX_BURST_PER_USER`              | `500`        | Per-client-IP burst size                                                                              |
| `LIMITS_MAX_REQUESTS_ALL`                | `200`        | Max concurrent in-flight requests (`ThrottleBacklog` sheds excess with `503`)                         |
| `AUTH_ISSUER`                            | _(empty)_    | ZITADEL OIDC issuer URL; empty disables auth                                                          |
| `AUTH_CLIENT_ID` / `AUTH_CLIENT_SECRET`  | _(empty)_    | OIDC client credentials for Go BFF                                                                    |
| `AUTH_COOKIE_SECRET`                     | _(empty)_    | 32+ byte secret for AES-256-GCM `cc_session` cookie                                                   |
| `OPENFGA_GRPC_ADDR` / `OPENFGA_STORE_ID` | _(empty)_    | OpenFGA gRPC address (`openfga:8081`) and store ID                                                    |

---

## Testing

```bash
# All unit, domain, gRPC (bufconn), BFF PKCE, DDoS, and httptest suites
cd backend && go test -v -race ./...

# Optional: include live PostgreSQL migration + seed integration test
TEST_DATABASE_URL="postgres://postgres:postgres-dev-password@localhost:5432/compliance?sslmode=disable" \
go test -v ./internal/store/...
```
