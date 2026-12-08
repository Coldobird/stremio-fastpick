//go:build !windows

package main

import (
	"errors"
	"fmt"
	"os"
)

// Outside Windows, FastPick runs with --serve (see README); the installer modes are Windows only.

var errWindowsOnly = errors.New("--setup and --uninstall are for the Windows installer; run FastPick --serve")

func setup(string) error { return errWindowsOnly }

func uninstall() {}

func openSettings() error { return errWindowsOnly }

func setRefreshSetting(string, string) error { return errWindowsOnly }

func report(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
