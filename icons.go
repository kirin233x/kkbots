//go:build darwin || windows || gui

package main

import _ "embed"

//go:embed build/appicon.png
var appIcon []byte

//go:embed build/trayicon.png
var trayIcon []byte
