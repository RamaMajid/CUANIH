param(
  [string]$OutDir = "./backups",
  [string]$ContainerName = $(if ($env:CUANIH_PG_CONTAINER) { $env:CUANIH_PG_CONTAINER } else { "cuanih-postgres" }),
  [string]$PgUser = $(if ($env:POSTGRES_USER) { $env:POSTGRES_USER } else { "cuanih" }),
  [string]$PgDb = $(if ($env:POSTGRES_DB) { $env:POSTGRES_DB } else { "cuanih" })
)

$ErrorActionPreference = "Stop"
New-Item -ItemType Directory -Force -Path $OutDir | Out-Null

$timestamp = (Get-Date).ToUniversalTime().ToString("yyyyMMddTHHmmssZ")
$outFile = Join-Path $OutDir "cuanih_${PgDb}_${timestamp}.dump"
$tmpInside = "/tmp/cuanih_backup_${timestamp}.dump"

docker exec $ContainerName pg_dump -U $PgUser -d $PgDb --format=custom --no-owner --no-privileges -f $tmpInside
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

docker cp "${ContainerName}:${tmpInside}" $outFile
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

docker exec $ContainerName rm -f $tmpInside

$hash = (Get-FileHash -Algorithm SHA256 -Path $outFile).Hash.ToLowerInvariant()
"$hash  $(Split-Path -Leaf $outFile)" | Set-Content -Encoding utf8 "${outFile}.sha256"

Write-Output $outFile

