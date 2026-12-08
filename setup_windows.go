package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"

	"github.com/Coldobird/stremio-fastpick/internal/fastpick"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// The installer (installer/fastpick.iss) copies FastPick.exe to %LOCALAPPDATA%\Programs\FastPick and runs
// "FastPick.exe --setup"; its uninstaller runs "FastPick.exe --uninstall" first.

const (
	port    = 7777
	runKey  = `Software\Microsoft\Windows\CurrentVersion\Run`
	runName = "FastPick"
	// Uninstall entry of FastPick.exe 1.1.x (the installer makes its own now).
	oldUninstallKey = `Software\Microsoft\Windows\CurrentVersion\Uninstall\FastPick`
)

var (
	manifestURL = fmt.Sprintf("http://127.0.0.1:%d/manifest.json", port)
	// Start-up script of versions before 1.1.1 (antivirus programs flag hidden scripts there); removed when found.
	oldStartupFile = filepath.Join(os.Getenv("APPDATA"), `Microsoft\Windows\Start Menu\Programs\Startup\FastPick (Stremio addon).vbs`)
	// Install folder of FastPick.exe 1.1.0.
	oldExeFolder = filepath.Join(os.Getenv("LOCALAPPDATA"), "FastPick")
	// Your settings and history, carried over from an install made from source or by FastPick.exe 1.1.x.
	dataFiles  = []string{"config.json", "settings.json", "show-history.json", "fastpick-state.json"}
	stremioExe = filepath.Join(os.Getenv("LOCALAPPDATA"), `Programs\Stremio\stremio-shell-ng.exe`)
	sourceRun  = regexp.MustCompile(`(?i)"([^"]+)\\server\.mjs"`)
	vbsFolder  = regexp.MustCompile(`CurrentDirectory = "([^"]+)"`)
)

const detachedProcess = 0x00000008

func quiet(name string, args ...string) string {
	out, _ := fastpick.HiddenCommand(name, args...).Output()
	return string(out)
}

// startDetached starts a program that outlives this one. It runs in its own folder (or Windows' for a program
// found on PATH), never in this one's: a program started from here (Stremio, via a link) would otherwise keep the
// install folder busy, and uninstalling could not remove it.
func startDetached(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Dir = os.Getenv("SystemRoot")
	if filepath.IsAbs(name) {
		cmd.Dir = filepath.Dir(name)
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: detachedProcess | syscall.CREATE_NEW_PROCESS_GROUP}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

func openLink(link string) { _ = startDetached("rundll32", "url.dll,FileProtocolHandler", link) }

// running: whether a process matches all the tasklist filters.
func running(filters ...string) bool {
	args := []string{"/FO", "CSV", "/NH"}
	for _, f := range filters {
		args = append(args, "/FI", f)
	}
	return strings.HasPrefix(strings.TrimSpace(quiet("tasklist", args...)), `"`)
}

func manifest() map[string]any {
	c := http.Client{Timeout: 2 * time.Second}
	r, err := c.Get(manifestURL)
	if err != nil {
		return nil
	}
	defer r.Body.Close()
	var m map[string]any
	if json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&m) != nil {
		return nil
	}
	return m
}

func runValue() string {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	v, _, _ := k.GetStringValue(runName)
	return v
}

// oldSourceFolder: the folder of a FastPick run from source (install.ps1, or the start-up script before 1.1.1).
func oldSourceFolder(startCommand string) string {
	if m := sourceRun.FindStringSubmatch(startCommand); m != nil {
		return m[1]
	}
	b, err := os.ReadFile(oldStartupFile)
	if err != nil {
		return ""
	}
	text := string(b)
	if len(b) >= 2 && b[0] == 0xff && b[1] == 0xfe { // UTF-16 LE
		u := make([]uint16, (len(b)-2)/2)
		for i := range u {
			u[i] = uint16(b[2+2*i]) | uint16(b[3+2*i])<<8
		}
		text = string(utf16.Decode(u))
	}
	if m := vbsFolder.FindStringSubmatch(text); m != nil {
		return m[1]
	}
	return ""
}

// stopRunning stops a FastPick running from source (the installer already closed FastPick.exe); fails if another
// program has the port.
func stopRunning() error {
	m := regexp.MustCompile(`(?m)^\s*TCP\s+\S+:` + strconv.Itoa(port) + `\s+\S+\s+LISTENING\s+(\d+)`).FindStringSubmatch(quiet("netstat", "-ano", "-p", "TCP"))
	if m == nil {
		return nil
	}
	pid := m[1]
	if manifest()["id"] != "local.fastpick" {
		name := strings.Trim(strings.Split(quiet("tasklist", "/FI", "PID eq "+pid, "/FO", "CSV", "/NH"), ",")[0], "\" \r\n")
		if name == "" {
			name = "process " + pid
		}
		return fmt.Errorf("Port %d is used by %s. Close it and run the installer again.", port, name)
	}
	quiet("taskkill", "/F", "/PID", pid)
	for i := 0; i < 20 && running("PID eq "+pid); i++ {
		time.Sleep(250 * time.Millisecond)
	}
	return nil
}

