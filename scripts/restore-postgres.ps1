param(
  [Parameter(Mandatory = $true)]
  [string]$BackupFile,
  [Parameter(Mandatory = $true)]
  [string]$TargetDb,
  [switch]$ConfirmOverwrite,
  [string]$ContainerName = $(if ($env:CUANIH_PG_CONTAINER) { $env:CUANIH_PG_CONTAINER } else { "cuanih-postgres" }),
  [string]$PgUser = $(if ($env:POSTGRES_USER) { $env:POSTGRES_USER } else { "cuanih" }),
  [string]$PrimaryDb = $(if ($env:POSTGRES_DB) { $env:POSTGRES_DB } else { "cuanih" })
)

$ErrorActionPreference = "Stop"

if (-not (Test-Path -Path $BackupFile -PathType Leaf)) {
  Write-Error "Backup file not found: $BackupFile"
}

if ($TargetDb -notmatch '^[a-zA-Z0-9_]+$') {
  Write-Error "TargetDb must contain only alphanumeric characters and underscores."
}

if ($TargetDb -eq $PrimaryDb -and -not $ConfirmOverwrite) {
  Write-Error "Refusing to restore into primary database '$PrimaryDb' without -ConfirmOverwrite."
}

$shaFile = "${BackupFile}.sha256"
if (Test-Path -Path $shaFile -PathType Leaf) {
  $expected = ((Get-Content -Raw $shaFile).Trim() -split '\s+')[0].ToLowerInvariant()
  $actual = (Get-FileHash -Algorithm SHA256 -Path $BackupFile).Hash.ToLowerInvariant()
  if ($expected -ne $actual) {
    Write-Error "SHA-256 checksum mismatch for $BackupFile (expected $expected, got $actual)"
  }
}

$tmpInside = "/tmp/cuanih_restore_$([Guid]::NewGuid().ToString('N')).dump"
docker cp $BackupFile "${ContainerName}:${tmpInside}"
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

try {
  docker exec $ContainerName psql -v ON_ERROR_STOP=1 -U $PgUser -d postgres -c "DROP DATABASE IF EXISTS `"$TargetDb`";"
  if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

  docker exec $ContainerName psql -v ON_ERROR_STOP=1 -U $PgUser -d postgres -c "CREATE DATABASE `"$TargetDb`";"
  if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

  docker exec $ContainerName pg_restore -U $PgUser -d $TargetDb --no-owner --no-privileges --exit-on-error $tmpInside
  if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
} finally {
  docker exec $ContainerName rm -f $tmpInside | Out-Null
}

Write-Output "Restore verified into database: $TargetDb"

