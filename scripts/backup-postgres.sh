#!/usr/bin/env bash
set -euo pipefail

# CUANIH local PostgreSQL backup script (FR-059 / NFR-012).
# Creates a custom-format pg_dump archive and a SHA-256 checksum file.

CONTAINER_NAME="${CUANIH_PG_CONTAINER:-cuanih-postgres}"
PG_USER="${POSTGRES_USER:-cuanih}"
PG_DB="${POSTGRES_DB:-cuanih}"
OUT_DIR="${1:-./backups}"
TIMESTAMP="$(date -u +%Y%m%dT%H%M%SZ)"
OUT_FILE="${OUT_DIR}/cuanih_${PG_DB}_${TIMESTAMP}.dump"

mkdir -p "${OUT_DIR}"
docker exec "${CONTAINER_NAME}" pg_dump -U "${PG_USER}" -d "${PG_DB}" --format=custom --no-owner --no-privileges > "${OUT_FILE}"

if command -v sha256sum >/dev/null 2>&1; then
  sha256sum "${OUT_FILE}" > "${OUT_FILE}.sha256"
elif command -v shasum >/dev/null 2>&1; then
  shasum -a 256 "${OUT_FILE}" > "${OUT_FILE}.sha256"
fi

echo "Backup written to: ${OUT_FILE}"

