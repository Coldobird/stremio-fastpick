//go:build !windows

package fastpick

import (
	"os/exec"
	"time"
)

const stremioApp = "stremio-shell-ng.exe"

// HiddenCommand is a plain command (console windows are a Windows thing).
func HiddenCommand(name string, args ...string) *exec.Cmd { return exec.Command(name, args...) }

// processes and connectedTo are Windows only (macOS and Linux use lsof, see PlaybackMonitor).
func processes() map[string][]int { return nil }

func connectedTo(int) ([]int, bool) { return nil, false }

func stopFFprobe(hash string) { runFor(exec.Command("pkill", "-f", "ffprobe.*"+hash), 15*time.Second) }

// EnableRefreshSetting: the Stremio app's debug port can only be opened on Windows.
func EnableRefreshSetting() (bool, error) { return false, nil }

func RefreshSetting() string { return "" }

func processPath(int) string { return "" }

func DisableRefreshSetting() error { return nil }
