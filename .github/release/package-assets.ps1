#Requires -Version 7
[CmdletBinding()]
param(
    [Parameter(Mandatory)][string]$Work,
    [Parameter(Mandatory)][string]$ProgramDir,
    [Parameter(Mandatory)][string]$Tags
)

$ErrorActionPreference = 'Stop'
$source = (Resolve-Path -LiteralPath "$PSScriptRoot\..\..\package\frontend").Path
$web = [IO.Directory]::CreateDirectory((Join-Path $Work 'web')).FullName
$licenses = Join-Path $ProgramDir 'dependence\licenses'

# npm ci removes node_modules and Vite empties dist. Neither operation should
# touch the developer's checkout, even if they have a dev server running.
foreach ($item in 'src', 'public', 'index.html', 'vite.config.js', 'package.json', 'package-lock.json') {
    Copy-Item -LiteralPath (Join-Path $source $item) -Destination $web -Recurse
}
Push-Location $web
try {
    & npm.cmd ci --ignore-scripts --prefer-offline --no-audit --no-fund
    if ($LASTEXITCODE) { throw 'npm ci failed' }
    & npm.cmd run build
    if ($LASTEXITCODE) { throw 'npm run build failed' }
    Copy-Item -LiteralPath "$web\dist" -Destination "$ProgramDir\frontend" -Recurse
} finally {
    Pop-Location
}

function Get-PackageNotice([string]$Name, [string]$Dir) {
    $texts = Get-ChildItem -LiteralPath $Dir -File |
        Where-Object Name -Match '^(LICENSE|LICENCE|COPYING|NOTICE)([.-].*)?$' |
        Sort-Object Name
    if (!$texts) { throw "No license found for $Name" }
    foreach ($file in $texts) {
        "---- $Name ($($file.Name)) ----"
        Get-Content -LiteralPath $file.FullName -Raw -Encoding utf8
    }
}

$packages = (Get-Content -Raw -LiteralPath "$web\package-lock.json" | ConvertFrom-Json -AsHashtable).packages
$notices = foreach ($path in $packages.Keys | Sort-Object) {
    if ($path -and !$packages[$path].dev) {
        $name = $path -replace '^node_modules/', ''
        Get-PackageNotice "$name@$($packages[$path].version)" (Join-Path $web $path)
    }
}
$notices | Set-Content -LiteralPath "$licenses\npm.txt" -Encoding utf8
Copy-Item -LiteralPath "$source\The-Pelican-Test-reference-project\LICENSE" -Destination "$licenses\The-Pelican-Test.txt"
Copy-Item -LiteralPath "$PSScriptRoot\fonts-OFL.txt", "$PSScriptRoot\VC-Redist.txt" -Destination $licenses

# Include modules actually linked on Windows with the release tags, omitting
# test-only requirements and local build paths.
$modules = & go list -mod=readonly -tags $Tags -deps -f '{{if .Module}}{{if not .Module.Main}}{{.Module.Path}}@{{.Module.Version}}|{{.Module.Dir}}{{end}}{{end}}' ./cmd/postpock
if ($LASTEXITCODE -or !$modules) { throw 'Cannot list the release dependencies' }
$goRoot = & go env GOROOT
if ($LASTEXITCODE) { throw 'Cannot locate the Go license' }
$notices = Get-PackageNotice 'Go' $goRoot
$notices += foreach ($module in $modules | Sort-Object -Unique) {
    $name, $dir = $module -split '\|', 2
    Get-PackageNotice $name $dir
}
$notices | Set-Content -LiteralPath "$licenses\Go.txt" -Encoding utf8
