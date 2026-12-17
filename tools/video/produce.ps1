param(
    [Parameter(Mandatory=$true)][string]$Source,
    [string]$Template = "",
    [string]$Output,
    [string]$Title = "",
    [ValidateSet("full","panel","explain","full-large-caption","panel-large-caption","explain-large-caption","explain-semantic","explain-semantic-large-caption","runtime")][string]$Layout = "explain",
    [ValidateSet("pauses","keep","reviewed","runtime","autonomous")][string]$Cuts = "pauses",
    [string]$ModelDir,
    [string]$Python,
    [string]$RuntimeRoot = "",
    [string]$FFmpegPath = "",
    [string]$NodePath = "",
    [switch]$InstallEnvironment,
    [string]$ACPConfig = "",
    [string]$ResumeFrom = "",
    [ValidateSet("external","local")][string]$DecisionProvider = "external",
    [ValidateRange(1,15)][int]$DecisionWaitMinutes = 15,
    [switch]$SkipCaptionAudioReview,
    [switch]$AllowUnverifiedASRCandidate,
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
if (!$RuntimeRoot) { $RuntimeRoot = Join-Path $repo "data/video-runtime" }
$setupArgs = @{ RuntimeRoot = $RuntimeRoot }
if ($FFmpegPath) { $setupArgs.FFmpegPath = $FFmpegPath }
if ($NodePath) { $setupArgs.NodePath = $NodePath }
if ($Python) { $setupArgs.PythonPath = $Python }
if ($ModelDir) { $setupArgs.ModelPath = $ModelDir }
if ($ACPConfig) { $setupArgs.ACPConfig = $ACPConfig }
if ($InstallEnvironment) { $setupArgs.Install = $true }
$setup = Join-Path $PSScriptRoot "setup-environment.ps1"
# Reuse the environment setup actually verified, including any cached model.
# Installers may also write to stdout; only accept the typed setup record.
$runtime = @(& $setup @setupArgs -PassThru | ForEach-Object {
    if ($_.PSTypeNames -contains "AgentFactory.VideoEnvironment") { $_ } else { Write-Host $_ }
})
if ($runtime.Count -ne 1) { throw "Expected exactly one verified video environment." }
$RuntimeRoot = [IO.Path]::GetFullPath($RuntimeRoot)
$ModelDir = $runtime[0].ModelDir
$Python = $runtime[0].Python
$HyperFramesHome = Join-Path $RuntimeRoot "hyperframes"
if (!$Output) { $Output = Join-Path $repo ("data/outputs/video-" + (Get-Date -Format "yyyyMMdd-HHmmss")) }
if (![IO.Path]::IsPathRooted($Output)) { $Output = Join-Path (Get-Location).Path $Output }
if ($Plan) { $Plan = (Resolve-Path -LiteralPath $Plan).Path }
if ($Approval) { $Approval = (Resolve-Path -LiteralPath $Approval).Path }
$templatePath = ""
if ($Template) { $templatePath = (Resolve-Path -LiteralPath $Template).Path }
$ModelDir = (Resolve-Path -LiteralPath $ModelDir).Path
$Python = (Resolve-Path -LiteralPath $Python).Path
$arguments = @("run", ".", "video-produce", "-source", $sourcePath, "-output", $Output, "-model-dir", $ModelDir, "-python", $Python, "-layout", $Layout, "-cuts", $Cuts)
if ($templatePath) { $arguments += @("-template", $templatePath) }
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
if ($ResumeFrom) { $arguments += @("-resume-from", (Resolve-Path -LiteralPath $ResumeFrom).Path) }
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
    $arguments += @("-decision-provider", $DecisionProvider, "-decision-wait", "${DecisionWaitMinutes}m")
    if ($ACPConfig) { $arguments += @("-decision-mcp", (Resolve-Path -LiteralPath $ACPConfig).Path) }
    if ($SkipCaptionAudioReview) { $arguments += "-skip-caption-audio-review" }
    if ($AllowUnverifiedASRCandidate) { $arguments += "-allow-unverified-asr-candidate" }
}

# Only video-produce may create the output directory. Until it succeeds,
# keep the log separate so a failed launch cannot alter an existing run.
if (Test-Path -LiteralPath $Output) { throw "Choose a fresh output directory: $Output" }
$log = [IO.Path]::GetTempFileName()
Push-Location $repo
try {
    $PSNativeCommandUseErrorActionPreference = $false
    & go @arguments 2>&1 | Tee-Object -LiteralPath $log
    $result = $LASTEXITCODE
} finally {
    Pop-Location
}
if ($result -ne 0) {
    Write-Warning "Production stopped (exit $result). Log: $log"
    exit $result
}
[IO.File]::Move($log, (Join-Path $Output "production.log"))
Write-Host "Run directory: $Output"
