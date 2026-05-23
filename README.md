# kycflow-api

Go HTTP API for the KYC platform.

## Local development

### Required environment variables

| Variable | Description |
|---|---|
| `DATABASE_URL` | PostgreSQL DSN |
| `REDIS_ADDR` | Redis address (e.g. `localhost:6379`) |
| `RABBITMQ_URL` | AMQP URL (e.g. `amqp://guest:guest@localhost:5672/`) |
| `JWT_SECRET` | HMAC-SHA256 signing secret for JWTs |

For local dev set `JWT_SECRET=kycflow-dev-secret-change-in-prod`.

### Seed users

Two users are inserted by `migrations/003_seed_users.sql`. Use these pre-generated tokens (signed with `kycflow-dev-secret-change-in-prod`, exp=2099-12-31):

**User** (`role: user`, `user_id: a0000000-0000-0000-0000-000000000001`)

```
eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJleHAiOjQxMDI0NDQ4MDAsInJvbGUiOiJ1c2VyIiwidXNlcl9pZCI6ImEwMDAwMDAwLTAwMDAtMDAwMC0wMDAwLTAwMDAwMDAwMDAwMSJ9.Uw3w918bw2MVaL-ydZpBhq99GnMizywB1PfwGXTt76c
```

**Reviewer** (`role: reviewer`, `user_id: b0000000-0000-0000-0000-000000000002`)

```
eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJleHAiOjQxMDI0NDQ4MDAsInJvbGUiOiJyZXZpZXdlciIsInVzZXJfaWQiOiJiMDAwMDAwMC0wMDAwLTAwMDAtMDAwMC0wMDAwMDAwMDAwMDIifQ.yrPEUjsftyPZfrpMKoMM_SDsFMSeknbbmYIAkcb1xP4
```

Usage:

```bash
# KYC endpoints (role: user)
curl -H "Authorization: Bearer eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJleHAiOjQxMDI0NDQ4MDAsInJvbGUiOiJ1c2VyIiwidXNlcl9pZCI6ImEwMDAwMDAwLTAwMDAtMDAwMC0wMDAwLTAwMDAwMDAwMDAwMSJ9.Uw3w918bw2MVaL-ydZpBhq99GnMizywB1PfwGXTt76c" \
     http://localhost:8080/api/v1/kyc/ping

# Admin endpoints (role: reviewer)
curl -H "Authorization: Bearer eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJleHAiOjQxMDI0NDQ4MDAsInJvbGUiOiJyZXZpZXdlciIsInVzZXJfaWQiOiJiMDAwMDAwMC0wMDAwLTAwMDAtMDAwMC0wMDAwMDAwMDAwMDIifQ.yrPEUjsftyPZfrpMKoMM_SDsFMSeknbbmYIAkcb1xP4" \
     http://localhost:8080/api/v1/admin/ping
```

### Routes

| Method | Path | Auth | Role |
|---|---|---|---|
| `GET` | `/health` | none | — |
| `GET` | `/api/v1/kyc/*` | Bearer JWT | `user` |
| `GET` | `/api/v1/admin/*` | Bearer JWT | `reviewer` |
