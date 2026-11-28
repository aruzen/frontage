param(
    [string]$OutputDirectory = (Join-Path $PSScriptRoot '..\build'),
    [string]$CacheDirectory = (Join-Path $PSScriptRoot '..\..\.gocache'),
    [string]$ZigPath = ''
)
$ErrorActionPreference = 'Stop'
$samplegameRoot = [System.IO.Path]::GetFullPath((Join-Path $PSScriptRoot '..'))
$repositoryRoot = [System.IO.Path]::GetFullPath((Join-Path $samplegameRoot '..'))
$outputRoot = [System.IO.Path]::GetFullPath($OutputDirectory)
$cacheRoot = [System.IO.Path]::GetFullPath($CacheDirectory)
if (-not (Test-Path -LiteralPath (Join-Path $repositoryRoot 'go.mod'))) { throw 'Run this script from the samplegame directory of a Frontage checkout.' }
if (-not $ZigPath) { $ZigPath = (Get-Command zig -ErrorAction Stop).Source }
$goPath = (Get-Command go -ErrorAction Stop).Source
$libCommand = Get-Command lib.exe -ErrorAction SilentlyContinue
if ($libCommand) {
    $libPath = $libCommand.Source
} else {
    $vswhere = Join-Path ${env:ProgramFiles(x86)} 'Microsoft Visual Studio\Installer\vswhere.exe'
    $installation = & $vswhere -latest -products '*' -requires Microsoft.VisualStudio.Component.VC.Tools.x86.x64 -property installationPath
    if (-not $installation) { throw 'Visual Studio x64 C++ tools were not found.' }
    $toolset = Get-ChildItem -LiteralPath (Join-Path $installation 'VC\Tools\MSVC') -Directory | Sort-Object Name -Descending | Select-Object -First 1
    $libPath = Join-Path $toolset.FullName 'bin\Hostx64\x64\lib.exe'
}
New-Item -ItemType Directory -Path $outputRoot,$cacheRoot -Force | Out-Null
$names = @('CGO_ENABLED','CC','CXX','GOCACHE','ZIG_GLOBAL_CACHE_DIR','ZIG_LOCAL_CACHE_DIR','GOOS','GOARCH')
$previous = @{}
foreach ($name in $names) { $previous[$name] = [Environment]::GetEnvironmentVariable($name, 'Process') }
Push-Location $samplegameRoot
try {
    $env:CGO_ENABLED = '1'
    $compiler = $ZigPath.Replace('\','/')
    $env:CC = '"' + $compiler + '" cc -target x86_64-windows-gnu'
    $env:CXX = '"' + $compiler + '" c++ -target x86_64-windows-gnu'
    $env:GOCACHE = $cacheRoot
    $env:ZIG_GLOBAL_CACHE_DIR = Join-Path $cacheRoot 'zig-global'
    $env:ZIG_LOCAL_CACHE_DIR = Join-Path $cacheRoot 'zig-local'
    $env:GOOS = 'windows'
    $env:GOARCH = 'amd64'
    & $goPath build -mod=readonly -buildmode=c-shared -o (Join-Path $outputRoot 'frontage-client.dll') ./lib/client/io
    if ($LASTEXITCODE -ne 0) { throw 'Go client DLL build failed.' }
    $header = Get-Content -LiteralPath (Join-Path $outputRoot 'frontage-client.h') -Raw
    $exports = [regex]::Matches($header, '(?m)^extern [^;\r\n]*?\b([A-Z][A-Za-z0-9_]*)\(') |
        ForEach-Object { $_.Groups[1].Value } | Sort-Object -Unique
    if ($exports -notcontains 'CreateSampleGame') { throw 'The generated header does not contain the sample-game API.' }
    @('LIBRARY frontage-client.dll','EXPORTS') + @($exports | ForEach-Object { '    ' + $_ }) |
        Set-Content -LiteralPath (Join-Path $outputRoot 'frontage-client.def') -Encoding ascii
    & $libPath /nologo /machine:x64 ('/def:' + (Join-Path $outputRoot 'frontage-client.def')) ('/out:' + (Join-Path $outputRoot 'frontage-client.lib'))
    if ($LASTEXITCODE -ne 0) { throw 'MSVC import library generation failed.' }
    & $goPath build -mod=readonly -o (Join-Path $outputRoot 'sample-game.exe') ./cmd/sample-game
    if ($LASTEXITCODE -ne 0) { throw 'Sample-game CLI build failed.' }
    Write-Host "Sample-game C API and CLI: $outputRoot"
} finally {
    Pop-Location
    foreach ($name in $names) { [Environment]::SetEnvironmentVariable($name, $previous[$name], 'Process') }
}
