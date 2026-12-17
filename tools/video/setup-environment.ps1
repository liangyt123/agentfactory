param(
    [switch]$Install,
    [string]$RuntimeRoot = "",
    [string]$FFmpegPath = "",
    [string]$NodePath = "",
    [string]$PythonPath = "",
    [string]$ModelPath = "",
    [string]$ACPConfig = "",
    [switch]$PassThru
)
$ErrorActionPreference = "Stop"

function Require-Command([string]$Name) {
    $cmd = Get-Command $Name -ErrorAction SilentlyContinue
    if (!$cmd) { throw "Missing required command '$Name'. Install it and reopen PowerShell; see docs/HYPERFRAMES.md." }
    return $cmd.Source
}

$null = Require-Command "go.exe"
$ffmpegCandidate = if ($FFmpegPath) { $FFmpegPath } elseif ($env:AF_FFMPEG_BIN) { $env:AF_FFMPEG_BIN } else { (Require-Command "ffmpeg.exe") }
if (Test-Path -LiteralPath $ffmpegCandidate -PathType Container) { $ffmpegCandidate = Join-Path $ffmpegCandidate "ffmpeg.exe" }
$ffmpeg = (Resolve-Path -LiteralPath $ffmpegCandidate).Path
$ffmpegDir = Split-Path -Parent $ffmpeg
$ffprobe = Join-Path $ffmpegDir "ffprobe.exe"
if (!(Test-Path -LiteralPath $ffprobe -PathType Leaf)) { $ffprobe = Require-Command "ffprobe.exe" }
$env:AF_FFMPEG_BIN = $ffmpeg
$env:AF_FFPROBE_BIN = (Resolve-Path -LiteralPath $ffprobe).Path
$env:PATH = $ffmpegDir + ";" + $env:PATH
$node = if ($NodePath) { (Resolve-Path -LiteralPath $NodePath).Path } else { Require-Command "node.exe" }
$env:PATH = (Split-Path -Parent $node) + ";" + $env:PATH
$npmCommand = Require-Command "npm.cmd"
$npmCLI = Join-Path (Split-Path -Parent $npmCommand) "node_modules/npm/bin/npm-cli.js"
if (!(Test-Path -LiteralPath $npmCLI -PathType Leaf)) { throw "npm CLI not found beside npm.cmd: $npmCLI" }
$null = Require-Command "nvidia-smi.exe"
$nodeVersion = (& $node --version | Out-String).Trim()
if ($nodeVersion -ne "v22.19.0") { throw "Expected Node v22.19.0, found $nodeVersion." }
if ($ACPConfig) {
    if (!(Test-Path -LiteralPath $ACPConfig -PathType Leaf)) { throw "ACP config not found: $ACPConfig" }
    $ACPConfig = (Resolve-Path -LiteralPath $ACPConfig).Path
}

if (!$RuntimeRoot) {
    $repo = (Resolve-Path (Join-Path $PSScriptRoot "../..")).Path
    $RuntimeRoot = Join-Path $repo "data/video-runtime"
}
$RuntimeRoot = [IO.Path]::GetFullPath($RuntimeRoot)
$env:AF_ASR_DEVICE = "cuda"
$env:AF_ASR_COMPUTE_TYPE = "float16"
$env:AF_HYPERFRAMES_TEMP_DIR = Join-Path $RuntimeRoot "tmp"
$env:HYPERFRAMES_EXTRACT_CACHE_DIR = Join-Path $RuntimeRoot "frames-cache"
$env:TEMP = $env:AF_HYPERFRAMES_TEMP_DIR
$env:TMP = $env:AF_HYPERFRAMES_TEMP_DIR
$env:HF_HOME = Join-Path $RuntimeRoot "hf-cache"
$env:npm_config_cache = Join-Path $RuntimeRoot "npm-cache"
$null = New-Item -ItemType Directory -Force -Path $env:AF_HYPERFRAMES_TEMP_DIR, $env:HYPERFRAMES_EXTRACT_CACHE_DIR
$null = New-Item -ItemType Directory -Force -Path $env:HF_HOME, $env:npm_config_cache
$Python = if ($PythonPath) { [IO.Path]::GetFullPath($PythonPath) } else { Join-Path $RuntimeRoot "venv/Scripts/python.exe" }
$ModelDir = if ($ModelPath) { [IO.Path]::GetFullPath($ModelPath) } else { Join-Path $RuntimeRoot "model" }
$HFHome = Join-Path $RuntimeRoot "hyperframes"
New-Item -ItemType Directory -Force -Path $RuntimeRoot | Out-Null

if (!$ModelPath -and !(Test-Path -LiteralPath (Join-Path $ModelDir "model.bin"))) {
    $cachedSnapshots = Join-Path $HOME ".cache/huggingface/hub/models--Systran--faster-whisper-small/snapshots"
    $cachedModels = @(Get-ChildItem -LiteralPath $cachedSnapshots -Directory -ErrorAction SilentlyContinue | Where-Object { Test-Path -LiteralPath (Join-Path $_.FullName "model.bin") -PathType Leaf })
    if ($cachedModels.Count -eq 1) {
        $ModelDir = $cachedModels[0].FullName
        $revisionReceipt = Join-Path $RuntimeRoot "model-revision.txt"
        Set-Content -LiteralPath $revisionReceipt -Value "Systran/faster-whisper-small $($cachedModels[0].Name)" -Encoding ascii
        Write-Host "Reusing existing model snapshot at immutable revision $($cachedModels[0].Name)."
    }
}

