[CmdletBinding()]
param(
    [string]$ProgramDir = (Join-Path $PSScriptRoot '..\bin'),
    [string]$Archive
)

$ErrorActionPreference = 'Stop'
$version = '9.1'
$package = "ffmpeg-$version-essentials_build"
$url = "https://github.com/GyanD/codexffmpeg/releases/download/$version/$package.zip"
$sha256 = 'b9bbbb3acece000cbeec994f856649354e52c773807841e78908374b24d658fd'
$files = @{
    'bin/ffmpeg.exe'  = 'ffmpeg\ffmpeg.exe'
    'bin/ffprobe.exe' = 'ffmpeg\ffprobe.exe'
    'LICENSE'         = 'licenses\ffmpeg-GPL.txt'
}

Add-Type -AssemblyName System.IO.Compression.FileSystem
$download = $null
try {
    if (-not $Archive) {
        $download = [IO.Path]::GetTempFileName()
        Invoke-WebRequest -UseBasicParsing -Uri $url -OutFile $download
        $Archive = $download
    }
    if ((Get-FileHash -LiteralPath $Archive -Algorithm SHA256).Hash -ne $sha256) {
        throw "Invalid SHA-256 for $package.zip"
    }
    $target = Join-Path ($ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($ProgramDir)) 'dependence'
    $zip = [IO.Compression.ZipFile]::OpenRead((Resolve-Path -LiteralPath $Archive).Path)
    try {
        foreach ($name in $files.Keys) {
            $path = [IO.Path]::GetFullPath((Join-Path $target $files[$name]))
            [void][IO.Directory]::CreateDirectory([IO.Path]::GetDirectoryName($path))
            [IO.Compression.ZipFileExtensions]::ExtractToFile($zip.GetEntry("$package/$name"), $path, $true)
        }
    } finally {
        $zip.Dispose()
    }
    Write-Host "Prepared Gyan FFmpeg $version essentials in $target"
} finally {
    if ($download) { Remove-Item -LiteralPath $download }
}
