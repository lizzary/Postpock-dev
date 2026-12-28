[CmdletBinding()]
param(
    [string]$ProgramDir = (Join-Path $PSScriptRoot '..\bin'),
    [string]$Archive
)

$ErrorActionPreference = 'Stop'
. "$PSScriptRoot\dependency.ps1"
$version = '1.26.0'
$url = "https://api.nuget.org/v3-flatcontainer/microsoft.ml.onnxruntime/$version/microsoft.ml.onnxruntime.$version.nupkg"
$sha256 = '50cc3772668f04b8373ad65a36793f94699bc4e818f6e691fc68f1578c38ce42'
Install-PostpockDependency $ProgramDir $Archive $url $sha256 @{
    'runtimes/win-x64/native/onnxruntime.dll' = 'onnxruntime.dll', 'b2ba7ca16e0e4fe71ad5148744ab885a2f5809e52a0c3de4d9ba3853a03977f9'
    'runtimes/win-x64/native/onnxruntime_providers_shared.dll' = 'onnxruntime_providers_shared.dll', '679ca9a81354d15e150f885a3ce1b52e08e05d2f7e8d8cb5fab32be1f1f9eecb'
    'LICENSE' = 'licenses\onnxruntime-LICENSE.txt', 'c250d6278f0b47a6439fb7592b08b58a55eb9f535aa49a1db63211c3f982b674'
    'ThirdPartyNotices.txt' = 'licenses\onnxruntime-ThirdPartyNotices.txt', 'fb0af774b4d7cffc5b9d046f2aaeade2f37df2f80abf8033c95dfffcc77a8866'
}
