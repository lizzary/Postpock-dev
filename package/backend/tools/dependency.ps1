# Return only files belonging to the pinned archive. bin/dependence may also
# contain browser sessions' drivers, GPU runtimes and other local installations.
function Install-PostpockDependency {
    param(
        [string]$ProgramDir, [string]$Archive, [string]$Url, [string]$SHA256,
        [hashtable]$Files
    )
    $target = Join-Path ($ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($ProgramDir)) 'dependence'
    $download = $null
    try {
        if (!$Archive) {
            foreach ($file in $Files.Values) {
                $path = Join-Path $target $file[0]
                if ((Test-Path -LiteralPath $path -PathType Leaf) -and
                    (Get-FileHash -LiteralPath $path -Algorithm SHA256).Hash -eq $file[1]) { continue }
                $download = [IO.Path]::GetTempFileName()
                Write-Host "Downloading $Url"
                Invoke-WebRequest -UseBasicParsing -Uri $Url -OutFile $download
                $Archive = $download
                break
            }
        }
        if ($Archive) {
            if ((Get-FileHash -LiteralPath $Archive -Algorithm SHA256).Hash -ne $SHA256) {
                throw "Invalid SHA-256 for $Archive (expected $SHA256)"
            }
            Add-Type -AssemblyName System.IO.Compression.FileSystem
            $zip = [IO.Compression.ZipFile]::OpenRead((Resolve-Path -LiteralPath $Archive).Path)
            try {
                foreach ($name in $Files.Keys) {
                    $path = Join-Path $target $Files[$name][0]
                    [void][IO.Directory]::CreateDirectory([IO.Path]::GetDirectoryName($path))
                    [IO.Compression.ZipFileExtensions]::ExtractToFile($zip.GetEntry($name), $path, $true)
                }
            } finally {
                $zip.Dispose()
            }
        }
        foreach ($file in $Files.Values) {
            if ($Archive -and (Get-FileHash -LiteralPath (Join-Path $target $file[0]) -Algorithm SHA256).Hash -ne $file[1]) {
                throw "Unexpected contents in $($file[0])"
            }
            [pscustomobject]@{ Path = $file[0]; SHA256 = $file[1] }
        }
    } finally {
        if ($download) { Remove-Item -LiteralPath $download }
    }
}
