# AGENTS

Elyra — traffic forwarding panel: Go admin API + Vite/React UI. The node agent is its own repo: https://github.com/Fyzzp0o0/Elyra-agent.

## Structure

| Dir | Role | Entry |
|-----|------|-------|
| `go-backend/` | Admin API (GORM + SQLite/PG, pure `net/http` + `mux.HandleFunc`) | `cmd/Elyra-Panel/main.go` |
| `go-backend/cmd/Elyra-Guardd/` | Upgrade guardian daemon (unix socket `/run/Elyra-Guard/guard.sock`) | `main.go` |
| `go-backend/internal/http/handler/` | All API handlers; routes registered in `handler.go` `Register` (215 path patterns) | — |
| `go-backend/internal/store/` | GORM models (`model/`) + repositories, migrations (`repo/`) | — |
| `go-backend/internal/ws/` | Node WebSocket server (long connections, AES-encrypted) | — |
| `go-backend/internal/kernel/` | Kernel capability table & downloads (xray/sing-box/snell/mieru) | — |
| `vite-frontend/` | React dashboard (shadcn bridge + Tailwind v4, rolldown-vite) | `src/App.tsx` |
| `vite-frontend/src/status-theme/` | Built-in public status page, served by the backend at `/status/` → `/` | imported from `src/App.tsx` |
| `archive/python-e2e/` | Python/Playwright e2e suite (archived, not wired into CI) | — |
| `archive/docs/` | Historical design docs (archived) | — |
| `.github/workflows/` | CI (`ci-build.yml`), panel release (`release-panel.yml`), skill publish (`publish-skill.yml`) | — |
| `.github/scripts/release-notes.sh` | Release notes generator (reads root `CHANGELOG.md`) | — |

There is **no `go:embed`** anywhere in this repo and no status-theme build step: `/status/` is served by the frontend bundle itself.

## Commands

```bash
# Backend
(cd go-backend && go test ./...)          # includes contract tests in tests/contract
(cd go-backend && go build ./...)         # binaries: cmd/Elyra-Panel, cmd/Elyra-Guardd
# HTTPS-only server: SERVER_ADDR defaults to :443; cert auto-discovery at
# $PANEL_DEPLOY_DIR/tls/{cert.pem,private.key}; without certs startup fails.

# Frontend
(cd vite-frontend && pnpm install)
(cd vite-frontend && pnpm run dev)             # host 0.0.0.0:3000
(cd vite-frontend && pnpm run build)           # tsc && vite build
(cd vite-frontend && pnpm run lint)            # eslint --fix (no typecheck command)

# Install-script regression
bash test-project-identity.sh
```

## Conventions

- **Auth**: raw JWT in `Authorization` header — **no `Bearer` prefix** (both frontend and backend).
- **API envelope**: all responses `{code, msg, data, ts}` (code 0 = success).
- **Frontend UI**: import from `src/shadcn-bridge/heroui/*`, never `@heroui/*` or `@nextui-org/*`.
- **Tailwind theme**: `globals.css` must import `tailwind-theme.pcss` or semantic classes break.
- **Backend DB**: handlers use Repository methods, never `repo.DB()` directly.
- **GORM models**: always define `TableName()` (GORM pluralizes by default).
- **GORM tags**: no `type:jsonb` or `type:serial` (SQLite incompatible).
- **Commits**: commit under the git identity of the person you are working for — whoever makes the change is the author. Never set `user.name` / `user.email` to someone else (e.g. the repo owner) and never impersonate another contributor. Don't add AI `Co-Authored-By` trailers, and don't use an AI tool's identity as the commit author.
- **Go versions**: `go.mod` says 1.25.0; CI and the release builds use Go 1.25.

## Releases

- Before triggering a release (`release-panel.yml`, input `version`), add a `## <version>` section to the root `CHANGELOG.md` (Chinese, user-facing, date in the heading, e.g. `## 5.9.0(2026-12-20)`, an **升级** line when node agents must be upgraded) and merge it: the release notes take that section, falling back to the commit list since the previous tag (`.github/scripts/release-notes.sh`).
- Panel release assets: `Elyra-Panel-linux-{amd64,arm64}`, `Elyra-Guardd-linux-{amd64,arm64}`, `Elyra-Panel-frontend.tar.gz` — each with `.sha256` (panel binaries and frontend also `.sha256.sig`), plus `panel_install.sh`.
- Agent releases live in `Fyzzp0o0/Elyra-agent` (tag `agent-v*`): `gost-{amd64,arm64}` + `.sha256` + `.sha256.sig` + `install.sh`. Node agents are installed/upgraded from the panel (节点管理 → 安装/升级).

## Anti-patterns

- `panel_install.sh`: `REPO` is `Fyzzp0o0/Elyra` — this fork is its own bare-metal product line and no longer follows upstream's Docker releases. The release job rewrites `REPO` and `PINNED_VERSION` in the release copies, so don't hand-edit those for a release.
- Don't add frontend tests (no Vitest/Jest configured).
- Don't reintroduce `@heroui/*` or `@nextui-org/*` packages.

## Testing

- Backend: `(cd go-backend && go test ./...)` — includes contract tests in `tests/contract/` and Go e2e in `tests/e2e/`.
- Frontend: no test infrastructure; `npm run lint` carries `--fix` (avoid for read-only checks).
- CI runs `gofmt -l`, `go vet` and `go test ./...` on `go-backend`, `eslint .` + build on the frontend, `test-project-identity.sh`, a backend systemd smoke test (asserts `/status/` redirects to `/`, runs the Go e2e), and one PostgreSQL contract test (env `Elyra_POSTGRES_TEST_DSN`, legacy `FLVX_POSTGRES_TEST_DSN` accepted).

## Build quirks

- `vite-frontend` uses `rolldown-vite` (Rust bundler), not standard Vite. `vite.config.ts` uses only the React plugin (no PWA).
- The panel serves **HTTPS only** and serves the frontend SPA itself (no nginx/Caddy). Deployment: `/opt/Elyra-Panel`, services `Elyra-Panel` / `Elyra-Guardd`, cert auto-discovery at `$PANEL_DEPLOY_DIR/tls/cert.pem + private.key`.
- SQLite: existing `node` / `tunnel` / `forward` tables are not AutoMigrated; `prepareSQLiteLegacyColumns` adds any model field missing from them.
