$ErrorActionPreference = "Stop"

$Repo = "ZiyuZ/Tarmac"
$InstallDir = if ($env:TARMAC_INSTALL_DIR) { $env:TARMAC_INSTALL_DIR } else { Join-Path $env:USERPROFILE ".local\bin" }
$Dest = Join-Path $InstallDir "tarmac.exe"

# Resolve latest release tag via HTTP redirect (avoids GitHub API rate limits).
$LatestTag = $env:TARMAC_VERSION
if (-not $LatestTag) {
    $Resp = Invoke-WebRequest -Uri "https://github.com/$Repo/releases/latest" -MaximumRedirection 0 -ErrorAction SilentlyContinue -UseBasicParsing
    $Location = $Resp.Headers.Location
    if ($Location -is [array]) { $Location = $Location[0] }
    if ($Location) {
        $LatestTag = ($Location -split "/")[-1]
    }
    if (-not $LatestTag -or $LatestTag -eq "releases" -or $LatestTag -eq "latest") {
        $ApiResp = Invoke-RestMethod -Uri "https://api.github.com/repos/$Repo/releases/latest" -UseBasicParsing
        $LatestTag = $ApiResp.tag_name
    }
    if (-not $LatestTag) {
        throw "Failed to resolve latest release tag for $Repo."
    }
}

$InstalledVer = ""
if (Test-Path $Dest) {
    try {
        $VerOut = (& $Dest version 2>$null) -join ""
        if ($VerOut -match "tarmac\s+(\S+)") {
            $InstalledVer = $Matches[1]
        }
    } catch {}
    if ($InstalledVer -eq $LatestTag) {
        Write-Host "tarmac $LatestTag is already up to date ($Dest)."
        exit 0
    }
}

$Asset = "tarmac-windows-amd64.exe"
$Url = "https://github.com/$Repo/releases/download/$LatestTag/$Asset"

New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null

if ($InstalledVer) {
    Write-Host "Upgrading tarmac $InstalledVer -> $LatestTag ($Asset)..."
} else {
    Write-Host "Installing tarmac $LatestTag ($Asset)..."
}

$TmpFile = "$Dest.tmp"
Invoke-WebRequest -Uri $Url -OutFile $TmpFile -UseBasicParsing
Move-Item -Force $TmpFile $Dest

$UserPath = [Environment]::GetEnvironmentVariable("Path", "User")
$PathEntries = if ($UserPath) { $UserPath -split ";" | Where-Object { $_ -ne "" } } else { @() }
if ($PathEntries -notcontains $InstallDir) {
    $NewPath = ($PathEntries + $InstallDir) -join ";"
    [Environment]::SetEnvironmentVariable("Path", $NewPath, "User")
    Write-Host "Added $InstallDir to your user PATH (restart your terminal to take effect)."
}

Write-Host "Installed tarmac $LatestTag to $Dest"
