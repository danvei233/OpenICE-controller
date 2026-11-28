# Run on the target desktop OS. Build both platforms' plugin images, then pack a native desktop release.
[CmdletBinding()]
param([switch] $SkipFrontend)
$ErrorActionPreference = 'Stop'
$PSNativeCommandUseErrorActionPreference = $true
$root = Split-Path -Parent $PSScriptRoot
Push-Location $root
try {
    if (-not $SkipFrontend) {
        Push-Location web
        try { npm ci; npm run build } finally { Pop-Location }
    }
    $native = (go env GOHOSTOS).Trim()
    if ($native -notin 'windows','linux') { throw "Release target: Windows or Linux" }
    $arch = (go env GOHOSTARCH).Trim()
    if ($arch -ne 'amd64') { throw "This release profile targets amd64" }
    $out = Join-Path $root "release/${native}_amd64"
    $pack = Join-Path $out 'plugin'
    $scratch = Join-Path $root 'tmp/release-tools'
    New-Item -ItemType Directory -Force $pack,$scratch | Out-Null
    $ext = if ($native -eq 'windows') { '.exe' } else { '' }
    $tool = Join-Path $scratch "icepack$ext"
    go build -o $tool ./cmd/icepack
    foreach ($sample in 'provider','consumer') {
        $images = @()
        foreach ($os in 'windows','linux') {
            $env:GOOS=$os; $env:GOARCH='amd64'; $env:CGO_ENABLED='0'
            $imagePath = Join-Path $scratch "$sample-$os"
            go build -trimpath -ldflags '-s -w' -o $imagePath "./examples/$sample"
            $images += @('-bin', "${os}_amd64=$imagePath")
        }
        & $tool -manifest "examples/$sample/manifest.json" -out "$pack/$sample.zip" @images
    }
    $env:GOOS=$native
    if ($native -eq 'windows') {
        go build -trimpath -tags production -ldflags '-s -w -H windowsgui' -o "$out/openice.exe" ./cmd/openice
    } else {
        $env:CGO_ENABLED='1'
        go build -trimpath -tags 'production,webkit2_41' -ldflags '-s -w' -o "$out/openice" ./cmd/openice
        chmod +x "$out/openice"
    }
    python scripts/package_dist.py "${native}_amd64" --samples $pack
} finally { Pop-Location }
