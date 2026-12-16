param(
    [string]$OutputDirectory = (Join-Path $PSScriptRoot '..\build'),
    [string]$CacheDirectory = (Join-Path $PSScriptRoot '..\.gocache')
)

# Builds frontage-rl.dll, the training environment loaded by rl/frontage_rl.
$ErrorActionPreference = 'Stop'
$repoRoot = [System.IO.Path]::GetFullPath((Join-Path $PSScriptRoot '..'))
$outputRoot = [System.IO.Path]::GetFullPath($OutputDirectory)
$cacheRoot = [System.IO.Path]::GetFullPath($CacheDirectory)
$goPath = (Get-Command go.exe -ErrorAction Stop).Source
$zigPath = (Get-Command zig.exe -ErrorAction Stop).Source.Replace('\', '/')

New-Item -ItemType Directory -Force -Path $outputRoot,$cacheRoot | Out-Null
$names = @('CGO_ENABLED','CC','GOCACHE','ZIG_GLOBAL_CACHE_DIR','ZIG_LOCAL_CACHE_DIR','GOOS','GOARCH')
$previous = @{}
foreach ($name in $names) { $previous[$name] = [Environment]::GetEnvironmentVariable($name, 'Process') }
Push-Location $repoRoot
try {
    $env:GOOS = 'windows'
    $env:GOARCH = 'amd64'
    $env:GOCACHE = $cacheRoot
    $env:ZIG_GLOBAL_CACHE_DIR = Join-Path $cacheRoot 'zig-global'
    $env:ZIG_LOCAL_CACHE_DIR = Join-Path $cacheRoot 'zig-local'
    $env:CGO_ENABLED = '1'
    $env:CC = '"' + $zigPath + '" cc -target x86_64-windows-gnu'
    & $goPath build -mod=readonly -buildmode=c-shared -o (Join-Path $outputRoot 'frontage-rl.dll') ./lib/rl
    if ($LASTEXITCODE -ne 0) { throw 'Frontage RL environment build failed.' }
    Write-Host "Frontage RL environment built in $outputRoot"
} finally {
    Pop-Location
    foreach ($name in $names) { [Environment]::SetEnvironmentVariable($name, $previous[$name], 'Process') }
}