if ($Install) {
    if (!$PythonPath -and !(Test-Path -LiteralPath $Python)) {
        $basePython = Require-Command "python.exe"
        $baseVersion = (& $basePython --version 2>&1 | Out-String).Trim()
        if ($baseVersion -notmatch "^Python 3\.(12|13)\.") { throw "Install Python 3.12 or 3.13 first; found $baseVersion." }
        & $basePython -m venv (Join-Path $RuntimeRoot "venv")
        if ($LASTEXITCODE -ne 0) { throw "Python venv creation failed ($LASTEXITCODE)." }
    }
    & $Python -m pip install -r (Join-Path $PSScriptRoot "requirements-runtime.txt")
    if ($LASTEXITCODE -ne 0) { throw "ASR dependency installation failed ($LASTEXITCODE)." }
    if ((Test-Path -LiteralPath (Join-Path $ModelDir "model.bin")) -and !(Test-Path -LiteralPath (Join-Path $RuntimeRoot "model-revision.txt"))) {
        throw "Model files exist without a revision receipt. Preserve or move the model directory, then rerun -Install to restore it from a recorded immutable commit."
    }
    if (!(Test-Path -LiteralPath (Join-Path $ModelDir "model.bin"))) {
        & $Python -c "from huggingface_hub import HfApi, snapshot_download; from pathlib import Path; import sys; repo='Systran/faster-whisper-small'; rev=HfApi().model_info(repo).sha; assert len(rev)==40; root=Path(sys.argv[1]); snapshot_download(repo_id=repo, revision=rev, local_dir=str(root)); (root.parent/'model-revision.txt').write_text(repo+' '+rev+chr(10))" $ModelDir
        if ($LASTEXITCODE -ne 0) { throw "Pinned multilingual ASR model download failed ($LASTEXITCODE)." }
    }
    $null = New-Item -ItemType Directory -Force -Path $HFHome
    & $node $npmCLI install --prefix $HFHome "hyperframes@0.10.30"
    if ($LASTEXITCODE -ne 0) { throw "HyperFrames installation failed ($LASTEXITCODE)." }
}

if (!(Test-Path -LiteralPath $Python -PathType Leaf)) { throw "Python environment missing. Run: .\tools\video\setup-environment.ps1 -Install" }
if (!(Test-Path -LiteralPath (Join-Path $ModelDir "model.bin") -PathType Leaf)) { throw "ASR model missing. Run setup with -Install." }
if (!(Test-Path -LiteralPath (Join-Path $RuntimeRoot "model-revision.txt") -PathType Leaf)) { throw "ASR model revision receipt missing; model provenance is unknown." }
$asrCheck = & $Python -c "import faster_whisper, av, ctranslate2; from faster_whisper import WhisperModel; import sys; m=WhisperModel(sys.argv[1], device='cpu', compute_type='int8', local_files_only=True); assert m.model.is_multilingual; print(ctranslate2.get_cuda_device_count())" $ModelDir
if ($LASTEXITCODE -ne 0) { throw "ASR offline load check failed ($LASTEXITCODE)." }
$cudaDevices = 0
if (![int]::TryParse(($asrCheck | Select-Object -Last 1), [ref]$cudaDevices) -or $cudaDevices -lt 1) {
    throw "ASR runtime cannot see a CUDA device. Install the NVIDIA driver and CUDA/cuDNN runtime required by CTranslate2, then rerun setup."
}

$manifest = Join-Path $HFHome "node_modules/hyperframes/package.json"
if (!(Test-Path -LiteralPath $manifest -PathType Leaf)) { throw "HyperFrames missing. Run setup with -Install." }
$pkg = Get-Content -LiteralPath $manifest -Raw | ConvertFrom-Json
if ($pkg.version -ne "0.10.30") { throw "HyperFrames version mismatch: expected 0.10.30, found $($pkg.version)." }
$bin = if ($pkg.bin -is [string]) { $pkg.bin } else { $pkg.bin.hyperframes }
$entry = (Resolve-Path -LiteralPath (Join-Path (Split-Path -Parent $manifest) $bin)).Path
& $node $entry browser ensure
if ($LASTEXITCODE -ne 0) { throw "HyperFrames browser check/install failed ($LASTEXITCODE)." }

$gpu = (& nvidia-smi.exe --query-gpu=name,memory.total --format=csv,noheader | Out-String).Trim()
if ($LASTEXITCODE -ne 0 -or $gpu -notmatch "NVIDIA") { throw "NVIDIA GPU unavailable; nvidia-smi reported: $gpu" }
$ffmpegInfo = (& $env:AF_FFMPEG_BIN -hide_banner -encoders 2>&1 | Out-String)
if ($ffmpegInfo -notmatch "libx264") { throw "ffmpeg lacks libx264; install a full Windows FFmpeg build." }

Write-Host "Video environment ready"
Write-Host "Runtime: $RuntimeRoot"
Write-Host "Python: $Python"
Write-Host "Model revision: $((Get-Content (Join-Path $RuntimeRoot 'model-revision.txt') -Raw).Trim())"
Write-Host "Node: $(& $node --version); HyperFrames: $($pkg.version)"
Write-Host "NVIDIA GPU: $gpu; CUDA devices visible to ASR: $cudaDevices"
Write-Host "FFmpeg: $env:AF_FFMPEG_BIN (libx264 available)"
if ($ACPConfig) { Write-Host "ACP config: $ACPConfig (path only; contents not displayed)" }
else { Write-Host "ACP config: not supplied; external-agent production is not ready" }

if ($PassThru) {
    [pscustomobject]@{
        PSTypeName = "AgentFactory.VideoEnvironment"
        ModelDir = $ModelDir
        Python = $Python
    }
}
