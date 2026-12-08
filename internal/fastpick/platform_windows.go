package fastpick

import (
	"os/exec"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows/registry"
)

const stremioApp = "stremio-shell-ng.exe"

// HiddenCommand is a command that runs without a console window flashing up (FastPick itself has none).
func HiddenCommand(name string, args ...string) *exec.Cmd {
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
	return cmd
}

func stopFFprobe(hash string) {
	cmd := HiddenCommand("powershell.exe", "-NoProfile", "-Command",
		`Get-CimInstance Win32_Process -Filter "Name='ffprobe.exe'" | Where-Object { $_.CommandLine -like '*`+hash+`*' } | ForEach-Object { Stop-Process -Id $_.ProcessId -Force }`)
	runFor(cmd, 15*time.Second)
}

// The setting that opens Stremio's debug port, scoped to stremio-shell-ng.exe by the WebView2 per-app policy (other
// options set for Stremio are kept). Takes effect the next time Stremio starts.
const (
	policyKey  = `Software\Policies\Microsoft\Edge\WebView2\AdditionalBrowserArguments`
	policyFlag = "--remote-debugging-port=9223"
)

// EnableRefreshSetting returns true if it had to be added.
func EnableRefreshSetting() bool {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, policyKey, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	current, _, _ := k.GetStringValue(stremioApp)
	if strings.Contains(current, policyFlag) {
		return false
	}
	return k.SetStringValue(stremioApp, strings.TrimSpace(current+" "+policyFlag)) == nil
}

func DisableRefreshSetting() {
	k, err := registry.OpenKey(registry.CURRENT_USER, policyKey, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return
	}
	defer k.Close()
	current, _, _ := k.GetStringValue(stremioApp)
	rest := strings.Join(strings.Fields(strings.Replace(current, policyFlag, "", 1)), " ")
	if rest == "" {
		_ = k.DeleteValue(stremioApp)
	} else {
		_ = k.SetStringValue(stremioApp, rest)
	}
}
