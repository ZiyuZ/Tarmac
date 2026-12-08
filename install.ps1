$ErrorActionPreference = "Stop"

$Repo = "ZiyuZ/Tarmac"
$InstallDir = if ($env:TARMAC_INSTALL_DIR) { $env:TARMAC_INSTALL_DIR } else { Join-Path $env:USERPROFILE ".local\bin" }
$Asset = "tarmac-windows-amd64.exe"
$Url = "https://github.com/$Repo/releases/latest/download/$Asset"
$Dest = Join-Path $InstallDir "tarmac.exe"

New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null

Write-Host "Downloading $Asset from $Repo..."
Invoke-WebRequest -Uri $Url -OutFile $Dest -UseBasicParsing

$UserPath = [Environment]::GetEnvironmentVariable("Path", "User")
$PathEntries = if ($UserPath) { $UserPath -split ";" | Where-Object { $_ -ne "" } } else { @() }
if ($PathEntries -notcontains $InstallDir) {
    $NewPath = ($PathEntries + $InstallDir) -join ";"
    [Environment]::SetEnvironmentVariable("Path", $NewPath, "User")
    Write-Host "Added $InstallDir to your user PATH (restart your terminal to take effect)."
}

Write-Host "Installed tarmac to $Dest"
