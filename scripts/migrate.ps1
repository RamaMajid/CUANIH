param(
  [string]$MigrationsDir = "backend/migrations",
  [string]$ContainerName = $(if ($env:CUANIH_PG_CONTAINER) { $env:CUANIH_PG_CONTAINER } else { "cuanih-postgres" }),
  [string]$PgUser = $(if ($env:POSTGRES_USER) { $env:POSTGRES_USER } else { "cuanih" }),
  [string]$PgDb = $(if ($env:POSTGRES_DB) { $env:POSTGRES_DB } else { "cuanih" }),
  [string]$DatabaseUrl = $env:DATABASE_URL,
  [switch]$BaselineExisting
)

$ErrorActionPreference = "Stop"

if (-not (Test-Path -Path $MigrationsDir -PathType Container)) {
  Write-Error "Migrations directory not found: $MigrationsDir"
}

function Invoke-Psql {
  param([string]$Sql, [switch]$TuplesOnly)
  $argsList = @("-v", "ON_ERROR_STOP=1")
  if ($TuplesOnly) { $argsList += @("-t", "-A") }

  if ($DatabaseUrl -and (Get-Command psql -ErrorAction SilentlyContinue)) {
    $out = $Sql | & psql @argsList $DatabaseUrl
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
    return ($out | Out-String).Trim()
  }

  $out = $Sql | docker exec -i $ContainerName psql @argsList -U $PgUser -d $PgDb
  if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
  return ($out | Out-String).Trim()
}

# Ensure idempotent migration tracking table exists (non-destructive).
Invoke-Psql -Sql @"
CREATE TABLE IF NOT EXISTS schema_migrations (
    version    TEXT PRIMARY KEY,
    applied_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
"@ | Out-Null

$files = Get-ChildItem -Path $MigrationsDir -Filter "*.up.sql" | Sort-Object Name
$appliedCount = 0
$skippedCount = 0

foreach ($file in $files) {
  $version = $file.Name -replace '\.up\.sql$', ''
  $safeVer = $version.Replace("'", "''")
  $exists = Invoke-Psql -TuplesOnly -Sql "SELECT 1 FROM schema_migrations WHERE version = '$safeVer' LIMIT 1;"

  if ($exists -eq "1") {
    $skippedCount++
    continue
  }

  if ($BaselineExisting) {
    Invoke-Psql -Sql "INSERT INTO schema_migrations (version) VALUES ('$safeVer') ON CONFLICT (version) DO NOTHING;" | Out-Null
    Write-Host "BASELINED $version"
    $appliedCount++
    continue
  }

  Write-Host "APPLYING  $version ..."
  $body = Get-Content -Path $file.FullName -Raw
  $wrapped = @"
BEGIN;
$body
INSERT INTO schema_migrations (version) VALUES ('$safeVer');
COMMIT;
"@
  Invoke-Psql -Sql $wrapped | Out-Null
  $appliedCount++
}

Write-Host "Migration run complete (db=$PgDb): applied=$appliedCount, already_applied=$skippedCount, total=$($files.Count)"

