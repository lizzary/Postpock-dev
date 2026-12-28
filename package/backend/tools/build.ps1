[CmdletBinding()]
param([switch]$Check, [switch]$Release)

$ErrorActionPreference = 'Stop'
$tags = 'sqlite_fts5,sqlite_vec1,sqlite_dbstat'

function Invoke-Go {
    & go @args
    if ($LASTEXITCODE -ne 0) { throw "go $($args[0]) failed (exit $LASTEXITCODE)" }
}

$previousOS, $previousArch, $previousCgo = $env:GOOS, $env:GOARCH, $env:CGO_ENABLED
$work = $null
Push-Location (Join-Path $PSScriptRoot '..')
try {
    $env:GOOS = 'windows'
    $env:GOARCH = 'amd64'
    $env:CGO_ENABLED = '1'
    $version = (Get-Content -Raw -Encoding UTF8 VERSION).Trim()
    if ($version -notmatch '^\d+\.\d+\.\d+([-+][a-zA-Z0-9.-]+)?$') { throw 'Invalid VERSION' }

    if ($Release) {
        if ($PSVersionTable.PSVersion.Major -lt 7) { throw 'Use PowerShell 7 for -Release' }
        # Prepare these before tests so real media and runtime tests can find them.
        $dependencies = @(
            & "$PSScriptRoot\prepare-ffmpeg.ps1"
            & "$PSScriptRoot\prepare-onnx.ps1"
            & "$PSScriptRoot\prepare-vcredist.ps1"
        )
    }

    if ($Check) {
        $goRoot = Invoke-Go env GOROOT
        $unformatted = & (Join-Path $goRoot 'bin\gofmt.exe') -l version.go cmd internal tools
        if ($LASTEXITCODE -ne 0 -or $unformatted) { throw "Check gofmt: $unformatted" }
        Invoke-Go vet -tags $tags ./...
        Invoke-Go test -tags $tags -count=1 ./...
        Invoke-Go test -tags $tags -race -count=1 ./...
    }

    if (!$Release) {
        Invoke-Go build -tags $tags -trimpath -o bin/postpock.exe ./cmd/postpock
        Write-Host "Built PostPock $version in bin/postpock.exe"
        return
    }

    $bin = (Resolve-Path -LiteralPath 'bin').Path
    $work = Join-Path $bin ("release-" + [Guid]::NewGuid().ToString('N'))
    $program = Join-Path $work 'PostPock'
    [void][IO.Directory]::CreateDirectory($program)
    Invoke-Go build -mod=readonly -tags $tags -trimpath -buildvcs=false -ldflags '-s -w' -o "$program\postpock.exe" ./cmd/postpock
    foreach ($dependency in $dependencies) {
        $target = Join-Path "$program\dependence" $dependency.Path
        [void][IO.Directory]::CreateDirectory([IO.Path]::GetDirectoryName($target))
        Copy-Item -LiteralPath (Join-Path "$bin\dependence" $dependency.Path) -Destination $target
        if ((Get-FileHash -LiteralPath $target -Algorithm SHA256).Hash -ne $dependency.SHA256) {
            throw "Dependency changed during build: $target"
        }
    }
    & "$PSScriptRoot\package-assets.ps1" -Work $work -ProgramDir $program -Tags $tags
    Copy-Item -LiteralPath "$PSScriptRoot\RELEASE.txt" -Destination $program
    $name = "PostPock-$version-windows-amd64.zip"
    $zip = Join-Path $work $name
    [IO.Compression.ZipFile]::CreateFromDirectory($program, $zip, 'Optimal', $true)
    & "$PSScriptRoot\test-release.ps1" -Archive $zip -Version $version -Destination "$work\smoke"
    $hash = (Get-FileHash -LiteralPath $zip -Algorithm SHA256).Hash.ToLowerInvariant()
    "$hash  $name" | Set-Content -LiteralPath "$zip.sha256" -Encoding ascii
    $out = [IO.Directory]::CreateDirectory((Join-Path $bin 'release')).FullName
    [IO.File]::Move($zip, "$out\$name", $true)
    [IO.File]::Move("$zip.sha256", "$out\$name.sha256", $true)
    Write-Host "Verified $out\$name ($hash)"
} finally {
    $env:GOOS, $env:GOARCH, $env:CGO_ENABLED = $previousOS, $previousArch, $previousCgo
    Pop-Location
    if ($work -and (Test-Path -LiteralPath $work)) {
        $dir = Get-Item -LiteralPath $work
        if ($dir.Parent.FullName -eq $bin -and $dir.Name -match '^release-[a-f0-9]{32}$' -and !$dir.LinkType) {
            Remove-Item -LiteralPath $dir.FullName -Recurse -Force
        }
    }
}
