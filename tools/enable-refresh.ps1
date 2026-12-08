# Lets FastPick refresh the stream list in the Stremio app: Stremio's WebView starts with a debug port that only
# this PC can reach (127.0.0.1:9223). Scoped to stremio-shell-ng.exe by the WebView2 per-app policy; other apps
# are not affected, and options already set for Stremio are kept. Takes effect the next time Stremio starts.
$key = 'HKCU:\Software\Policies\Microsoft\Edge\WebView2\AdditionalBrowserArguments'
$name = 'stremio-shell-ng.exe'
$flag = '--remote-debugging-port=9223'
New-Item -Path $key -Force -ErrorAction SilentlyContinue | Out-Null
$current = (Get-ItemProperty -Path $key -Name $name -ErrorAction SilentlyContinue).$name
if (-not $current) { $value = $flag } elseif ($current -notlike "*$flag*") { $value = "$current $flag" } else { $value = $current }
Set-ItemProperty -Path $key -Name $name -Value $value
$value
