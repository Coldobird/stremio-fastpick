# Builds dist\FastPick.exe and dist\FastPick-Setup.exe (the version is in VERSION).
# Needs Go and Inno Setup 6+ (ISCC.exe on PATH, or pass -Iscc).
param([string]$Iscc = 'ISCC.exe')
$ErrorActionPreference = 'Stop'
Set-Location (Split-Path $PSScriptRoot)
$version = (Get-Content VERSION -Raw).Trim()

go run github.com/tc-hib/go-winres@v0.3.3 simply --icon assets/logo.png --manifest gui `
  --product-name FastPick --file-description 'FastPick Stremio add-on' --product-version $version --file-version $version
if ($LASTEXITCODE) { throw 'go-winres failed' }
go build -trimpath -ldflags '-H windowsgui -s -w' -o dist/FastPick.exe .
if ($LASTEXITCODE) { throw 'go build failed' }
& $Iscc /Q "/DAppVersion=$version" installer\fastpick.iss
if ($LASTEXITCODE) { throw 'ISCC failed' }
Get-Item dist\FastPick.exe, dist\FastPick-Setup.exe | ForEach-Object { '{0}  {1:N1} MB' -f $_.Name, ($_.Length / 1MB) }
