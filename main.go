// FastPick: a local Stremio add-on that speed-tests torrent sources on your own connection.
//
//	FastPick --serve [--dir DIR]  runs the add-on (files kept in DIR, else next to the program); started at login
//	FastPick --setup              run by the installer: carries over old settings, starts FastPick at login and now
//	FastPick --uninstall          run by the uninstaller
//	FastPick                      opens the settings page (starting FastPick if it is not running)
package main

import (
	_ "embed"
	"flag"
	"os"
	"path/filepath"
	"strings"

	"github.com/Coldobird/stremio-fastpick/internal/fastpick"
)

var (
	//go:embed VERSION
	versionFile string
	version     = strings.TrimSpace(versionFile)
	//go:embed assets/logo.png
	logo []byte
)

const port = 7777

func main() {
	serve := flag.Bool("serve", false, "run the add-on")
	dir := flag.String("dir", "", "folder for config, settings and log (default: next to the program)")
	setupMode := flag.Bool("setup", false, "set up after installing")
	uninstallMode := flag.Bool("uninstall", false, "undo the setup before uninstalling")
	flag.Parse()
	if *dir == "" {
		exe, _ := os.Executable()
		*dir = filepath.Dir(exe)
	}
	switch {
	case *serve:
		if _, err := fastpick.Start(*dir, version, logo); err != nil {
			os.Exit(1)
		}
		select {}
	case *setupMode:
		report(setup(*dir))
	case *uninstallMode:
		uninstall()
	default:
		report(openSettings())
	}
}
