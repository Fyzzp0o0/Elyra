# go-backend

Admin API for Elyra. Go + net/http + GORM (SQLite/PostgreSQL).

## Structure

| Dir | Role |
|-----|------|
| `cmd/Elyra-Panel/main.go` | Panel entry point: HTTPS server + WebSocket |
| `cmd/Elyra-Guardd/main.go` | Upgrade guardian daemon (unix socket) |
| `internal/http/handler/` | API handlers; routes registered in `handler.go` `Register` |
| `internal/http/middleware/` | JWT, CORS, logging, recover |
| `internal/http/response/` | JSON envelope helpers |
| `internal/http/client/` | Remote panel / federation HTTP clients |
| `internal/store/model/` | GORM models (one file per model group) |
| `internal/store/repo/` | Repository layer + schema migrations (`repository_migrations.go`) |
| `internal/auth/`, `internal/ws/`, `internal/kernel/` | Auth logic, node WebSocket server, kernel capabilities |
| `tests/contract/` | Contract tests (run in CI) |
| `tests/e2e/` | Go e2e tests (run in CI) |

## Conventions

- **Auth**: raw JWT in `Authorization` header — no `Bearer` prefix.
- **API envelope**: `{code, msg, data, ts}`, code 0 = success.
- **Repository pattern**: handlers call repo methods, never `repo.DB()` directly.
- **GORM**: `TableName()` on every model (GORM pluralizes by default).
- **GORM tags**: no `type:jsonb` or `type:serial` (SQLite incompatible).
- **SQLite**: `MaxOpenConns(1)`, WAL mode, `busy_timeout=5000`.
- **Schema**: created via migrations (`currentSchemaVersion` in `repository_migrations.go`) plus `prepareSQLiteLegacyColumns` for pre-existing `node` / `tunnel` / `forward` tables. Never edit historical migrations.
- **PostgreSQL**: set `DB_TYPE=postgres` and `DATABASE_URL` env vars.
- **Config**: all from environment variables (`SERVER_ADDR`, `PANEL_DEPLOY_DIR`, …).

## Commands

```bash
go run ./cmd/Elyra-Panel      # HTTPS-only; SERVER_ADDR defaults to :443 (certs required)
go build ./...                # binaries: cmd/Elyra-Panel, cmd/Elyra-Guardd
go test ./...                 # includes contract tests
go test ./tests/contract/...  # contract tests only
```
