# CUANIH Local Deployment, Hardening & Recovery Guide

CUANIH runs local-first via Docker Compose with modular profiles so UMKM operators only run the services their hardware supports.

## 1. Compose Profiles

| Profile | Services | Purpose |
| :--- | :--- | :--- |
| `data` | `postgres`, `redis` | Data stores only (useful when running `backend`, `frontend`, or `ml-engine` natively on host) |
| `core` | `postgres`, `redis`, `frontend`, `backend`, `ml-engine` | Full operational platform (CPU-only compatible) |
| `ai` | `ml-engine`, `ollama` | Optional locally hosted LLM runtime (`OLLAMA_MODEL` opt-in; core stays operational when down) |
| `observability` | `prometheus`, `grafana` | Optional local operational metrics & dashboards (all telemetry/signup disabled) |

Example commands:

```bash
# Core local stack
docker compose --profile core up -d --build

# Core + optional local LLM
docker compose --profile core --profile ai up -d

# Core + optional observability (Prometheus :9090, Grafana :3001)
docker compose --profile core --profile observability up -d
```

All host ports bind exclusively to loopback (`127.0.0.1`), every application container runs as a non-root user with `no-new-privileges:true`, and all secrets remain in local `.env` files (never committed).

## 2. Backup & Restore Runbook (FR-059 / NFR-012)

### Create a Verified Backup

- **Linux / macOS / Git Bash:**
  ```bash
  ./scripts/backup-postgres.sh ./backups
  ```
- **Windows PowerShell:**
  ```powershell
  ./scripts/backup-postgres.ps1 -OutDir ./backups
  ```

Both scripts emit a PostgreSQL custom-format archive (`*.dump`) and a companion `.sha256` integrity checksum file inside `./backups/` (gitignored).

### Verify Restore on a Disposable Database (Recommended Drill)

Never test restores directly against the primary `cuanih` database. Restore into a disposable database first:

- **Linux / macOS / Git Bash:**
  ```bash
  ./scripts/restore-postgres.sh ./backups/cuanih_cuanih_<timestamp>.dump cuanih_restore_verify
  ```
- **Windows PowerShell:**
  ```powershell
  ./scripts/restore-postgres.ps1 -BackupFile ./backups/cuanih_cuanih_<timestamp>.dump -TargetDb cuanih_restore_verify
  ```

The restore scripts verify the `.sha256` checksum and **refuse** to overwrite the primary `cuanih` database unless `--confirm-overwrite` / `-ConfirmOverwrite` is explicitly passed.

## 3. Health, Readiness & Metrics Endpoints

- **Go Core API:**
  - `GET /health` — liveness check (`{"status":"ok","service":"cuanih-api"}`)
  - `GET /ready` — dependency check (PostgreSQL + Better Auth JWKS); returns sanitized `503` without leaking credentials/URLs
  - `GET /metrics` — Prometheus text metrics (`cuanih_api_up`, uptime, HTTP status-class counts; zero PII/secrets/financial data)
- **Python ML Engine:**
  - `GET /health` — liveness check
  - `GET /ready` — readiness check

