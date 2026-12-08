# Installs FastPick on this Windows PC: starts it now and at every login, lets it refresh the list in the Stremio
# app, and opens Stremio's install prompt. Run again after moving the folder. Undo with uninstall.ps1.
# Usage: powershell -NoProfile -ExecutionPolicy Bypass -File install.ps1   (-NoOpen: skip Stremio's install prompt)
param([switch]$NoOpen)
$ErrorActionPreference = 'Stop'
$dir = $PSScriptRoot

$node = (Get-Command node -ErrorAction SilentlyContinue).Source
if (-not $node) { Write-Output 'Node.js is not installed. Get version 20 or newer from https://nodejs.org and run this again.'; exit 1 }
$version = [version](& $node --version).TrimStart('v')
if ($version -lt [version]'20.10') { Write-Output "Node.js $version is too old. Get version 20.10 or newer from https://nodejs.org and run this again."; exit 1 }
# Node 20-21 need a flag for WebSocket (used to refresh the list in Stremio); newer versions have it built in.
$flags = if ($version.Major -lt 22) { '--experimental-websocket --no-warnings' } else { '--no-warnings' }

# Start at login without a window (Windows' Run list). The start-up script of older versions is removed: antivirus
# programs flag hidden scripts in the Startup folder.
$run = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Run'
Set-ItemProperty -Path $run -Name 'FastPick' -Value "conhost.exe --headless `"$node`" $flags `"$dir\server.mjs`""
Remove-Item -LiteralPath (Join-Path ([Environment]::GetFolderPath('Startup')) 'FastPick (Stremio addon).vbs') -ErrorAction SilentlyContinue

# Let FastPick refresh the list in the Stremio app (takes effect the next time Stremio starts).
& powershell -NoProfile -ExecutionPolicy Bypass -File (Join-Path $dir 'tools\enable-refresh.ps1') | Out-Null

# Port 7777's current owner: a FastPick (from this folder or an older copy elsewhere) is stopped; anything else is
# left alone and reported.
function Get-PortOwner { $c = Get-NetTCPConnection -LocalPort 7777 -State Listen -ErrorAction SilentlyContinue | Select-Object -First 1; if ($c) { Get-CimInstance Win32_Process -Filter "ProcessId=$($c.OwningProcess)" } }
$owner = Get-PortOwner
if ($owner -and $owner.Name -eq 'node.exe' -and $owner.CommandLine -like '*server.mjs*') { Stop-Process -Id $owner.ProcessId -Force; Start-Sleep -Milliseconds 500 }
elseif ($owner) { Write-Output "Port 7777 is used by $($owner.Name). Close it and run this again."; exit 1 }

Start-Process $node -ArgumentList "$flags `"$dir\server.mjs`"" -WindowStyle Hidden
$expected = (Get-Content (Join-Path $dir 'package.json') -Raw | ConvertFrom-Json).version
for ($i = 0; $i -lt 20 -and -not $v; $i++) {
  Start-Sleep -Milliseconds 500
  try { $m = Invoke-RestMethod http://127.0.0.1:7777/manifest.json -TimeoutSec 2; if ($m.id -eq 'local.fastpick') { $v = $m.version } } catch {}
}
$owner = Get-PortOwner
if (-not $v -or $v -ne $expected -or -not ($owner.CommandLine -like "*$dir\server.mjs*")) {
  Remove-ItemProperty -Path $run -Name 'FastPick' -ErrorAction SilentlyContinue
  Write-Output 'FastPick did not start from this folder. Run "npm start" here to see why.'; exit 1
}
Write-Output "FastPick $v is running and will start with Windows."

# Stremio's install prompt (the stremio:// link opens the app).
if ($NoOpen) { exit 0 }
Start-Process 'stremio://127.0.0.1:7777/manifest.json'
Write-Output 'In Stremio, click Install. Then restart Stremio once so the list can update itself.'
