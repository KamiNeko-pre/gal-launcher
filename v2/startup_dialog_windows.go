//go:build windows

package main

import "gal-launcher-v2/internal/win32"

func showStartupError(title, message string) {
	win32.ShowErrorBox(title, message)
}
