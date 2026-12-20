#!/usr/bin/env bash
set -euo pipefail

# CUANIH idempotent PostgreSQL migration runner (non-destructive).
# Applies backend/migrations/*.up.sql in lexical order and tracks applied versions in schema_migrations.
# Uses DATABASE_URL directly when psql is available, otherwise executes inside CUANIH_PG_CONTAINER.

MIGRATIONS_DIR="${MIGRATIONS_DIR:-backend/migrations}"
CONTAINER_NAME="${CUANIH_PG_CONTAINER:-cuanih-postgres}"
PG_USER="${POSTGRES_USER:-cuanih}"
PG_DB="${POSTGRES_DB:-cuanih}"
BASELINE_EXISTING="${BASELINE_EXISTING:-0}"

if [ ! -d "${MIGRATIONS_DIR}" ]; then
  echo "Migrations directory not found: ${MIGRATIONS_DIR}" >&2
  exit 1
fi

run_psql() {
  local extra_flags=()
  if [ "${1:-}" = "--tuples-only" ]; then
    extra_flags=(-t -A)
    shift
  fi

  if [ -n "${DATABASE_URL:-}" ] && command -v psql >/dev/null 2>&1; then
    psql -v ON_ERROR_STOP=1 "${extra_flags[@]}" "${DATABASE_URL}" "$@"
  else
    docker exec -i "${CONTAINER_NAME}" psql -v ON_ERROR_STOP=1 "${extra_flags[@]}" -U "${PG_USER}" -d "${PG_DB}" "$@"
  fi
}

run_psql <<'SQL' >/dev/null
CREATE TABLE IF NOT EXISTS schema_migrations (
    version    TEXT PRIMARY KEY,
    applied_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
SQL

applied=0
skipped=0
total=0

for file in $(LC_ALL=C ls "${MIGRATIONS_DIR}"/*.up.sql | sort); do
  total=$((total + 1))
  base="$(basename "${file}")"
  version="${base%.up.sql}"

  exists="$(run_psql --tuples-only -c "SELECT 1 FROM schema_migrations WHERE version = '${version}' LIMIT 1;" | tr -d '[:space:]')"
  if [ "${exists}" = "1" ]; then
    skipped=$((skipped + 1))
    continue
  fi

  if [ "${BASELINE_EXISTING}" = "1" ]; then
    run_psql -c "INSERT INTO schema_migrations (version) VALUES ('${version}') ON CONFLICT (version) DO NOTHING;" >/dev/null
    echo "BASELINED ${version}"
    applied=$((applied + 1))
    continue
  fi

  echo "APPLYING  ${version} ..."
  {
    echo "BEGIN;"
    cat "${file}"
    echo ""
    echo "INSERT INTO schema_migrations (version) VALUES ('${version}');"
    echo "COMMIT;"
  } | run_psql >/dev/null
  applied=$((applied + 1))
done

echo "Migration run complete (db=${PG_DB}): applied=${applied}, already_applied=${skipped}, total=${total}"

