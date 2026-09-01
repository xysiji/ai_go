[CmdletBinding()]
param(
    [switch]$Integration
)

$ErrorActionPreference = "Stop"
$repoRoot = Split-Path -Parent $PSScriptRoot
Push-Location $repoRoot

try {
    $unformatted = @(gofmt -l .)
    if ($unformatted.Count -gt 0) {
        throw "gofmt is required for: $($unformatted -join ', ')"
    }

    go mod verify
    if ($LASTEXITCODE -ne 0) { throw "go mod verify failed" }
    go test -count=1 ./...
    if ($LASTEXITCODE -ne 0) { throw "unit tests failed" }
    go vet ./...
    if ($LASTEXITCODE -ne 0) { throw "go vet failed" }
    go build ./cmd/...
    if ($LASTEXITCODE -ne 0) { throw "command build failed" }

    if ($Integration) {
        $env:MYSQL_INTEGRATION_TEST = "1"
        $env:REDIS_INTEGRATION_TEST = "1"
        $env:E2E_INTEGRATION_TEST = "1"
        go test -p 1 -count=1 `
            ./internal/database/mysqlmigration `
            ./internal/store/mysqlstore `
            ./internal/store/mysqldocument `
            ./internal/store/mysqluser `
            ./internal/store/ownership `
            ./internal/store/redisstore `
            ./internal/store/redisvector `
            ./internal/knowledge
        if ($LASTEXITCODE -ne 0) { throw "integration tests failed" }
    }

    Write-Host "Verification completed successfully."
}
finally {
    Pop-Location
}
