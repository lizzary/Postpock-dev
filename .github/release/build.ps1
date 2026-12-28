#Requires -Version 7
[CmdletBinding()]
param(
    [string]$Tag,
    [string]$OutputDir = (Join-Path ([IO.Path]::GetTempPath()) 'PostPock-release')
)

$ErrorActionPreference = 'Stop'
$backend = (Resolve-Path -LiteralPath "$PSScriptRoot\..\..\package\backend").Path
$tags = 'sqlite_fts5,sqlite_vec1,sqlite_dbstat'
$out = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($OutputDir)
$version = if ($Tag) { $Tag -creplace '^v', '' } else { (Get-Content -LiteralPath "$backend\VERSION" -Raw).Trim() }
if ($version -cnotmatch '^[0-9]+\.[0-9]+\.[0-9]+(?:-[0-9a-zA-Z-]+(?:\.[0-9a-zA-Z-]+)*)?(?:\+[0-9a-zA-Z-]+(?:\.[0-9a-zA-Z-]+)*)?$') {
    throw 'Use a version such as v1.2.3 or v1.2.3-rc.1'
}

function Invoke-Go {
    & go @args
    if ($LASTEXITCODE -ne 0) { throw "go $($args[0]) failed (exit $LASTEXITCODE)" }
}

$previousOS, $previousArch, $previousCgo = $env:GOOS, $env:GOARCH, $env:CGO_ENABLED
$previousProgramDir = $env:POSTPOCK_TEST_PROGRAM_DIR
$temp = (Get-Item -LiteralPath ([IO.Path]::GetTempPath())).FullName.TrimEnd('\')
$work = Join-Path $temp ('postpock-build-' + [Guid]::NewGuid().ToString('N'))
$program = Join-Path $work 'PostPock'
Push-Location $backend
try {
    $env:GOOS = 'windows'
    $env:GOARCH = 'amd64'
    $env:CGO_ENABLED = '1'
    $goRoot = Invoke-Go env GOROOT
    $unformatted = & (Join-Path $goRoot 'bin\gofmt.exe') -l version.go cmd internal
    if ($LASTEXITCODE -ne 0 -or $unformatted) { throw "Check gofmt: $unformatted" }

    # Use the same freshly verified dependencies for tests and the ZIP.
    [void][IO.Directory]::CreateDirectory($program)
    & "$PSScriptRoot\prepare-ffmpeg.ps1" -ProgramDir $program
    & "$PSScriptRoot\prepare-onnx.ps1" -ProgramDir $program
    & "$PSScriptRoot\prepare-vcredist.ps1" -ProgramDir $program
    $env:POSTPOCK_TEST_PROGRAM_DIR = $program
    Invoke-Go vet -mod=readonly -tags $tags ./...
    Invoke-Go test -mod=readonly -tags $tags -p 2 -count=1 ./...
    Invoke-Go test -mod=readonly -tags $tags -p 2 -race -count=1 ./...
    Invoke-Go build -mod=readonly -tags $tags -trimpath -buildvcs=false -ldflags "-s -w -X postpock.version=$version" -o "$program\postpock.exe" ./cmd/postpock

    & "$PSScriptRoot\package-assets.ps1" -Work $work -ProgramDir $program -Tags $tags
    Copy-Item -LiteralPath "$PSScriptRoot\RELEASE.txt" -Destination $program
    $name = "PostPock-$version-windows-amd64.zip"
    $zip = Join-Path $work $name
    [IO.Compression.ZipFile]::CreateFromDirectory($program, $zip, 'Optimal', $true)
    & "$PSScriptRoot\test-release.ps1" -Archive $zip -Version $version -Destination "$work\smoke"
    $hash = (Get-FileHash -LiteralPath $zip -Algorithm SHA256).Hash.ToLowerInvariant()
    "$hash  $name" | Set-Content -LiteralPath "$zip.sha256" -Encoding ascii
    [void][IO.Directory]::CreateDirectory($out)
    [IO.File]::Move($zip, "$out\$name", $true)
    [IO.File]::Move("$zip.sha256", "$out\$name.sha256", $true)
    Write-Host "Verified $out\$name ($hash)"
} finally {
    $env:GOOS, $env:GOARCH, $env:CGO_ENABLED = $previousOS, $previousArch, $previousCgo
    $env:POSTPOCK_TEST_PROGRAM_DIR = $previousProgramDir
    Pop-Location
    if (Test-Path -LiteralPath $work) {
        $dir = Get-Item -LiteralPath $work
        if ($dir.Parent.FullName -eq $temp -and $dir.Name -match '^postpock-build-[a-f0-9]{32}$' -and !$dir.LinkType) {
            Remove-Item -LiteralPath $dir.FullName -Recurse -Force
        }
    }
}
