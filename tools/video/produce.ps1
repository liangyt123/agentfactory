param(
    [Parameter(Mandatory=$true)][string]$Source,
    [string]$Output,
    [string]$Title = "",
    [ValidateSet("full","panel","explain","full-large-caption","panel-large-caption","explain-large-caption","explain-semantic","explain-semantic-large-caption","runtime")][string]$Layout = "explain",
    [ValidateSet("pauses","keep","reviewed","runtime")][string]$Cuts = "pauses",
    [string]$ModelDir,
    [string]$Python,
    [string]$HyperFramesHome = (Join-Path $HOME "hf-provider"),
    [switch]$AutoAssets,
    [switch]$AssetMotion,
    [string]$AssetLibrary,
    [string]$AssetModel,
    [string]$AssetCommonsUserAgent,
    [ValidateSet("comfyui","images-api")][string]$AssetImageProvider,
    [string]$AssetImageEndpoint,
    [string]$AssetImageModel,
    [ValidateRange(1,8)][int]$AssetImageMaxCalls = 3,
    [switch]$AssetImageLocalCaptions,
    [string]$Plan,
    [string]$Approval,
    [switch]$PrepareOnly
)
$ErrorActionPreference = "Stop"
$repo = (Resolve-Path (Join-Path $PSScriptRoot "../..")).Path
$sourcePath = (Resolve-Path -LiteralPath $Source).Path
if (!$Output) { $Output = Join-Path $repo ("data/outputs/video-" + (Get-Date -Format "yyyyMMdd-HHmmss")) }
if (![IO.Path]::IsPathRooted($Output)) { $Output = Join-Path (Get-Location).Path $Output }
if ($Plan) { $Plan = (Resolve-Path -LiteralPath $Plan).Path }
if ($Approval) { $Approval = (Resolve-Path -LiteralPath $Approval).Path }
if (!$ModelDir) {
    $snapshots = Join-Path $HOME ".cache/huggingface/hub/models--Systran--faster-whisper-small/snapshots"
    $found = @(Get-ChildItem -LiteralPath $snapshots -Directory -ErrorAction SilentlyContinue | Where-Object { Test-Path -LiteralPath (Join-Path $_.FullName "model.bin") -PathType Leaf })
    if ($found.Count -ne 1) { throw "Specify -ModelDir for an already installed faster-whisper model (model.bin). No model is downloaded." }
    $ModelDir = $found[0].FullName
}
$ModelDir = (Resolve-Path -LiteralPath $ModelDir).Path
if (!$Python) {
    $existing = Join-Path $HOME ".workbuddy/binaries/python/envs/py312/Scripts/python.exe"
    if (Test-Path -LiteralPath $existing -PathType Leaf) { $Python = $existing }
    else { $Python = (Get-Command python.exe -ErrorAction Stop).Source }
}
& $Python -c "import faster_whisper"
if ($LASTEXITCODE -ne 0) { throw "faster-whisper is not installed in the selected Python." }
$null = Get-Command go,ffmpeg,ffprobe -ErrorAction Stop
$arguments = @("run", ".", "video-produce", "-source", $sourcePath, "-output", $Output, "-model-dir", $ModelDir, "-python", $Python, "-layout", $Layout, "-cuts", $Cuts)
if ($Title) { $arguments += @("-title", $Title) }
if ($AutoAssets) { $arguments += "-auto-assets" }
if ($AssetMotion) { $arguments += "-asset-motion" }
if ($AssetLibrary) { $arguments += @("-asset-library", (Resolve-Path -LiteralPath $AssetLibrary).Path) }
if ($AssetModel) { $arguments += @("-asset-model", $AssetModel, "-asset-max-calls", "8") }
if ($AssetCommonsUserAgent) { $arguments += @("-asset-commons-user-agent", $AssetCommonsUserAgent) }
if ($AssetImageProvider) {
    if (!$AssetImageEndpoint -or !$AssetImageModel) { throw "Configure AssetImageEndpoint and AssetImageModel for image generation." }
    $arguments += @("-asset-image-provider", $AssetImageProvider, "-asset-image-endpoint", $AssetImageEndpoint, "-asset-image-model", $AssetImageModel, "-asset-image-max-calls", "$AssetImageMaxCalls")
} elseif ($AssetImageEndpoint -or $AssetImageModel -or $AssetImageLocalCaptions) {
    throw "Image options require AssetImageProvider."
}
if ($AssetImageLocalCaptions) { $arguments += "-asset-image-local-captions" }
if ($Plan) { $arguments += @("-plan", $Plan) }
if ($Approval) { $arguments += @("-approval", $Approval) }
if ($PrepareOnly) { $arguments += "-prepare-only" }
else {
    $node = (Get-Command node.exe -ErrorAction Stop).Source
    $manifest = Join-Path $HyperFramesHome "node_modules/hyperframes/package.json"
    if (!(Test-Path -LiteralPath $manifest -PathType Leaf)) {
        throw "Install HyperFrames once: npm install --prefix '$HyperFramesHome' hyperframes@0.10.30"
    }
    $pkg = Get-Content -LiteralPath $manifest -Raw | ConvertFrom-Json
    if ($pkg.version -ne "0.10.30") { throw "Expected HyperFrames 0.10.30." }
    $bin = if ($pkg.bin -is [string]) { $pkg.bin } else { $pkg.bin.hyperframes }
    if (!$bin) { throw "Cannot resolve installed HyperFrames bin." }
    $entry = (Resolve-Path -LiteralPath (Join-Path (Split-Path -Parent $manifest) $bin)).Path
    $arguments += @("-hf-executable", $node, "-hf-entry", $entry, "-execute")
}
Push-Location $repo
try {
    & go @arguments
    $result = $LASTEXITCODE
} finally {
    Pop-Location
}
if ($result -ne 0) { throw "Production stopped (exit $result). Inspect $Output/run.json and the local project/logs." }
Write-Host "Run directory: $Output"