func waitForVersion() bool {
	for range 30 {
		time.Sleep(500 * time.Millisecond)
		if m := manifest(); m["id"] == "local.fastpick" && m["version"] == version {
			return true
		}
	}
	return false
}

// setup: carries over settings from older installs, starts FastPick at every login (Windows' Run list) and now,
// and the first time opens Stremio's install prompt.
func setup(dir string) error {
	exe, _ := os.Executable()
	startCommand := runValue()
	_, vbsErr := os.Stat(oldStartupFile)
	firstTime := startCommand == "" && vbsErr != nil
	if err := stopRunning(); err != nil {
		return err
	}
	for _, from := range []string{oldSourceFolder(startCommand), oldExeFolder} {
		for _, f := range dataFiles {
			to := filepath.Join(dir, f)
			if b, err := os.ReadFile(filepath.Join(from, f)); from != "" && err == nil {
				if _, err := os.Stat(to); errors.Is(err, os.ErrNotExist) {
					_ = os.WriteFile(to, b, 0o644)
				}
			}
		}
	}
	_ = os.RemoveAll(oldExeFolder)
	_ = os.Remove(oldStartupFile)
	_ = registry.DeleteKey(registry.CURRENT_USER, oldUninstallKey)
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err == nil {
		err = k.SetStringValue(runName, fmt.Sprintf(`"%s" --serve`, exe))
		k.Close()
	}
	if err != nil {
		return fmt.Errorf("FastPick could not be set to start with Windows: %w", err)
	}
	settingAdded, _ := fastpick.EnableRefreshSetting() // (if it failed, FastPick logs why when Stremio runs)

	if err := startDetached(exe, "--serve"); err != nil {
		return fmt.Errorf("FastPick did not start: %w", err)
	}
	if !waitForVersion() {
		return fmt.Errorf("FastPick did not start. Its log is in %s", dir)
	}
	// Stremio reads the setting that lets FastPick update its list only when it starts.
	restart := settingAdded && running("IMAGENAME eq stremio-shell-ng.exe")
	if restart {
		quiet("taskkill", "/F", "/IM", "stremio-shell-ng.exe")
		quiet("taskkill", "/F", "/IM", "stremio-runtime.exe") // the streaming server can outlive the app
		time.Sleep(1500 * time.Millisecond)
	}
	if firstTime {
		// (a "stremio://127.0.0.1:7777/manifest.json" link makes Stremio ask for it over https, which fails)
		openLink("stremio:///addons?addon=" + url.QueryEscape(manifestURL))
	} else if _, err := os.Stat(stremioExe); restart && err == nil {
		_ = startDetached(stremioExe)
	}
	return nil
}

// uninstall stops FastPick and undoes what setup did; the uninstaller then removes the folder.
func uninstall() {
	notMe := fmt.Sprintf("PID ne %d", os.Getpid())
	quiet("taskkill", "/F", "/IM", "FastPick.exe", "/FI", notMe)
	// Until it is gone, the folder it runs from cannot be removed.
	for i := 0; i < 20 && running("IMAGENAME eq FastPick.exe", notMe); i++ {
		time.Sleep(250 * time.Millisecond)
	}
	if k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.SET_VALUE); err == nil {
		_ = k.DeleteValue(runName)
		k.Close()
	}
	_ = os.Remove(oldStartupFile)
	fastpick.DisableRefreshSetting()
}

// openSettings: opening FastPick from the Start menu shows its settings page (starting it first if needed).
func openSettings() error {
	if manifest()["id"] != "local.fastpick" {
		exe, _ := os.Executable()
		if err := startDetached(exe, "--serve"); err != nil {
			return err
		}
		if !waitForVersion() {
			return fmt.Errorf("FastPick did not start. Is another program using port %d?", port)
		}
	}
	openLink(fmt.Sprintf("http://127.0.0.1:%d/configure", port))
	return nil
}

// report: FastPick has no window, so an error is shown in a message box.
func report(err error) {
	if err == nil {
		return
	}
	text, _ := windows.UTF16PtrFromString(err.Error())
	title, _ := windows.UTF16PtrFromString("FastPick")
	_, _ = windows.MessageBox(0, text, title, windows.MB_OK|windows.MB_ICONERROR)
	os.Exit(1)
}
