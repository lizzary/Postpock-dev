[CmdletBinding()]
param(
    [string]$ProgramDir = (Join-Path $PSScriptRoot '..\bin'),
    [string]$Archive
)

$ErrorActionPreference = 'Stop'
$version = '1.26.0'
$url = "https://api.nuget.org/v3-flatcontainer/microsoft.ml.onnxruntime/$version/microsoft.ml.onnxruntime.$version.nupkg"
$sha256 = '50cc3772668f04b8373ad65a36793f94699bc4e818f6e691fc68f1578c38ce42'
$files = @{
    'runtimes/win-x64/native/onnxruntime.dll' = 'onnxruntime.dll'
    'runtimes/win-x64/native/onnxruntime_providers_shared.dll' = 'onnxruntime_providers_shared.dll'
    'LICENSE' = 'licenses\onnxruntime-LICENSE.txt'
    'ThirdPartyNotices.txt' = 'licenses\onnxruntime-ThirdPartyNotices.txt'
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
        throw "Invalid SHA-256 for Microsoft.ML.OnnxRuntime $version"
    }
    $target = Join-Path ($ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($ProgramDir)) 'dependence'
    $zip = [IO.Compression.ZipFile]::OpenRead((Resolve-Path -LiteralPath $Archive).Path)
    try {
        foreach ($name in $files.Keys) {
            $path = Join-Path $target $files[$name]
            [void][IO.Directory]::CreateDirectory([IO.Path]::GetDirectoryName($path))
            [IO.Compression.ZipFileExtensions]::ExtractToFile($zip.GetEntry($name), $path, $true)
        }
    } finally {
        $zip.Dispose()
    }
    Write-Host "Prepared ONNX Runtime $version CPU in $target"
} finally {
    if ($download) { Remove-Item -LiteralPath $download }
}
