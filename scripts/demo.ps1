param(
    [string]$BaseUrl = "http://127.0.0.1:8080",
    [switch]$UseExistingService
)

Set-StrictMode -Version Latest
$ErrorActionPreference = "Stop"

$repoRoot = Split-Path -Parent $PSScriptRoot
$fixtureSource = Join-Path $repoRoot "internal\document\testdata\standard_project.md"
$runID = [Guid]::NewGuid().ToString("N")
$temporaryRoot = Join-Path ([System.IO.Path]::GetTempPath()) "ai_go-demo-$runID"
$apiExecutable = Join-Path $temporaryRoot "ai_go-demo-api.exe"
$apiStdout = Join-Path $temporaryRoot "api.stdout.log"
$apiStderr = Join-Path $temporaryRoot "api.stderr.log"
$demoFixture = Join-Path $temporaryRoot "standard_project_demo.md"
$startedProcess = $null
$document = $null
$accessToken = $null
$authHeaders = @{}

function Set-DefaultEnvironment([string]$Name, [string]$Value) {
    if ([string]::IsNullOrWhiteSpace([Environment]::GetEnvironmentVariable($Name, "Process"))) {
        [Environment]::SetEnvironmentVariable($Name, $Value, "Process")
    }
}

function Wait-Health([int]$Seconds) {
    $deadline = [DateTime]::UtcNow.AddSeconds($Seconds)
    while ([DateTime]::UtcNow -lt $deadline) {
        try {
            $health = Invoke-RestMethod -Method Get -Uri "$BaseUrl/healthz" -TimeoutSec 2
            if ($health.status -eq "ok") {
                return
            }
        }
        catch {
            Start-Sleep -Milliseconds 300
        }
    }
    throw "service did not become healthy within $Seconds seconds"
}

function Write-Utf8Json([object]$Value) {
    $path = Join-Path $temporaryRoot (([Guid]::NewGuid().ToString("N")) + ".json")
    $json = $Value | ConvertTo-Json -Compress
    [System.IO.File]::WriteAllText($path, $json, [System.Text.UTF8Encoding]::new($false))
    return $path
}

function ConvertFrom-Utf8Base64([string]$Value) {
    return [System.Text.Encoding]::UTF8.GetString([Convert]::FromBase64String($Value))
}

function Invoke-Stream([uint64]$SessionID, [string]$Question, [bool]$UseRAG, [double]$MaxTime = 0) {
    $requestPath = Write-Utf8Json @{
        question = $Question
        use_rag = $UseRAG
    }
    $arguments = @(
        "-sS", "-N",
        "-H", "Content-Type: application/json; charset=utf-8",
        "-H", "Authorization: Bearer $accessToken",
        "--data-binary", "@$requestPath"
    )
    if ($MaxTime -gt 0) {
        $arguments += @("--max-time", $MaxTime.ToString([Globalization.CultureInfo]::InvariantCulture))
    }
    $arguments += "$BaseUrl/api/v1/sessions/$SessionID/stream"
    $output = & curl.exe @arguments
    $exitCode = $LASTEXITCODE
    foreach ($line in $output) {
        Write-Host $line
    }
    return $exitCode
}

