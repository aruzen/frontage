param([string]$OutputDirectory = (Join-Path $PSScriptRoot '..\build'))

$ErrorActionPreference = 'Stop'
$repoRoot = [System.IO.Path]::GetFullPath((Join-Path $PSScriptRoot '..'))
$outputRoot = [System.IO.Path]::GetFullPath($OutputDirectory)
$compiler = (Get-Command cl.exe -ErrorAction Stop).Source
$replay = Join-Path $outputRoot 'frontage-game-replay.exe'
$cli = Join-Path $outputRoot 'frontage.exe'
$source = Join-Path $repoRoot 'lib\game\testdata\replay.cpp'
$object = Join-Path $outputRoot 'frontage-game-replay.obj'
$library = Join-Path $outputRoot 'frontage-game.lib'

& $compiler /nologo /W4 /WX /std:c++20 /EHsc /MD ("/I$outputRoot") $source ("/Fo$object") ("/Fe$replay") /link $library
if ($LASTEXITCODE -ne 0) { throw 'MSVC replay client build failed.' }

$encodingBefore = [Console]::OutputEncoding
try {
    [Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)
    foreach ($mode in @('story', 'ctf')) {
        $commands = @('invalid command') + @(Get-Content -LiteralPath (Join-Path $repoRoot "cmd\frontage\testdata\$mode-seed42.txt"))
        $cliStates = @($commands | & $cli -mode $mode -seed 42 -json)
        if ($LASTEXITCODE -ne 0) { throw "CLI replay failed for $mode." }
        $dllStates = @($commands | & $replay $mode)
        if ($LASTEXITCODE -ne 0) { throw "DLL replay failed for $mode." }
        if ($cliStates.Count -ne $commands.Count + 1 -or $dllStates.Count -ne $cliStates.Count) {
            throw "Unexpected replay length for $mode."
        }
        for ($i = 0; $i -lt $cliStates.Count; $i++) {
            if ($cliStates[$i] -cne $dllStates[$i]) { throw "CLI/DLL mismatch for $mode at response $i." }
            $response = $dllStates[$i] | ConvertFrom-Json
            if ($response.ok -ne ($i -ne 1)) { throw "Unexpected result for $mode at response $i." }
        }
        $first = ($dllStates[0] | ConvertFrom-Json).state | ConvertTo-Json -Depth 30 -Compress
        $rejected = ($dllStates[1] | ConvertFrom-Json).state | ConvertTo-Json -Depth 30 -Compress
        if ($first -cne $rejected) { throw "Rejected command changed $mode state." }
        $last = ($dllStates[-1] | ConvertFrom-Json).state
        $expectedPhase = if ($mode -eq 'story') { 'won' } else { 'ended' }
        if ($last.phase -ne $expectedPhase -or $last.battle.winner -ne 0) { throw "Replay did not reach the expected $mode finish." }
        Write-Host "$mode replay verified ($($commands.Count) commands, CLI and MSVC DLL)"
    }
} finally {
    [Console]::OutputEncoding = $encodingBefore
}
