# Undoes install.ps1: stops FastPick, removes it from startup, and removes Stremio's debug-port setting.
# Remove the add-on in Stremio yourself (Add-ons > FastPick > Uninstall).
# Usage: powershell -NoProfile -ExecutionPolicy Bypass -File uninstall.ps1
$dir = $PSScriptRoot
Get-CimInstance Win32_Process -Filter "Name='node.exe'" | Where-Object { $_.CommandLine -like "*$dir\server.mjs*" } | ForEach-Object { Stop-Process -Id $_.ProcessId -Force }
Remove-ItemProperty -Path 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Run' -Name 'FastPick' -ErrorAction SilentlyContinue
Remove-Item -LiteralPath (Join-Path ([Environment]::GetFolderPath('Startup')) 'FastPick (Stremio addon).vbs') -ErrorAction SilentlyContinue
# Only FastPick's debug-port option is removed; other options set for Stremio stay.
$key = 'HKCU:\Software\Policies\Microsoft\Edge\WebView2\AdditionalBrowserArguments'
$current = (Get-ItemProperty -Path $key -Name 'stremio-shell-ng.exe' -ErrorAction SilentlyContinue).'stremio-shell-ng.exe'
if ($current) {
  $rest = ($current -replace '\s*--remote-debugging-port=9223', '').Trim()
  if ($rest) { Set-ItemProperty -Path $key -Name 'stremio-shell-ng.exe' -Value $rest } else { Remove-ItemProperty -Path $key -Name 'stremio-shell-ng.exe' }
}
Write-Output 'FastPick is stopped and will no longer start with Windows. Remove it in Stremio: Add-ons > FastPick > Uninstall.'
