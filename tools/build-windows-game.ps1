param(
    [string]$OutputDirectory = (Join-Path $PSScriptRoot '..\build'),
    [string]$CacheDirectory = (Join-Path $PSScriptRoot '..\.gocache')
)

$ErrorActionPreference = 'Stop'
$repoRoot = [System.IO.Path]::GetFullPath((Join-Path $PSScriptRoot '..'))
$outputRoot = [System.IO.Path]::GetFullPath($OutputDirectory)
$cacheRoot = [System.IO.Path]::GetFullPath($CacheDirectory)
$goPath = (Get-Command go.exe -ErrorAction Stop).Source
$zigPath = (Get-Command zig.exe -ErrorAction Stop).Source.Replace('\', '/')
$libCommand = Get-Command lib.exe -ErrorAction SilentlyContinue
if ($libCommand) {
    $libPath = $libCommand.Source
} else {
    $vswhere = Join-Path ${env:ProgramFiles(x86)} 'Microsoft Visual Studio\Installer\vswhere.exe'
    $install = & $vswhere -latest -products '*' -requires Microsoft.VisualStudio.Component.VC.Tools.x86.x64 -property installationPath
    if (-not $install) { throw 'Visual Studio x64 C++ tools were not found.' }
    $toolset = Get-ChildItem -LiteralPath (Join-Path $install 'VC\Tools\MSVC') -Directory |
        Sort-Object { [version]$_.Name } -Descending | Select-Object -First 1
    $libPath = Join-Path $toolset.FullName 'bin\Hostx64\x64\lib.exe'
}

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
    & $goPath build -mod=readonly -buildmode=c-shared -o (Join-Path $outputRoot 'frontage-game.dll') ./lib/game
    if ($LASTEXITCODE -ne 0) { throw 'Frontage game DLL build failed.' }
    $def = Join-Path $outputRoot 'frontage-game.def'
    $header = Get-Content -LiteralPath (Join-Path $outputRoot 'frontage-game.h') -Raw
    $exports = @([regex]::Matches($header, '(?m)^extern [^;\r\n]*?\b(Frontage[A-Za-z0-9_]*)\(') |
        ForEach-Object { '    ' + $_.Groups[1].Value })
    if ($exports.Count -eq 0) { throw 'The generated header has no Frontage game API exports.' }
    @('LIBRARY frontage-game.dll', 'EXPORTS') + $exports | Set-Content -LiteralPath $def -Encoding ascii
    & $libPath /nologo /machine:x64 ("/def:$def") ('/out:' + (Join-Path $outputRoot 'frontage-game.lib'))
    if ($LASTEXITCODE -ne 0) { throw 'Frontage game import library build failed.' }
    $env:CGO_ENABLED = '0'
    & $goPath build -mod=readonly -o (Join-Path $outputRoot 'frontage.exe') ./cmd/frontage
    if ($LASTEXITCODE -ne 0) { throw 'Frontage CLI build failed.' }
    Write-Host "Frontage CLI and game API built in $outputRoot"
} finally {
    Pop-Location
    foreach ($name in $names) { [Environment]::SetEnvironmentVariable($name, $previous[$name], 'Process') }
}
