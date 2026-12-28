[CmdletBinding()]
param(
    [string]$ProgramDir = (Join-Path $PSScriptRoot '..\bin'),
    [string]$Archive,
    [string]$License
)

$ErrorActionPreference = 'Stop'
. "$PSScriptRoot\dependency.ps1"
# Visual Studio 2026 catalog, Microsoft.VC.14.50.18.0.CRT.Redist.X64.base 14.50.35719.
# Ship only the four non-debug imports of ONNX Runtime, never the full VSIX.
$sha256 = 'a4ab48822362df6e478eb4ed33bf825a07a6faacd6879c1e3d59929cd38b984b'
$url = "https://download.visualstudio.microsoft.com/download/pr/a424e95b-20f6-4af6-844f-9d9a806080a7/$sha256/Microsoft.VC.14.50.18.0.CRT.Redist.X64.base.vsix"
$root = 'Contents/VC/Redist/MSVC/14.50.35710/x64/Microsoft.VC145.CRT'
Install-PostpockDependency $ProgramDir $Archive $url $sha256 @{
    "$root/msvcp140.dll" = 'msvcp140.dll', 'def46aa6a8f72f27bafac0c43334419486a4d1dcdb6c479a8ef7034b3e1fa4cb'
    "$root/msvcp140_1.dll" = 'msvcp140_1.dll', '2dd670f874562fbdca5b022df1943d70a57ba91fde559280e3a1daebe4db2380'
    "$root/vcruntime140.dll" = 'vcruntime140.dll', '184146852727a9db4eea06178716bec3cdbb1015c911f6b0f915b184ad7775b2'
    "$root/vcruntime140_1.dll" = 'vcruntime140_1.dll', 'e6bfb3662ab4b1969a73441dbe35c96d51441b6bff8cf1fe7430bd5b246ca605'
}

# The redist installer itself references aka.ms/VCRedistLicense. Keep the
# corresponding Microsoft document available in the offline package as well.
$name = 'licenses\VC-Redist.docx'
$path = Join-Path $ProgramDir "dependence\$name"
$hash = '08651651a7602fc7c0e2763de0fde1ff9f868df2780597cd1775ee9d6441c783'
$fullPath = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($path)
[void][IO.Directory]::CreateDirectory([IO.Path]::GetDirectoryName($fullPath))
if ($License) {
    if ((Get-FileHash -LiteralPath $License -Algorithm SHA256).Hash -ne $hash) { throw 'Invalid VC++ license file' }
    Copy-Item -LiteralPath $License -Destination $path -Force
} elseif (!(Test-Path -LiteralPath $path -PathType Leaf) -or (Get-FileHash -LiteralPath $path -Algorithm SHA256).Hash -ne $hash) {
    $url = 'https://visualstudio.microsoft.com/wp-content/uploads/2026/07/Visual-C-V14-License-Redistributable_and_Runtime_ENU-2-1.docx'
    Invoke-WebRequest -UseBasicParsing -Uri $url -OutFile $path
    if ((Get-FileHash -LiteralPath $path -Algorithm SHA256).Hash -ne $hash) { throw 'Invalid VC++ license download' }
}
[pscustomobject]@{ Path = $name; SHA256 = $hash }
