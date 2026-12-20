#!/usr/bin/env bash
set -euo pipefail

# CUANIH local PostgreSQL restore script (FR-059 / NFR-012).
# Safety-first: refuses to overwrite the primary database unless --confirm-overwrite is supplied.

if [ $# -lt 2 ]; then
  echo "Usage: $0 <backup.dump> <target_db> [--confirm-overwrite]" >&2
  exit 1
fi

BACKUP_FILE="$1"
TARGET_DB="$2"
CONFIRM="${3:-}"
CONTAINER_NAME="${CUANIH_PG_CONTAINER:-cuanih-postgres}"
PG_USER="${POSTGRES_USER:-cuanih}"
PRIMARY_DB="${POSTGRES_DB:-cuanih}"

if [ ! -f "${BACKUP_FILE}" ]; then
  echo "Backup file not found: ${BACKUP_FILE}" >&2
  exit 1
fi

if [ "${TARGET_DB}" = "${PRIMARY_DB}" ] && [ "${CONFIRM}" != "--confirm-overwrite" ]; then
  echo "Refusing to restore into primary database '${PRIMARY_DB}' without --confirm-overwrite." >&2
  exit 1
fi

if [ -f "${BACKUP_FILE}.sha256" ] && command -v sha256sum >/dev/null 2>&1; then
  sha256sum -c "${BACKUP_FILE}.sha256"
fi

docker exec "${CONTAINER_NAME}" psql -v ON_ERROR_STOP=1 -U "${PG_USER}" -d postgres -c "DROP DATABASE IF EXISTS \"${TARGET_DB}\";"
docker exec "${CONTAINER_NAME}" psql -v ON_ERROR_STOP=1 -U "${PG_USER}" -d postgres -c "CREATE DATABASE \"${TARGET_DB}\";"
docker exec -i "${CONTAINER_NAME}" pg_restore -U "${PG_USER}" -d "${TARGET_DB}" --no-owner --no-privileges --exit-on-error < "${BACKUP_FILE}"

echo "Restore completed into database: ${TARGET_DB}"

