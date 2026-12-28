[CmdletBinding()]
param(
    [string]$ProgramDir = (Join-Path $PSScriptRoot '..\bin'),
    [string]$Archive
)

$ErrorActionPreference = 'Stop'
. "$PSScriptRoot\dependency.ps1"
$version = '9.1'
$package = "ffmpeg-$version-essentials_build"
$url = "https://github.com/GyanD/codexffmpeg/releases/download/$version/$package.zip"
$sha256 = 'b9bbbb3acece000cbeec994f856649354e52c773807841e78908374b24d658fd'
Install-PostpockDependency $ProgramDir $Archive $url $sha256 @{
    "$package/bin/ffmpeg.exe" = 'ffmpeg\ffmpeg.exe', 'ed8f66cb877087a96f5bbb40a2944f0e764f2ad8870d5cb647360d912e62bc07'
    "$package/bin/ffprobe.exe" = 'ffmpeg\ffprobe.exe', 'df0199f606faa88e9ad192732a7c3987acfb647663534c297772e17730611a08'
    "$package/LICENSE" = 'licenses\ffmpeg-GPL.txt', '8ceb4b9ee5adedde47b31e975c1d90c73ad27b6b165a1dcd80c7c545eb65b903'
}
