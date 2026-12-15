# Exercise the actual launcher without requiring CUDA, a model or a live reviewer.
$ErrorActionPreference = "Stop"
$work = Join-Path ([IO.Path]::GetTempPath()) ("af-launcher-" + [guid]::NewGuid())
$tools = Join-Path $work "tools/video"
$launcher = Join-Path $tools "produce.ps1"
$oldTemp, $oldTmp, $oldTmpDir = $env:TEMP, $env:TMP, $env:TMPDIR
try {
    $null = [IO.Directory]::CreateDirectory($tools)
    $env:TEMP = $env:TMP = $env:TMPDIR = $work
    Copy-Item -LiteralPath (Join-Path $PSScriptRoot "produce.ps1") -Destination $launcher
    # Setup selected an existing snapshot, not the default RuntimeRoot/model.
    # Model installer output must not be confused with the return record.
    $snapshot = Join-Path $work "cached model"
    $null = [IO.Directory]::CreateDirectory($snapshot)
    Set-Content -LiteralPath (Join-Path $tools "setup-environment.ps1") -Value @'
param([string]$RuntimeRoot, [switch]$PassThru)
"installer stdout"
if ($PassThru) {
    [pscustomobject]@{ PSTypeName = "AgentFactory.VideoEnvironment"; ModelDir = (Join-Path $RuntimeRoot "cached model"); Python = (Join-Path $RuntimeRoot "python.exe") }
}
"another installer line"
'@
    $source = Join-Path $work "sample.mp4"
    $python = Join-Path $work "python.exe"
    Set-Content -LiteralPath $source -Value "fixture"
    Set-Content -LiteralPath $python -Value "fixture"
    $options = @{ Source = $source; RuntimeRoot = $work; PrepareOnly = $true }

    function go {
        $index = [array]::IndexOf($args, "-output")
        if ($index -lt 0) { throw "No output argument" }
        $dest = $args[$index + 1]
        $modelIndex = [array]::IndexOf($args, "-model-dir")
        $pythonIndex = [array]::IndexOf($args, "-python")
        if ($modelIndex -lt 0 -or $args[$modelIndex+1] -ne $snapshot) { throw "Verified cached model was not forwarded" }
        if ($pythonIndex -lt 0 -or $args[$pythonIndex+1] -ne (Join-Path $work "python.exe")) { throw "Verified Python was not forwarded" }
        if (Test-Path -LiteralPath $dest) { throw "Launcher pre-created output before video-produce" }
        if ((Split-Path -Leaf $dest) -eq "startup") {
            $global:LASTEXITCODE = 23
            "fixture startup failed"
            return
        }
        $null = [IO.Directory]::CreateDirectory($dest)
        Set-Content -LiteralPath (Join-Path $dest "run.json") -Value "{}"
        $global:LASTEXITCODE = 0
        "fixture ran"
    }

    $run = Join-Path $work "new output"
    & $launcher @options -Output $run
    $log = Join-Path $run "production.log"
    if ((Get-Content -LiteralPath $log -Raw) -notmatch "fixture ran") { throw "Successful run log lost" }
    $refused = $false
    try { & $launcher @options -Output $run } catch { $refused = $true }
    if (!$refused -or (Get-Content -LiteralPath $log -Raw) -notmatch "fixture ran") { throw "Existing run changed" }

    $bad = Join-Path $work "startup"
    $message = (& $launcher @options -Output $bad 3>&1 | Out-String)
    if ($LASTEXITCODE -ne 23 -or (Test-Path -LiteralPath $bad)) { throw "Failed startup changed exit code or created output" }
    if ($message -notmatch 'Log: ([^\r\n]+)') { throw "Failed startup did not report a log" }
    if ((Get-Content -LiteralPath $Matches[1].Trim() -Raw) -notmatch "fixture startup failed") { throw "Startup log lost" }
    $global:LASTEXITCODE = 0
    Write-Host "Video launcher output ownership and logs passed."
} finally {
    $env:TEMP, $env:TMP, $env:TMPDIR = $oldTemp, $oldTmp, $oldTmpDir
    if (Test-Path -LiteralPath $work) { Remove-Item -LiteralPath $work -Recurse -Force }
}