function Invoke-Redis([string[]]$Arguments) {
    & docker compose exec -T redis redis-cli `
        -a $env:REDIS_PASSWORD --no-auth-warning @Arguments
    if ($LASTEXITCODE -ne 0) {
        throw "redis-cli failed with exit code $LASTEXITCODE"
    }
}

New-Item -ItemType Directory -Path $temporaryRoot | Out-Null
$fixtureText = [System.IO.File]::ReadAllText($fixtureSource, [System.Text.Encoding]::UTF8)
$fixtureText += "`n`n<!-- isolated demo run: $runID -->`n"
[System.IO.File]::WriteAllText($demoFixture, $fixtureText, [System.Text.UTF8Encoding]::new($false))

try {
    Push-Location $repoRoot
    try {
        Write-Host "[1/9] Starting Docker dependencies..."
        & docker compose up -d --wait mysql redis
        if ($LASTEXITCODE -ne 0) {
            throw "docker compose up failed"
        }

        Set-DefaultEnvironment "APP_NAME" "ai_go"
        Set-DefaultEnvironment "HTTP_PORT" "8080"
        Set-DefaultEnvironment "AUTH_JWT_SECRET" "ai_go_demo_only_0123456789abcdef0123456789"
        Set-DefaultEnvironment "AUTH_BOOTSTRAP_USERNAME" "legacy-demo-owner"
        Set-DefaultEnvironment "AUTH_BOOTSTRAP_PASSWORD" "legacy-demo-password"
        Set-DefaultEnvironment "MYSQL_PASSWORD" "ai_go_dev_password"
        Set-DefaultEnvironment "REDIS_PASSWORD" "ai_go_redis_dev_password"
        Set-DefaultEnvironment "DOCUMENT_ROOT" (Join-Path $repoRoot "uploads")
        # The acceptance demo is always free and deterministic.
        $env:LLM_PROVIDER = "fake"
        $env:EMBEDDING_PROVIDER = "fake"

        if ($UseExistingService) {
            Write-Host "[2/9] Reusing the service at $BaseUrl..."
        }
        else {
            try {
                Invoke-RestMethod -Method Get -Uri "$BaseUrl/healthz" -TimeoutSec 1 | Out-Null
                throw "a service is already listening at $BaseUrl; stop it or pass -UseExistingService"
            }
            catch {
                if ($_.Exception.Message -like "a service is already listening*") {
                    throw
                }
            }
            Write-Host "[2/9] Building and starting the FakeProvider API..."
            & go build -o $apiExecutable .\cmd\api
            if ($LASTEXITCODE -ne 0) {
                throw "go build failed"
            }
            $startedProcess = Start-Process `
                -FilePath $apiExecutable `
                -WorkingDirectory $repoRoot `
                -WindowStyle Hidden `
                -RedirectStandardOutput $apiStdout `
                -RedirectStandardError $apiStderr `
                -PassThru
        }
        Wait-Health 30
        Write-Host "[3/9] Health check passed."

        $demoUsername = "demo-" + $runID.Substring(0, 12)
        $demoPassword = "Demo-password-" + $runID
        $auth = Invoke-RestMethod `
            -Method Post `
            -Uri "$BaseUrl/api/v1/auth/register" `
            -ContentType "application/json" `
            -Body (@{ username = $demoUsername; password = $demoPassword } | ConvertTo-Json -Compress)
        $accessToken = [string]$auth.access_token
        $authHeaders = @{ Authorization = "Bearer $accessToken" }

        $session = Invoke-RestMethod `
            -Method Post `
            -Uri "$BaseUrl/api/v1/sessions" `
            -Headers $authHeaders `
            -ContentType "application/json" `
            -Body '{"title":"Stage 7 automated demo"}'
        $sessionID = [uint64]$session.id
        Write-Host "[4/9] Created session $sessionID and running two ordinary turns..."
        if ((Invoke-Stream $sessionID "Explain Go context briefly." $false) -ne 0) {
            throw "first ordinary stream failed"
        }
        if ((Invoke-Stream $sessionID "Give one cancellation use case." $false) -ne 0) {
            throw "second ordinary stream failed"
        }

        Write-Host "[5/9] Uploading an isolated copy of the standard RAG fixture..."
        $uploadJSON = & curl.exe -sS `
            -H "Authorization: Bearer $accessToken" `
            -F "file=@$demoFixture;type=text/markdown" `
            "$BaseUrl/api/v1/documents"
        if ($LASTEXITCODE -ne 0) {
            throw "document upload failed"
        }
        $document = $uploadJSON | ConvertFrom-Json
        if ($document.status -ne "ready") {
            throw "uploaded document did not become ready"
        }

        Write-Host "[6/9] Running grounded and insufficient-evidence retrievals..."
        $groundedQuestion = ConvertFrom-Utf8Base64 "5Li65LuA5LmI6aG555uu5LiN5L2/55SoIFJhYmJpdE1R77yf"
        $missingQuestion = ConvertFrom-Utf8Base64 "5L2c6ICF5Zac5qyi5Zad5LuA5LmI5ZKW5ZWh77yf"
        if ((Invoke-Stream $sessionID $groundedQuestion $true) -ne 0) {
            throw "grounded RAG stream failed"
        }
        if ((Invoke-Stream $sessionID $missingQuestion $true) -ne 0) {
            throw "insufficient-evidence RAG stream failed"
        }

        $contextKey = "chat:session:{$sessionID}:context"
        Write-Host "[7/9] Clearing Redis context and verifying MySQL fallback rebuild..."
        Invoke-Redis @("DEL", $contextKey) | Out-Null
        if ((Invoke-Stream $sessionID "Continue after cache loss." $false) -ne 0) {
            throw "stream after Redis cache loss failed"
        }
        $rebuilt = Invoke-Redis @("EXISTS", $contextKey)
        if ([int]($rebuilt | Select-Object -Last 1) -ne 1) {
            throw "Redis context was not rebuilt"
        }

        Write-Host "[8/9] Cancelling a stream and checking the persisted assistant state..."
        $cancelExit = Invoke-Stream $sessionID "This response will be cancelled." $false 0.20
        if ($cancelExit -ne 28) {
            throw "cancelled curl exit code was $cancelExit, want 28"
        }
        Start-Sleep -Milliseconds 500
        $history = Invoke-RestMethod -Method Get -Uri "$BaseUrl/api/v1/sessions/$sessionID/messages" -Headers $authHeaders
        $lastMessage = $history.messages | Select-Object -Last 1
        if ($lastMessage.role -ne "assistant" -or $lastMessage.status -ne "cancelled") {
            throw "cancelled assistant was not persisted correctly: $($lastMessage | ConvertTo-Json -Compress)"
        }

        Write-Host "[9/9] Demo passed. Session $sessionID remains available for inspection."
    }
    finally {
        if ($null -ne $document -and $null -ne $document.id) {
            try {
                Invoke-RestMethod -Method Delete -Uri "$BaseUrl/api/v1/documents/$($document.id)" -Headers $authHeaders | Out-Null
            }
            catch {
                Write-Warning "could not delete demo document: $($_.Exception.Message)"
            }
        }
        if ($null -ne $startedProcess -and -not $startedProcess.HasExited) {
            Stop-Process -Id $startedProcess.Id -Force
            $startedProcess.WaitForExit()
        }
        Pop-Location
    }
}
catch {
    if (Test-Path $apiStderr) {
        Write-Host "--- API stderr (tail) ---"
        Get-Content $apiStderr -Tail 30
    }
    throw
}
finally {
    Remove-Item -LiteralPath $temporaryRoot -Recurse -Force -ErrorAction SilentlyContinue
}
