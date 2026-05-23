# kycflow-api

Go backend for the KYC platform. HTTP API + RabbitMQ consumers.

## Agent skills

### Issue tracker

Issues live in GitHub Issues. See `docs/agents/issue-tracker.md`.

### Triage labels

Default label vocabulary (needs-triage, needs-info, ready-for-agent, ready-for-human, wontfix). See `docs/agents/triage-labels.md`.

### Domain docs

Single-context repo. See `docs/agents/domain.md`.

## Conventions

- Language: Go
- Module: `github.com/onepiecepuracr-satod07/kycflow-api`
- Entrypoints: `cmd/api` (HTTP server), `cmd/consumer` (RabbitMQ consumer)
- Domain logic lives in `internal/` — split by domain (kyc, user)
- No `any` types. Strict typing only.
- No comments unless WHY is non-obvious.
