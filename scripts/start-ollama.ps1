param(
    [string]$InstallRoot = "D:\Ollama",
    [string]$ModelRoot = "D:\ollama_models",
    [string]$HostAddress = "127.0.0.1:11434",
    [string]$Model = "qwen3-embedding:0.6b",
    [switch]$PullModel
)

$ErrorActionPreference = "Stop"

$ollamaExe = Join-Path $InstallRoot "ollama.exe"
if (-not (Test-Path -LiteralPath $ollamaExe -PathType Leaf)) {
    throw "Ollama executable not found at $ollamaExe"
}
if (-not (Test-Path -LiteralPath $ModelRoot -PathType Container)) {
    New-Item -ItemType Directory -Path $ModelRoot | Out-Null
}

$env:OLLAMA_MODELS = $ModelRoot
$env:OLLAMA_HOST = $HostAddress
[Environment]::SetEnvironmentVariable("OLLAMA_MODELS", $ModelRoot, "User")

$baseURL = "http://$HostAddress"
$running = $false
try {
    $null = Invoke-RestMethod -Uri "$baseURL/api/version" -TimeoutSec 2
    $running = $true
} catch {
    $running = $false
}

if (-not $running) {
    $stdout = Join-Path $InstallRoot "server.stdout.log"
    $stderr = Join-Path $InstallRoot "server.stderr.log"
    Start-Process -FilePath $ollamaExe -ArgumentList "serve" -WindowStyle Hidden `
        -RedirectStandardOutput $stdout -RedirectStandardError $stderr

    $deadline = (Get-Date).AddSeconds(30)
    do {
        Start-Sleep -Milliseconds 500
        try {
            $null = Invoke-RestMethod -Uri "$baseURL/api/version" -TimeoutSec 2
            $running = $true
        } catch {
            $running = $false
        }
    } while (-not $running -and (Get-Date) -lt $deadline)

    if (-not $running) {
        throw "Ollama did not become ready. Check $stderr"
    }
}

$models = & $ollamaExe list
if ($LASTEXITCODE -ne 0) {
    throw "Unable to list Ollama models"
}
if (($models -join "`n") -notmatch [regex]::Escape($Model)) {
    if (-not $PullModel) {
        throw "Model $Model is missing. Re-run this script with -PullModel."
    }
    & $ollamaExe pull $Model
    if ($LASTEXITCODE -ne 0) {
        throw "Failed to pull model $Model"
    }
}

$version = Invoke-RestMethod -Uri "$baseURL/api/version" -TimeoutSec 5
Write-Host "Ollama $($version.version) is ready at $baseURL"
Write-Host "Embedding model: $Model"
Write-Host "Model directory: $ModelRoot"
