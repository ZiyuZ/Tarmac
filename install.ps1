$ErrorActionPreference = "Stop"

$Repo = "ZiyuZ/Tarmac"
$InstallDir = if ($env:TARMAC_INSTALL_DIR) { $env:TARMAC_INSTALL_DIR } else { Join-Path $env:USERPROFILE ".local\bin" }
$Dest = Join-Path $InstallDir "tarmac.exe"

function Write-Step($Msg) { Write-Host "  -> " -ForegroundColor Cyan -NoNewline; Write-Host $Msg }
function Write-Ok($Msg)   { Write-Host "  [ok] " -ForegroundColor Green -NoNewline; Write-Host $Msg }
function Write-Warn($Msg) { Write-Host "  [!] " -ForegroundColor Yellow -NoNewline; Write-Host $Msg }

Write-Host ""
Write-Host "Tarmac Installer " -ForegroundColor White -NoNewline
Write-Host "($Repo)" -ForegroundColor DarkGray

$ReleaseTag = '\Av(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\z'
$InstalledVer = ""
if (Test-Path $Dest) {
    $VerOut = (& $Dest version 2>$null) -join "`n"
    $InstalledVer = $VerOut -creplace '^tarmac ', ''
    if ($LASTEXITCODE -ne 0 -or $InstalledVer -cnotmatch $ReleaseTag) {
        throw "Refusing to replace a development or unknown build at $Dest."
    }
}

# Resolve latest release tag via redirect first, with GitHub API fallback.
$LatestTag = $env:TARMAC_VERSION
if ($LatestTag -match '^[0-9]') { $LatestTag = "v$LatestTag" }
if (-not $LatestTag) {
    Write-Step "Resolving latest release..."
    try {
        $Resp = Invoke-WebRequest -Uri "https://github.com/$Repo/releases/latest" -MaximumRedirection 0 -ErrorAction SilentlyContinue -UseBasicParsing
        $Location = $Resp.Headers.Location
        if ($Location -is [array]) { $Location = $Location[0] }
        if ($Location -and $Location -match "/releases/tag/([^/?#]+)") {
            $LatestTag = $Matches[1]
        }
    } catch {}

    if (-not $LatestTag) {
        try {
            $ApiResp = Invoke-RestMethod -Uri "https://api.github.com/repos/$Repo/releases/latest" -Headers @{ Accept = "application/vnd.github+json" } -UseBasicParsing
            $LatestTag = $ApiResp.tag_name
        } catch {}
    }

    if (-not $LatestTag -or $LatestTag -eq "releases" -or $LatestTag -eq "latest") {
        throw "Failed to resolve latest release tag for $Repo. You can set `$env:TARMAC_VERSION = 'v0.1.0' explicitly."
    }
}

if ($LatestTag -cnotmatch $ReleaseTag) {
    throw "Expected a release tag vX.Y.Z, got $LatestTag."
}
if ($InstalledVer) {
    if ($InstalledVer -eq $LatestTag) {
        Write-Ok "tarmac $LatestTag is already up to date ($Dest)."
        Write-Host ""
        exit 0
    }
    if ([version]$InstalledVer.Substring(1) -gt [version]$LatestTag.Substring(1)) {
        throw "Refusing to downgrade tarmac from $InstalledVer to $LatestTag."
    }
}

$Asset = "tarmac-windows-amd64.exe"
$BaseUrl = "https://github.com/$Repo/releases/download/$LatestTag"
$BinUrl = "$BaseUrl/$Asset"
$SumUrl = "$BaseUrl/checksums.txt"

New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null

if ($InstalledVer) {
    Write-Step "Upgrading tarmac $InstalledVer -> $LatestTag ($Asset)"
} else {
    Write-Step "Downloading tarmac $LatestTag ($Asset)"
}

$TmpFile = Join-Path $InstallDir ".tarmac-install-$([System.Guid]::NewGuid().ToString('N')).tmp"
try {
    Invoke-WebRequest -Uri $BinUrl -OutFile $TmpFile -UseBasicParsing

    # Verify SHA-256 checksum if checksums.txt is available.
    try {
        $SumText = (Invoke-WebRequest -Uri $SumUrl -UseBasicParsing).Content
        $ExpectedSha = $null
        foreach ($Line in ($SumText -split "`r?`n")) {
            $Parts = $Line.Trim() -split "\s+"
            if ($Parts.Length -ge 2) {
                $FileName = $Parts[1].TrimStart("*")
                if ($FileName -eq $Asset) {
                    $ExpectedSha = $Parts[0].ToLowerInvariant()
                    break
                }
            }
        }
        if ($ExpectedSha) {
            $ActualSha = (Get-FileHash -Path $TmpFile -Algorithm SHA256).Hash.ToLowerInvariant()
            if ($ActualSha -ne $ExpectedSha) {
                throw "SHA-256 mismatch for $Asset (expected $ExpectedSha, got $ActualSha)."
            }
            Write-Ok "Verified SHA-256 ($($ActualSha.Substring(0, 12))...)"
        }
    } catch {
        if ($_.Exception.Message -like "SHA-256 mismatch*") { throw }
        Write-Warn "Could not verify checksums.txt: $($_.Exception.Message)"
    }

    if (Test-Path $Dest) {
        $OldFile = "$Dest.old"
        Remove-Item -Force -ErrorAction SilentlyContinue $OldFile
        try {
            Move-Item -Force $Dest $OldFile
        } catch {
            throw "Failed to replace $Dest (is tarmac currently running in a protected directory?): $($_.Exception.Message)"
        }
        try {
            Move-Item -Force $TmpFile $Dest
        } catch {
            Move-Item -Force -ErrorAction SilentlyContinue $OldFile $Dest
            throw
        }
        Remove-Item -Force -ErrorAction SilentlyContinue $OldFile
    } else {
        Move-Item -Force $TmpFile $Dest
    }
} finally {
    if (Test-Path $TmpFile) { Remove-Item -Force -ErrorAction SilentlyContinue $TmpFile }
}

$UserPath = [Environment]::GetEnvironmentVariable("Path", "User")
$PathEntries = if ($UserPath) { $UserPath -split ";" | Where-Object { $_ -ne "" } } else { @() }
if ($PathEntries -notcontains $InstallDir) {
    $NewPath = ($PathEntries + $InstallDir) -join ";"
    [Environment]::SetEnvironmentVariable("Path", $NewPath, "User")
    Write-Warn "Added $InstallDir to your user PATH (restart your terminal to take effect)."
}

Write-Ok "Installed tarmac $LatestTag -> $Dest"
Write-Host ""
Write-Host "  Next steps:" -ForegroundColor DarkGray
Write-Host "    tarmac server          # Start Controller & Web UI"
Write-Host "    tarmac update          # Upgrade in place anytime"
Write-Host ""
