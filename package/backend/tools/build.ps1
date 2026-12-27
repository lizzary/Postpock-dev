[CmdletBinding()]
param([switch]$Check)

$ErrorActionPreference = 'Stop'
$tags = 'sqlite_fts5,sqlite_vec1,sqlite_dbstat'

function Invoke-Go {
    & go @args
    if ($LASTEXITCODE -ne 0) { throw "go $($args[0]) failed (exit $LASTEXITCODE)" }
}

$previousOS, $previousArch, $previousCgo = $env:GOOS, $env:GOARCH, $env:CGO_ENABLED
Push-Location (Join-Path $PSScriptRoot '..')
try {
    $env:GOOS = 'windows'
    $env:GOARCH = 'amd64'
    $env:CGO_ENABLED = '1'
    $version = (Get-Content -Raw -Encoding UTF8 VERSION).Trim()
    if ($version -notmatch '^\d+\.\d+\.\d+([-+][a-zA-Z0-9.-]+)?$') { throw 'Invalid VERSION' }

    if ($Check) {
        $goRoot = Invoke-Go env GOROOT
        $unformatted = & (Join-Path $goRoot 'bin\gofmt.exe') -l cmd internal tools
        if ($LASTEXITCODE -ne 0 -or $unformatted) { throw "Check gofmt: $unformatted" }
        Invoke-Go vet -tags $tags ./...
        Invoke-Go test -tags $tags -count=1 ./...
        Invoke-Go test -tags $tags -race -count=1 ./...
    }

    Invoke-Go build -tags $tags -trimpath -ldflags "-X main.version=$version" -o bin/postpock.exe ./cmd/postpock
    Write-Host "Built PostPock $version in bin/postpock.exe"
} finally {
    $env:GOOS, $env:GOARCH, $env:CGO_ENABLED = $previousOS, $previousArch, $previousCgo
    Pop-Location
}
