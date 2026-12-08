package fastpick

import (
	"encoding/binary"
	"os/exec"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const stremioApp = "stremio-shell-ng.exe"

// HiddenCommand is a command that runs without a console window flashing up (FastPick itself has none).
func HiddenCommand(name string, args ...string) *exec.Cmd {
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
	return cmd
}

// processes: image name (lower case) -> pids, from a snapshot of the running processes (nil: could not tell).
func processes() map[string][]int {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(snap)
	procs := map[string][]int{}
	e := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		name := strings.ToLower(windows.UTF16ToString(e.ExeFile[:]))
		procs[name] = append(procs[name], int(e.ProcessID))
	}
	return procs
}

var getExtendedTCPTable = windows.NewLazySystemDLL("iphlpapi.dll").NewProc("GetExtendedTcpTable")

// connectedTo: the pids with an established IPv4 connection to this port (ok=false: could not tell).
func connectedTo(port int) (pids []int, ok bool) {
	const afInet, tcpTableOwnerPidConnections, established, rowSize = 2, 4, 5, 24
	size := uint32(4096)
	for range 3 {
		buf := make([]byte, size)
		r, _, _ := getExtendedTCPTable.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 0, afInet, tcpTableOwnerPidConnections, 0)
		if r == uintptr(windows.ERROR_INSUFFICIENT_BUFFER) {
			continue // (size now holds what it needs)
		}
		if r != 0 {
			return nil, false
		}
		n := int(binary.LittleEndian.Uint32(buf))
		for i := range n {
			row := buf[4+i*rowSize : 4+(i+1)*rowSize]
			remotePort := binary.BigEndian.Uint16(row[16:18]) // (network byte order)
			if binary.LittleEndian.Uint32(row[0:]) == established && int(remotePort) == port {
				pids = append(pids, int(binary.LittleEndian.Uint32(row[20:])))
			}
		}
		return pids, true
	}
	return nil, false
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

// EnableRefreshSetting: whether it had to be added, or why it could not be. Some PCs let only administrators
// change policies, even a user's own (registry.ErrAccessDenied): see RefreshSettingFor.
func EnableRefreshSetting() (bool, error) {
	return enableRefreshSetting(registry.CURRENT_USER, policyKey)
}

func enableRefreshSetting(root registry.Key, path string) (bool, error) {
	current := refreshSetting(root, path)
	if strings.Contains(current, policyFlag) {
		return false, nil // (already there: nothing to write, which may not be allowed)
	}
	k, _, err := registry.CreateKey(root, path, registry.SET_VALUE)
	if err != nil {
		return false, err
	}
	defer k.Close()
	err = k.SetStringValue(stremioApp, strings.TrimSpace(current+" "+policyFlag))
	return err == nil, err
}

// RefreshSettingFor turns the setting on or off for the user with this SID; run as administrator, for a user who
// may not change it.
func RefreshSettingFor(sid string, on bool) error {
	path := sid + `\` + policyKey
	if on {
		_, err := enableRefreshSetting(registry.USERS, path)
		return err
	}
	return disableRefreshSetting(registry.USERS, path)
}

// RefreshSetting: the options set for Stremio's WebView ("": none).
func RefreshSetting() string { return refreshSetting(registry.CURRENT_USER, policyKey) }

func refreshSetting(root registry.Key, path string) string {
	k, err := registry.OpenKey(root, path, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	v, _, _ := k.GetStringValue(stremioApp)
	return v
}

// DisableRefreshSetting removes the setting (nil: done, or it was not there).
func DisableRefreshSetting() error { return disableRefreshSetting(registry.CURRENT_USER, policyKey) }

func disableRefreshSetting(root registry.Key, path string) error {
	current := refreshSetting(root, path)
	if !strings.Contains(current, policyFlag) {
		return nil
	}
	k, err := registry.OpenKey(root, path, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	rest := strings.Join(strings.Fields(strings.Replace(current, policyFlag, "", 1)), " ")
	if rest == "" {
		return k.DeleteValue(stremioApp)
	}
	return k.SetStringValue(stremioApp, rest)
}

// processPath: the program file a process runs ("": could not tell).
func processPath(pid int) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, windows.MAX_LONG_PATH)
	n := uint32(len(buf))
	if windows.QueryFullProcessImageName(h, 0, &buf[0], &n) != nil {
		return ""
	}
	return windows.UTF16ToString(buf[:n])
}
