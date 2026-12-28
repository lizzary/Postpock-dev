#Requires -Version 7
[CmdletBinding()]
param(
    [Parameter(Mandatory)][string]$Archive,
    [Parameter(Mandatory)][string]$Version,
    [Parameter(Mandatory)][string]$Destination
)

$ErrorActionPreference = 'Stop'
$archivePath = (Resolve-Path -LiteralPath $Archive).Path
if (Test-Path -LiteralPath $Destination) { throw 'Smoke test requires a new directory' }
$root = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($Destination)
[IO.Compression.ZipFile]::ExtractToDirectory($archivePath, $root)
$program = Join-Path $root 'PostPock'
$deps = Join-Path $program 'dependence'
foreach ($item in 'config.toml', 'data', 'model', 'logs', 'dependence\gpu', 'dependence\playwright', 'frontend\node_modules') {
    if (Test-Path -LiteralPath (Join-Path $program $item)) { throw "Unexpected private or optional item: $item" }
}
foreach ($item in 'Go.txt', 'npm.txt', 'fonts-OFL.txt', 'ffmpeg-GPL.txt', 'onnxruntime-LICENSE.txt',
    'onnxruntime-ThirdPartyNotices.txt', 'VC-Redist.txt', 'VC-Redist.docx', 'The-Pelican-Test.txt') {
    if (!(Get-Item -LiteralPath "$deps\licenses\$item").Length) { throw "Empty license file: $item" }
}
foreach ($tool in 'ffmpeg', 'ffprobe') {
    $output = & "$deps\ffmpeg\$tool.exe" -version
    if ($LASTEXITCODE -or $output[0] -notmatch "^$tool version 9\.1[- ]") { throw "Unexpected $tool release" }
}
$binary = Join-Path $program 'postpock.exe'
if ((& $binary --version) -ne $Version -or $LASTEXITCODE) { throw 'Release version mismatch' }

# Keep the test off the user's browser and out of the working library.
"[server]`nopen_browser = false`nport = $(Get-Random -Minimum 18000 -Maximum 48000)" |
    Set-Content -LiteralPath "$program\config.toml" -Encoding utf8
$start = [Diagnostics.ProcessStartInfo]::new($binary, '--no_tui')
$start.WorkingDirectory = $root
$start.UseShellExecute = $false
$start.CreateNoWindow = $true
$start.RedirectStandardInput = $true
$start.RedirectStandardOutput = $true
$start.Environment['PATH'] = "$env:SystemRoot\System32;$env:SystemRoot"
$server = [Diagnostics.Process]::Start($start)
try {
    $timer = [Diagnostics.Stopwatch]::StartNew()
    do {
        $line = $server.StandardOutput.ReadLineAsync()
        if (!$line.Wait([Math]::Max(0, 30000 - [int]$timer.ElapsedMilliseconds)) -or $null -eq $line.Result) {
            throw 'The packaged server did not start within 30 seconds'
        }
        Write-Verbose $line.Result
    } until ($line.Result -match 'Listening.*url=(http://127\.0\.0\.1:\d+)')
    $base = $Matches[1]
    $logs = $server.StandardOutput.ReadToEndAsync()
    $info = Invoke-RestMethod "$base/api/info" -NoProxy -TimeoutSec 5
    if ($info.version -ne $Version -or $info.programDir -ne $program -or $info.databaseProblem -or
        !$info.web.served -or !$info.dependencies.onnxRuntime -or !$info.dependencies.ffmpeg -or !$info.dependencies.ffprobe) {
        throw "Incomplete package: $($info | ConvertTo-Json -Depth 4)"
    }
    foreach ($route in 'gpu', 'favorites', 'mcp/keys') {
        $response = Invoke-WebRequest "$base/api/$route" -NoProxy -TimeoutSec 5
        if ($response.Headers['Content-Type'] -notmatch 'application/json') { throw "Invalid API response: $route" }
    }
    $mcp = Invoke-WebRequest "$base/mcp" -NoProxy -TimeoutSec 5 -SkipHttpErrorCheck
    if ($mcp.StatusCode -ne 404) { throw 'MCP must be disabled by default' }
    $index = Invoke-WebRequest "$base/" -NoProxy -TimeoutSec 5
    if ($index.Content -notmatch '<script[^>]+src="(\./assets/[^"]+\.js)"') { throw 'Missing frontend entry point' }
    $asset = Invoke-WebRequest "$base/$($Matches[1].Substring(2))" -NoProxy -TimeoutSec 5
    if (!$asset.RawContentLength -or $asset.Headers['Content-Type'] -notmatch 'javascript') { throw 'Missing frontend asset' }
    $server.Refresh()
    $paths = $server.Modules.FileName
    foreach ($dll in 'onnxruntime.dll', 'msvcp140.dll', 'msvcp140_1.dll', 'vcruntime140.dll', 'vcruntime140_1.dll') {
        if ($paths -notcontains "$deps\$dll") { throw "Packaged DLL not loaded: $dll" }
    }
    $server.StandardInput.WriteLine('/quit')
    if (!$server.WaitForExit(15000) -or $server.ExitCode) { throw 'Packaged server did not shut down cleanly' }
    Write-Verbose $logs.Result
} finally {
    if (!$server.HasExited) { $server.Kill($true); $server.WaitForExit() }
    $server.Dispose()
}
